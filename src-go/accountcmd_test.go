// The includeIf ordering, which is the whole reason 'account apply' exists: git
// takes the LAST rule that matches and gitsby takes the most specific, so the two
// only agree if the plan runs least specific to most.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yottacore/gitsby/internal/kit/gittest"
	shcl "github.com/yottacore/shcl/source/go/v3"
)

func planFor(t *testing.T, body string) *config {
	t.Helper()
	cfg := writeConfig(t, body)
	return cfg
}

func TestAccountApplyPlanOrder(t *testing.T) { // [dbfqf]
	cfg := planFor(t, driveFixture(`
account.inner.path = /srv/code/client
account.outer.path = /srv/code
account.anywhere.pathContains = a/b
account.broad.pathContains = b
`))
	plan := cfg.accountApplyPlan()
	var conds []string
	for _, r := range plan {
		conds = append(conds, strings.TrimSuffix(strings.TrimPrefix(r.cond, "includeIf.gitdir/i:"), ".path"))
	}
	want := []string{"**/b/**", "**/a/b/**", driveRule("/srv/code") + "/", driveRule("/srv/code/client") + "/"}
	if len(conds) != len(want) {
		t.Fatalf("plan = %v, want %v", conds, want)
	}
	for i := range want {
		if conds[i] != want[i] {
			t.Fatalf("plan = %v, want %v", conds, want)
		}
	}
}

// An inner account's fragment has to put back each key an account whose fragment git
// can include ahead of it sets, and only those. Backlog 2026111016332429.
func TestAccountIncludedBefore(t *testing.T) { // [df4x3]
	cfg := planFor(t, driveFixture(`
account.inner.path = /srv/code/client
account.outer.path = /srv/CODE
account.side.path = /srv/other
account.anywhere.pathContains = a/b
account.loose.name = No rule
`))
	cases := []struct {
		outer, inner string
		want         bool
	}{
		{"outer", "inner", true},     // a shorter path, case aside, as gitdir/i reads it
		{"inner", "outer", false},    // a longer one comes after
		{"side", "inner", false},     // folders apart
		{"anywhere", "inner", true},  // a folder-name rule goes ahead of every path rule
		{"outer", "anywhere", false}, // and a path rule after every one
		{"loose", "inner", false},    // no rule, so never included
		{"outer", "loose", false},
	}
	for _, c := range cases {
		if got := cfg.includedBefore(c.outer, c.inner); got != c.want {
			t.Errorf("includedBefore(%s, %s) = %v, want %v", c.outer, c.inner, got, c.want)
		}
	}
}

// gitsby reads a rule as plain text and git reads an includeIf as a pattern, so
// 'lit[x]' bound 'litx' in plain git and 'acme-*' bound 'acme-x'.
func TestAccountApplyPlanEscapesGlobs(t *testing.T) { // [dcnp0]
	cfg := planFor(t, driveFixture("account.a.path = /srv/lit[x]\naccount.b.pathContains = acme-*/q?\n"))
	var conds []string
	for _, r := range cfg.accountApplyPlan() {
		conds = append(conds, strings.TrimSuffix(strings.TrimPrefix(r.cond, "includeIf.gitdir/i:"), ".path"))
	}
	want := []string{`**/acme-\*/q\?/**`, driveRule("/srv/lit") + `\[x]/`}
	if !slices.Equal(conds, want) {
		t.Errorf("plan = %q, want %q", conds, want)
	}
	if got := globLiteral(`a\b`); got != `a\\b` {
		t.Errorf("globLiteral(a\\b) = %q", got)
	}
}

// Every rule points at the fragment for its own account, beside the config file
// that declared it.
func TestAccountApplyPlanTargets(t *testing.T) { // [dbfqg]
	cfg := planFor(t, driveFixture("account.work.path = /srv/work\n"))
	plan := cfg.accountApplyPlan()
	if len(plan) != 1 {
		t.Fatalf("plan = %v", plan)
	}
	if want := cfg.includeDir() + "/github.com_work.gitconfig"; plan[0].target != want {
		t.Errorf("target = %q, want %q", plan[0].target, want)
	}
	if !strings.HasSuffix(cfg.includeDir(), "/accounts") {
		t.Errorf("includeDir = %q", cfg.includeDir())
	}
}

// A fragment is named for the host and the login, so the same login on two hosts gets two files. Sharing both falls back to the account name as well.
func TestFragmentNames(t *testing.T) { // [ddatd]
	cfg := planFor(t, `
account.a.host = gitea.com
account.a.user = t00mietum
account.b.ghAccount = t00mietum
account.c.ghAccount = Ada/../x
account.d.email = d@example.com
account.e.ghAccount = shared
account.f.ghAccount = shared
`)
	want := map[string]string{
		"a": "gitea.com_t00mietum.gitconfig",
		"b": "github.com_t00mietum.gitconfig",
		"c": "github.com_ada-..-x.gitconfig",
		"d": "github.com_d.gitconfig",
		"e": "github.com_shared_e.gitconfig",
		"f": "github.com_shared_f.gitconfig",
	}
	got := cfg.fragmentNames()
	for name, file := range want {
		if got[name] != file {
			t.Errorf("fragment for %s = %q, want %q", name, got[name], file)
		}
	}
	if len(got) != len(want) {
		t.Errorf("fragments = %v", got)
	}
}

// A name with the account added can be another account's own: work and personal both log in as jim, and jim_work has no login. Both wrote github.com_jim_work, and the later one won. The plain name stays put, and the added one takes a number.
func TestFragmentNamesNeverShare(t *testing.T) { // [dfgwd]
	cfg := planFor(t, `
account.personal.ghAccount = jim
account.work.ghAccount = jim
account.jim_work.email = jw@example.com
`)
	want := map[string]string{
		"personal": "github.com_jim_personal.gitconfig",
		"work":     "github.com_jim_work_2.gitconfig",
		"jim_work": "github.com_jim_work.gitconfig",
	}
	got := cfg.fragmentNames()
	for name, file := range want {
		if got[name] != file {
			t.Errorf("fragment for %s = %q, want %q", name, got[name], file)
		}
	}
	// Every mix of a few names and logins that run into each other. In the current layout, since the flat one is converted and saved on each load.
	names := []string{"jim", "work", "jim_work", "work_2", "jim_work_2"}
	logins := []string{"", "jim", "Jim", "jim_work"}
	tried := 0
	for mask := range 1 << len(names) {
		var picked []string
		for i, n := range names {
			if mask&(1<<i) != 0 {
				picked = append(picked, n)
			}
		}
		if len(picked) < 2 || len(picked) > 4 {
			continue
		}
		combos := 1
		for range picked {
			combos *= len(logins)
		}
		for c := range combos {
			var body strings.Builder
			for i, n := range picked {
				login := logins[c/pow(len(logins), i)%len(logins)]
				if login == "" {
					body.WriteString("account: " + n + "\n\temail: " + n + "@example.com\n")
				} else {
					body.WriteString("account: " + n + "\n\tghaccount: " + login + "\n")
				}
			}
			files := writeConfig(t, body.String()).fragmentNames()
			seen := map[string]string{}
			for name, file := range files {
				if other, ok := seen[strings.ToLower(file)]; ok {
					t.Fatalf("%s and %s both get %s from:\n%s", other, name, file, body.String())
				}
				seen[strings.ToLower(file)] = name
			}
			if len(files) != len(picked) {
				t.Fatalf("fragments = %v from:\n%s", files, body.String())
			}
			tried++
		}
	}
	if tried < 1000 {
		t.Errorf("only %d configs tried", tried)
	}
}

func pow(b, e int) int {
	n := 1
	for range e {
		n *= b
	}
	return n
}

// However the accounts file is named, the fragments go in the folder holding it. Joined with backslashes on Windows, or named with no folder, they went under the file itself and apply refused.
func TestIncludeDir(t *testing.T) { // [dcnmw]
	dir := t.TempDir()
	t.Chdir(dir)
	want := filepath.ToSlash(dir) + "/accounts"
	for _, file := range []string{filepath.Join(dir, "wl.shcl"), filepath.ToSlash(dir) + "/wl.shcl", "wl.shcl"} {
		if got := (&config{file: file}).includeDir(); got != want {
			t.Errorf("includeDir for %q = %q, want %q", file, got, want)
		}
	}
	root, rootWant := "/wl.shcl", "/accounts"
	if isWindows() {
		root, rootWant = `C:\wl.shcl`, "C:/accounts"
	}
	if got := (&config{file: root}).includeDir(); got != rootWant {
		t.Errorf("includeDir for %q = %q, want %q", root, got, rootWant)
	}
}

// An account declared by its keys alone has no folder rule, so there is nothing
// to teach plain git.
func TestAccountApplyPlanEmptyWithoutFolderRules(t *testing.T) { // [dbfqh]
	cfg := planFor(t, "account.work.ghAccount = octocat\n")
	if plan := cfg.accountApplyPlan(); plan != nil {
		t.Errorf("plan = %v, want none", plan)
	}
}

// Least specific first, and equal specificity backwards: gitsby keeps the FIRST
// rule declared, so that one has to be written LAST for git to keep it too.
func TestSortIncludesTieBreaks(t *testing.T) { // [dbfqj]
	list := []includeCandidate{
		{weight: 2, order: 0, pattern: "/same/", account: "first"},
		{weight: 1, order: 1, pattern: "/short/", account: "second"},
		{weight: 2, order: 2, pattern: "/same/", account: "third"},
	}
	sortIncludes(list)
	want := []string{"second", "third", "first"}
	for i, name := range want {
		if list[i].account != name {
			t.Fatalf("sorted = %v, want accounts %v", list, want)
		}
	}
}

// The tie-break that matters: whichever account gitsby resolves a folder to has to
// be the one git resolves it to, and git takes the last rule written.
func TestAccountApplyPlanAgreesWithAccountForDir(t *testing.T) { // [dbfsh]
	cfg := planFor(t, driveFixture(`
account.abe.path = /srv/shared
account.zed.path = /srv/shared
`))
	plan := cfg.accountApplyPlan()
	if len(plan) != 2 {
		t.Fatalf("plan = %v", plan)
	}
	lastWins := plan[len(plan)-1].target
	want := cfg.includeDir() + "/" + cfg.fragmentNames()[cfg.accountForDir(driveFolder("/srv/shared/x"))]
	if lastWins != want {
		t.Errorf("git would keep %q, gitsby resolves to %q", lastWins, want)
	}
}

// git adds '**' to a pattern that ends in a slash, so the root's pattern is the
// root itself. Given one more slash, '//' matched no repo while gitsby's own
// matcher covered them all.
func TestAccountApplyPlanRootRule(t *testing.T) { // [dd80h]
	cfg := planFor(t, "account.all.path = "+driveFolder("/")+"\n")
	plan := cfg.accountApplyPlan()
	want := "includeIf.gitdir/i:" + driveRule("/") + ".path"
	if len(plan) != 1 || plan[0].cond != want {
		t.Fatalf("plan = %v, want one rule %q", plan, want)
	}
}

// Two accounts on one folder is a mistake with no right answer, so it gets said
// out loud rather than settled silently.
func TestContestedRules(t *testing.T) { // [dbfsj]
	cfg := planFor(t, driveFixture(`
account.abe.path = /srv/shared
account.zed.path = /srv/shared
account.abe.pathContains = w/x
account.zed.pathContains = w/x
account.solo.path = /srv/mine
`))
	got := cfg.contestedRules()
	// Named as the file writes it, not in the lower case it is matched in.
	want := []string{driveFolder("/srv/shared") + ": abe, zed", "w/x: abe, zed"}
	if len(got) != len(want) {
		t.Fatalf("contestedRules = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("contestedRules = %v, want %v", got, want)
		}
	}
}

// What 'account list' says about an account, which is where you go when a command
// did not act as the one you expected. The host key decides whether any of the
// credentials below it apply at all, so leaving it off the listing meant the
// command that always says was silent about the only field that had refused.
func TestAccountListNamesTheHost(t *testing.T) { // [dbh6x]
	sealGh(t)
	a := newApp(newPrinter())
	var buf strings.Builder
	a.out.out = &buf
	a.cfg = writeConfig(t, `
account.gitea.host = git.example.test
account.gitea.user = giteauser
account.hub.ghAccount = hublogin
`)
	a.showAccount("gitea", false)
	a.showAccount("hub", false)
	got := buf.String()
	for _, want := range []string{
		"host ....: git.example.test",      // stated
		"login ...: giteauser",             // the host-neutral login, shown where there is one
		"host ....: github.com  (default)", // unstated, and marked as the assumption it is
	} {
		if !strings.Contains(got, want) {
			t.Errorf("account list is missing %q:\n%s", want, got)
		}
	}
	// 'login' is the 'user' key, not a second spelling of the GitHub one - printing it
	// for an account that never set it would invent a login for every existing config.
	if strings.Contains(got, "login ...: hublogin") {
		t.Errorf("the GitHub login was printed as 'login':\n%s", got)
	}
}

// The host line is a comparison, so it appears only where there is something to
// compare. A machine that only ever talks to github.com reads exactly as it did
// before the key existed - the same rule the Account status line follows, which
// stays quiet unless an account was explicitly selected.
func TestAccountListHidesTheHostWithOneGitHost(t *testing.T) { // [dcptz]
	sealGh(t)
	a := newApp(newPrinter())
	var buf strings.Builder
	a.out.out = &buf
	a.cfg = writeConfig(t, `
account.work.ghAccount = worklogin
account.home.ghAccount = homelogin
`)
	a.showAccount("work", false)
	if strings.Contains(buf.String(), "host") {
		t.Errorf("a single-host config was shown the host key:\n%s", buf.String())
	}
}

// A rule prints as the file writes it. The listing used to print the form it was
// matched in - lower case on Windows, links resolved - so the folder on screen was
// one nobody had typed, and on Windows a '~' fold spelled home a second way.
func TestAccountListPrintsRulesAsWritten(t *testing.T) { // [dcq9x]
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "Dev"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "Linked")
	linked := filepath.ToSlash(link)
	if err := madeSymlink(filepath.Join(home, "Dev"), link); err != nil {
		linked = "" // no symlinks for this user on Windows
	}
	body := "account: work\n\tpath: ~/Dev\n\tpath: ${HOME}\\Dev\n\tpath: %UserProfile%/Dev\n\tpathcontains: /Acme/Code/\n\ttokenfile: ~/tok\n\tsshkey: ${HOME}/.ssh/id\n"
	if linked != "" {
		body += "\tpath: " + linked + "\n"
	}
	a := newApp(newPrinter())
	var buf strings.Builder
	a.out.out = &buf
	a.cfg = writeConfig(t, body)
	if err := os.WriteFile(filepath.Join(home, "tok"), []byte("t0k"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.showAccount("work", false)
	got := buf.String()
	wants := []string{
		"folder ..: ~/Dev\n",
		`folder ..: ${HOME}\Dev` + "\n",
		"folder ..: %UserProfile%/Dev\n",
		"anywhere : .../Acme/Code/...",
		"token ...: ~/tok",
		"ssh key .: ${HOME}/.ssh/id",
	}
	if linked != "" {
		wants = append(wants, "folder ..: "+linked+"\n")
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("account list is missing %q:\n%s", want, got)
		}
	}
	if len(a.cfg.unknown) != 0 {
		t.Errorf("every home spelling should be a rule, got ignored: %v", a.cfg.unknown)
	}
}

// setApp builds a run pointed at a real accounts file, for the writer below.
func setApp(t *testing.T, body, name, key, value string) (*app, string) {
	t.Helper()
	a := newApp(newPrinter())
	a.opt.quiet = true
	file := loadConfigFile(t, a.cfg, &a.opt, body)
	a.cmd = command{name: "account-set", arg: name, arg2: key, arg3: value, mutating: true}
	return a, file
}

func readBack(t *testing.T, file string) string {
	t.Helper()
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// A file that isn't there yet is created with a header naming the keys, the one
// block asked for, and the footer naming the format - and closed to everyone
// else, since it names accounts and points at token files.
func TestAccountSetCreatesTheFile(t *testing.T) { // [dbsrx]
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	a := newApp(newPrinter())
	a.opt.quiet = true
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	folder := driveFolder("/srv/work")
	a.cmd = command{name: "account-set", arg: "work", arg2: "path", arg3: folder, mutating: true}
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	file := defaultConfigFile()
	got := readBack(t, file)
	block := "\naccount: work\n\tpath: /srv/work\n"
	if isWindows() {
		block = "\naccount: work\n\tpath: \"C:/srv/work\"\n" // the format quotes a drive path
	}
	for _, want := range []string{"# " + meName + " accounts", block} {
		if !strings.Contains(got, want) {
			t.Errorf("created file is missing %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "\n\n"+shcl.GenBanner) {
		t.Errorf("created file does not end with the format footer:\n%s", got)
	}
	if !strings.HasPrefix(got, "#") {
		t.Errorf("the header is not at the top:\n%s", got)
	}
	if fi, err := os.Stat(file); err == nil && !isWindows() && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	cfg := writeConfig(t, got)
	if cfg.accountForDir(driveFolder("/srv/work/x")) != "work" {
		t.Errorf("the created file does not read back: %+v", cfg)
	}
}

// One key changes; every other line comes back as it was, spacing included.
func TestAccountSetReplacesOneKey(t *testing.T) { // [dbsry]
	body := "# mine\n\naccount: work\n\tpath: /srv/work   # the tree\n\thost: github.com\n\temail: a@b.c\n\n" + shcl.GenBanner
	a, file := setApp(t, body, "work", "host", "gitea.com")
	plan, err := a.accountSetPlan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !plan.exists || plan.lineNum != 5 || plan.old != "github.com" {
		t.Errorf("plan = %+v, want the existing key on line 5", plan)
	}
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	want := strings.Replace(body, "github.com", "gitea.com", 1)
	if got := readBack(t, file); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

// An account in two pieces has its key edited where the key is. Edited in the
// first piece regardless, the second one's value was still the one read.
func TestAccountSetFindsTheKeyInAnyPiece(t *testing.T) { // [ddav2]
	body := "account: tt\n\temail: a@x\n\naccount: TT\n\thost: github.com\n"
	a, file := setApp(t, body, "tt", "host", "gitea.com")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got, want := readBack(t, file), strings.Replace(body, "github.com", "gitea.com", 1); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
	body = "account: tt\n\thost: gitea.com\n\naccount: TT\n\thost: github.com\n"
	a, _ = setApp(t, body, "tt", "host", "codeberg.org")
	if _, err := a.accountSetPlan(); err == nil || !strings.Contains(err.Error(), "2 times") {
		t.Errorf("a key in both pieces: err = %v, want a refusal", err)
	}
}

// A key the block doesn't have goes on the end of it; an account the file doesn't
// have gets a block of its own.
func TestAccountSetAddsKeysAndBlocks(t *testing.T) { // [dbsrz]
	a, file := setApp(t, "account: work\n\tpath: /srv/work\n", "work", "host", "gitea.com")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got, want := readBack(t, file), "account: work\n\tpath: /srv/work\n\thost: gitea.com\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	a, file = setApp(t, "account: work\n\tpath: /srv/work\n", "home", "ghaccount", "homelogin")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := readBack(t, file); !strings.Contains(got, "\naccount: home\n\tghaccount: homelogin\n") {
		t.Errorf("got %q", got)
	}
}

// The dotted spelling is what a hand conversion of the old layout produces, and a
// key set into such an account has to go into that block, not open a second one.
func TestAccountSetKeepsTheDottedForm(t *testing.T) { // [dbss0]
	a, file := setApp(t, "account.work.path: /srv/work\n", "work", "host", "gitea.com")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	got := readBack(t, file)
	if strings.Count(got, "\twork:\n") != 1 || strings.Contains(got, "account: work") || !strings.Contains(got, "\t\thost: gitea.com\n") {
		t.Errorf("got %q", got)
	}
}

// A file in the old layout is in the current one by the time it is edited,
// comments and all, converted as it was read. The mark a Windows editor wrote and
// its line endings go, since the module writes one shape.
func TestAccountSetOnAConvertedFlatFile(t *testing.T) { // [dbss1]
	body := utf8BOM + "# mine\r\naccount.work.path = C:/work   # tree\r\naccount.work.ghAccount = \"a#b\"\r\nprotocol = https\r\n"
	a, file := setApp(t, body, "work", "host", "gitea.com")
	plan, err := a.accountSetPlan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.converts || plan.exists {
		t.Errorf("plan = %+v, want a key added and nothing left to convert", plan)
	}
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	got := readBack(t, file)
	if strings.Contains(got, utf8BOM) || strings.Contains(got, "\r") || strings.Contains(got, " = ") {
		t.Errorf("the old layout is still in there: %q", got)
	}
	for _, want := range []string{"# mine\n\naccount: work\n", "  # tree\n", "\thost: gitea.com\n", "\nprotocol: https\n", shcl.GenBanner} {
		if !strings.Contains(got, want) {
			t.Errorf("converted file is missing %q:\n%s", want, got)
		}
	}
	cfg := writeConfig(t, got)
	if cfg.flat || cfg.value("work", "host") != "gitea.com" || cfg.value("work", "ghAccount") != "a#b" || cfg.values["protocol"] != "https" {
		t.Errorf("read back wrong: %+v", cfg.values)
	}
	// A drive path is a folder on Windows alone; anywhere else it is listed as ignored.
	if isWindows() {
		if got := ruleMatches(cfg.paths, "work"); len(got) != 1 || got[0] != "c:/work" {
			t.Errorf("folders = %v", got)
		}
		return
	}
	if got := ruleMatches(cfg.paths, "work"); len(got) != 0 {
		t.Errorf("folders = %v, want none off Windows", got)
	}
	if want := "account[work].path (not an absolute folder: C:/work)"; !slices.Contains(cfg.unknown, want) {
		t.Errorf("unknown = %q, missing %q", cfg.unknown, want)
	}
}

// A relative path on the command line means the folder the command runs in, as
// it does for any command. The file can never say that later, so it is written
// absolute, and the plan shows that value.
func TestAccountSetResolvesARelativePath(t *testing.T) { // [dcmf5]
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	want, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	want = filepath.ToSlash(want)
	abs := filepath.ToSlash(t.TempDir())
	cases := map[string]string{
		".":      want,
		"sub/..": want,
		"sub":    want + "/sub",
		"~/dev":  "~/dev",
		abs:      abs,
		"":       "",
	}
	for in, out := range cases {
		a, _ := setApp(t, "", "work", "path", in)
		plan, err := a.accountSetPlan()
		if err != nil {
			t.Errorf("plan for %q: %v", in, err)
			continue
		}
		if plan.value != out {
			t.Errorf("plan for %q writes %q, want %q", in, plan.value, out)
		}
	}
	a, file := setApp(t, "", "work", "path", ".")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := readBack(t, file); !strings.Contains(got, "path: "+shclValue(want)) {
		t.Errorf("file does not hold the absolute folder %q:\n%s", want, got)
	}
}

// gitsby expands only a bare '~' and git expands another user's too, so the two
// would read such a rule differently. Refused before anything is written.
func TestAccountSetRefusesAnotherUsersHome(t *testing.T) { // [dcmf6]
	body := "account: work\n\temail: w@example.com\n"
	a, file := setApp(t, body, "work", "path", "~nobody/x")
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "another user's home folder") {
		t.Errorf("err = %v, want a refusal naming another user's home folder", err)
	}
	if got := readBack(t, file); got != body {
		t.Errorf("file changed:\n%s", got)
	}
	if isWindows() {
		return
	}
	t.Setenv("HOME", "")
	a, file = setApp(t, body, "work", "path", "~/x")
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "this machine names none") {
		t.Errorf("err = %v, want a refusal naming no home folder", err)
	}
	if got := readBack(t, file); got != body {
		t.Errorf("file changed:\n%s", got)
	}
}

func TestManagedIncludePattern(t *testing.T) { // [dcmf7]
	cases := []struct {
		key, want string
		ok        bool
	}{
		{"includeIf.gitdir/i:./.path", "./", true},
		{"includeIf.gitdir:dev/work/.path", "dev/work/", true},
		{"includeIf.gitdir/i:**/a/b/**.path", "**/a/b/**", true},
		{"includeIf.gitdir/i:/srv/a.b/.path", "/srv/a.b/", true},
		{"includeif.GITDIR/I:/Srv/X/.PATH", "/Srv/X/", true},
		{"includeIf.onbranch:main.path", "", false},
	}
	for _, tc := range cases {
		got, ok := managedIncludePattern(tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("managedIncludePattern(%q) = %q, %v; want %q, %v", tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

// 'path' is repeatable by design and any key can be in there twice by accident.
// Replacing the first and leaving the rest looks like it worked and changes
// nothing that is read. Both layouts. The refusal checked is gitsby's own, by its
// count, since shcl refuses a repeated key on its own too and any refusal passed.
func TestAccountSetRefusesADuplicatedKey(t *testing.T) { // [dbhg7]
	for _, body := range []string{"account.work.path = /a\naccount.work.path = /b\n", "account: work\n\tpath: /a\n\tpath: /b\n"} {
		a, file := setApp(t, body, "work", "path", "/c")
		before := readBack(t, file)
		err := a.cmdAccountSet()
		if err == nil {
			t.Errorf("a key present twice was written anyway: %q", body)
			continue
		}
		if !strings.Contains(err.Error(), "is in the accounts file 2 times.") {
			t.Errorf("a key present twice wasn't refused for being there twice: %q\n%v", body, err)
		}
		if got := readBack(t, file); got != before {
			t.Errorf("file changed:\n%s", got)
		}
	}
}

// A, B, A was refused as there 2 times, since the module folds the third line into the first. The count is of lines, in both layouts.
func TestAccountSetCountsAFoldedRepeat(t *testing.T) { // [dg5nf]
	for _, tc := range []struct{ body, field string }{
		{"account: work\n\temail: a@x\n\temail: b@x\n\temail: a@x\n", "email"},
		{"account: work\n\tpath: /a\n\tpath: /b\n\tpath: /a\n", "path"},
		{"account.work.email = a@x\naccount.work.email = b@x\naccount.work.email = a@x\n", "email"},
	} {
		a, file := setApp(t, tc.body, "work", tc.field, "/c")
		before := readBack(t, file)
		if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "is in the accounts file 3 times.") {
			t.Errorf("%q: want the refusal to count 3 lines, got %v", tc.body, err)
		}
		if got := readBack(t, file); got != before {
			t.Errorf("file changed:\n%s", got)
		}
	}
}

// A key the loader ignores, written past this command, ends up in the file and is
// dropped on every read: the file says one thing and every command does another.
// Checked by its text, since shcl refuses the empty key it would become.
func TestAccountSetRefusesAKeyNothingReads(t *testing.T) { // [dbhg8]
	a, _ := setApp(t, "account: work\n\tpath: /a\n", "work", "hostname", "gitea.com")
	if err := a.cmdAccountSet(); err == nil {
		t.Error("an unread key was accepted")
	} else if !strings.Contains(err.Error(), "isn't an account key") {
		t.Errorf("an unread key wasn't refused for being unread: %v", err)
	}
}

// The syntax block nests two spaces a level. The suite matches its text with no
// anchor on the leading spaces, so a flat wall of indent would still pass there.
func TestAccountSetUsageNests(t *testing.T) { // [dd5g6]
	depths := []struct {
		prefix string
		want   int
	}{
		{"Syntax:", 0},
		{"Writes '<key>", 2},
		{"<account>", 4},
		{"<key>", 4},
		{"<value>", 4},
		{"Examples:", 2},
		{"Bind an account", 4},
		{"Or by a run", 4},
		{meName + " account set ", 6},
	}
	seen := map[string]int{}
	for _, line := range strings.Split(accountSetUsage().Error(), "\n") {
		text := strings.TrimLeft(line, " ")
		got, want, prefix := len(line)-len(text), 15, "" // unmatched is the key list, under the description column
		for _, d := range depths {
			if strings.HasPrefix(text, d.prefix) {
				want, prefix = d.want, d.prefix
				break
			}
		}
		seen[prefix]++
		if got != want {
			t.Errorf("%q is indented %d, want %d", line, got, want)
		}
	}
	for _, d := range depths {
		if seen[d.prefix] == 0 {
			t.Errorf("no line starts %q", d.prefix)
		}
	}
	if seen[meName+" account set "] != 3 || seen[""] == 0 {
		t.Errorf("example and key-list line counts = %v", seen)
	}
}

// 'host' and 'user' are interpolated into the credential helper, which git hands
// to a shell. The loader drops one with a shell character; refusing to WRITE
// it is what stops the file and the behavior disagreeing.
func TestAccountSetRefusesAShellCharacterInHost(t *testing.T) { // [dbhg9]
	a, _ := setApp(t, "account: work\n\tpath: /a\n", "work", "host", "gitea.com; id")
	if err := a.cmdAccountSet(); err == nil {
		t.Error("a shell character reached the file")
	}
}

// The casing typed is not the casing written: the format folds key names to lower
// case, so that is the spelling every file settles on.
func TestAccountSetWritesTheDocumentedSpelling(t *testing.T) { // [dbhga]
	a, file := setApp(t, "account: work\n\tpath: /a\n", "WORK", "TOKENFILE", "/t")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := readBack(t, file); !strings.Contains(got, "\ttokenfile: /t\n") {
		t.Errorf("got %q", got)
	}
}

// A value with ' #' is a comment from that point on when it is read back, so
// it has to go in quoted or the account silently gets a truncated value.
func TestAccountSetQuotesAValueThatWouldBeReparsed(t *testing.T) { // [dbhgb]
	a, file := setApp(t, "account: work\n\tpath: /a\n", "work", "name", "Ada #1")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	got := readBack(t, file)
	if !strings.Contains(got, "\tname: \"Ada #1\"\n") {
		t.Fatalf("got %q", got)
	}
	// The round trip is the actual claim: it has to read back as what was typed.
	cfg := writeConfig(t, got)
	if cfg.value("work", "name") != "Ada #1" {
		t.Errorf("read back as %q", cfg.value("work", "name"))
	}
}

const keptBody = "account: work\n\tghaccount: keepme\n"

// createApp is a run with no accounts file anywhere it looks, about to create one.
// Nothing is loaded, so a test can put something in the way first.
func createApp(t *testing.T, out *printer) *app {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	t.Setenv("GITSBY_CONFIG", "")
	a := newApp(out)
	a.opt.quiet = true
	a.cmd = command{name: "account-set", arg: "work", arg2: "email", arg3: "x@example.com", mutating: true}
	return a
}

// putDefaultConfig writes body where a new accounts file would go.
func putDefaultConfig(t *testing.T, body string) string {
	t.Helper()
	file := defaultConfigFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// The create opens so it cannot replace anything: a file already there keeps every
// byte, and a missing one is made 0600 with the text in it.
func TestCreateAccountsFileNeverReplaces(t *testing.T) { // [dcmjt]
	file := filepath.Join(t.TempDir(), "config.shcl")
	if err := os.WriteFile(file, []byte(keptBody), 0o600); err != nil {
		t.Fatal(err)
	}
	opened, err := createNew(file, "new", 0o600)
	if opened || !errors.Is(err, fs.ErrExist) {
		t.Errorf("over a file: opened = %v, err = %v, want not opened and an exists error", opened, err)
	}
	if got := readBack(t, file); got != keptBody {
		t.Errorf("the file already there changed:\n%q", got)
	}
	fresh := filepath.Join(t.TempDir(), "fresh.shcl")
	if opened, err = createNew(fresh, "new", 0o600); !opened || err != nil {
		t.Errorf("where nothing is: opened = %v, err = %v, want opened and no error", opened, err)
	}
	if got := readBack(t, fresh); got != "new" {
		t.Errorf("created file holds %q, want %q", got, "new")
	}
	if fi, err := os.Stat(fresh); err == nil && !isWindows() && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

// The item's case: a discovered file this user can write and can't read. Reads
// pass over it, and the create refuses by name instead of truncating it.
func TestAccountSetRefusesAnUnreadableFile(t *testing.T) { // [dcmjv]
	if isWindows() || os.Geteuid() == 0 {
		t.Skip("needs a file this user can't read: Windows has no 0200, and root reads through one")
	}
	a := createApp(t, newPrinter())
	file := putDefaultConfig(t, keptBody)
	if err := os.Chmod(file, 0o200); err != nil {
		t.Fatal(err)
	}
	// Put back so nothing left over is unreadable; a failed restore changes no result.
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	if a.cfg.file != "" {
		t.Errorf("reads took up the unreadable file: %q", a.cfg.file)
	}
	if _, err := a.accountSetPlan(); err == nil || !strings.HasPrefix(err.Error(), "An accounts file is already there, and it can't be read.") {
		t.Errorf("plan: err = %v, want the unreadable refusal", err)
	}
	err := a.cmdAccountSet()
	if err == nil {
		t.Fatal("set: no refusal")
	}
	for _, want := range []string{"File: " + nativePath(file), "permission denied", "Kept: Nothing was written.", "chmod u+r '" + file + "'"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readBack(t, file); got != keptBody {
		t.Errorf("the unreadable file changed:\n%q", got)
	}
}

// A place reads look in that can't be looked in may hold an accounts file, and a
// new one ahead of it would hide it from every later command.
func TestAccountSetRefusesAPlaceItCantLookIn(t *testing.T) { // [dcmpn]
	if isWindows() || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't search: Windows has no mode bits for it, and root searches through one")
	}
	a := createApp(t, newPrinter())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c := configCandidates()
	if len(c) < 2 {
		t.Skip("this platform looks in one place only")
	}
	hidden := c[1]
	dir := filepath.Dir(hidden)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hidden, []byte(keptBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o600); err != nil {
		t.Fatal(err)
	}
	// TempDir's cleanup needs it back, and says so if this fails.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	err := a.cmdAccountSet()
	if err == nil {
		t.Fatal("set: no refusal")
	}
	for _, want := range []string{"File: " + nativePath(hidden), "permission denied", "Kept: Nothing was written.", "chmod u+x '" + dir + "'"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if _, err := os.Lstat(c[0]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file was made ahead of it: %v", err)
	}
}

// A file that opens and then fails to read. Named, it is refused like one that
// won't open. Found, reads pass over it and 'account set' refuses it. It was
// recorded before the read, and the edit then worked from no document at all.
func TestConfigThatFailsToRead(t *testing.T) { // [dcmpp]
	const mem = "/proc/self/mem"
	if !isRegularFile(mem) {
		t.Skip("needs a file that opens and then fails to read, which " + mem + " is on Linux")
	}
	named := createApp(t, newPrinter())
	t.Setenv("GITSBY_CONFIG", mem)
	if err := named.cfg.load(named.opt); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Errorf("named: load err = %v, want the can't-be-read refusal", err)
	}
	found := createApp(t, newPrinter())
	file := defaultConfigFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := madeSymlink(mem, file); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
	if err := found.cfg.load(found.opt); err != nil {
		t.Fatalf("found: load: %v", err)
	}
	if found.cfg.file != "" {
		t.Fatalf("reads took up a file that fails to read: %q", found.cfg.file)
	}
	if _, err := found.accountSetPlan(); err == nil || !strings.HasPrefix(err.Error(), "An accounts file is already there, and it can't be read.") {
		t.Errorf("found: plan err = %v, want the unreadable refusal", err)
	}
}

// A file that arrives between the load and the write is refused and kept, not
// replaced by the one this run planned from nothing.
func TestAccountSetRefusesAFileThatAppeared(t *testing.T) { // [dcmjw]
	a := createApp(t, newPrinter())
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	file := putDefaultConfig(t, keptBody)
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "turned up while this ran") {
		t.Errorf("set: err = %v, want the turned-up refusal", err)
	}
	if got := readBack(t, file); got != keptBody {
		t.Errorf("the file that turned up changed:\n%q", got)
	}
}

// A link to a missing file is refused, and nothing is made where it points: that
// is often a synced or unmounted folder that will come back.
func TestAccountSetRefusesALinkToNothing(t *testing.T) { // [dcmjx]
	a := createApp(t, newPrinter())
	file := defaultConfigFile()
	target := filepath.Join(homeDir(), "dot", "config.shcl")
	for _, dir := range []string{filepath.Dir(file), filepath.Dir(target)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := madeSymlink(target, file); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	err := a.cmdAccountSet()
	if err == nil {
		t.Fatal("set: no refusal")
	}
	for _, want := range []string{"is a link to something that isn't there", "Link: "} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("something was made where the link points: %v", err)
	}
}

// A folder where the file goes is named as a folder, not blamed on permissions.
func TestAccountSetRefusesSomethingElseInTheWay(t *testing.T) { // [dcmjy]
	a := createApp(t, newPrinter())
	if err := os.MkdirAll(defaultConfigFile(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	_, err := a.accountSetPlan()
	if err == nil {
		t.Fatal("plan: no refusal")
	}
	for _, want := range []string{"isn't a file", "It is a folder"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
}

func TestUnreadableFix(t *testing.T) { // [dcmjz]
	tests := []struct {
		goos, file string
		cause      error
		want       []string
	}{
		{"linux", "/h/c.shcl", fs.ErrPermission, []string{"Make it readable, then run this again:", "  chmod u+r '/h/c.shcl'"}},
		{"linux", "/h/it's.shcl", fs.ErrPermission, []string{"Make it readable, then run this again:", `  chmod u+r '/h/it'\''s.shcl'`}},
		{"windows", "C:/c.shcl", fs.ErrPermission, []string{"Give your account read access to it, then run this again."}},
		{"linux", "/h/c.shcl", errors.New("input/output error"), []string{"Run this again once it can be read."}},
	}
	for _, tt := range tests {
		if got := unreadableFix(tt.goos, tt.file, tt.cause); !slices.Equal(got, tt.want) {
			t.Errorf("unreadableFix(%q, %q, %v) = %q, want %q", tt.goos, tt.file, tt.cause, got, tt.want)
		}
	}
}

// A refusal comes out of preflight, ahead of the plan and the prompt, and nothing
// is left for the plan to show.
func TestAccountSetRefusesBeforeThePlan(t *testing.T) { // [dcnrn]
	for _, tc := range []struct{ body, key, value, want string }{
		{keptBody, "protocol", "git", "isn't a protocol gitsby uses"},
		{keptBody, "host", "a b", "isn't a plain host name"},
		{"account: work\n\tpath: /a\n\tpath: /b\n", "path", driveFolder("/c"), "Edit it by hand"},
	} {
		a, _ := setApp(t, tc.body, "work", tc.key, tc.value)
		err := a.preflight()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: preflight err = %v, want %q", tc.key, tc.value, err, tc.want)
		}
		if a.set != nil {
			t.Errorf("%s %s: a refused plan was kept", tc.key, tc.value)
		}
	}
}

// The save keeps every line it didn't edit, however it was typed. The plan says
// when it can't, which is when the module writes the whole file in its own layout.
func TestAccountSetPlanSaysWhenTheFileIsReshaped(t *testing.T) { // [dcnrp]
	canon := "account: work\n\thost: github.com\n"
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"canonical", canon, false},
		{"spaces", "account: work\n    host: github.com\n", false},
		{"key case", "account: work\n\tHost: github.com\n", false},
		{"line ends", "account: work\r\n\thost: github.com\r\n", false},
		{"mark", utf8BOM + canon, false},
		{"comment spacing", "account: work\n\thost: github.com    # old\n", false},
		// A key added under a dotted line is one the module can't keep lines for.
		{"dotted, added", "account.work.email: a@b.c\n", true},
		{"dotted, changed", "account.work.host: github.com\n", false},
	} {
		p, out, _ := testPrinter()
		a, file := setApp(t, tc.body, "work", "host", "gitea.com")
		a.out = p
		if err := a.preflight(); err != nil {
			t.Fatalf("%s: preflight: %v", tc.name, err)
		}
		if a.set.reshapes != tc.want {
			t.Errorf("%s: reshapes = %v, want %v", tc.name, a.set.reshapes, tc.want)
		}
		a.preview("account-set")
		if got := strings.Contains(out.String(), "also:    the rest of the file"); got != tc.want {
			t.Errorf("%s: plan line shown = %v, want %v:\n%s", tc.name, got, tc.want, out)
		}
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("%s: set: %v", tc.name, err)
		}
		got := readBack(t, file)
		if want := strings.Replace(tc.body, "github.com", "gitea.com", 1); !tc.want && got != want {
			t.Errorf("%s: got:\n%q\nwant:\n%q", tc.name, got, want)
		}
		if tc.want && got != "account:\n\twork:\n\t\temail: a@b.c\n\t\thost: gitea.com\n" {
			t.Errorf("%s: got:\n%q", tc.name, got)
		}
	}
}

// The plan's was: and becomes: are lines of the file before and after, as typed.
// Built from the key and value, they lower-cased the key, and dropped the quotes
// and comment the module keeps.
func TestAccountSetPlanShowsTheFileLines(t *testing.T) { // [dfgwe]
	for _, tc := range []struct {
		name, body, key, value, was, becomes string
	}{
		{"comment", "account: work\n\tEmail: \"a@b.c\"   # work mail\n", "email", "c@d.e", `Email: "a@b.c"   # work mail`, `Email: "c@d.e"   # work mail`},
		{"single quotes", "account: work\n\tname: 'Bob'\n", "name", "Bob Smith", "name: 'Bob'", "name: 'Bob Smith'"},
		{"dotted", "account.work.host: github.com\n", "host", "gitea.com", "account.work.host: github.com", "account.work.host: gitea.com"},
		{"line ends", "account: work\r\n\tHost: github.com\r\n", "host", "gitea.com", "Host: github.com", "Host: gitea.com"},
		{"mark", utf8BOM + "account: work\n\thost: github.com\n", "host", "gitea.com", "host: github.com", "host: gitea.com"},
		{"second block", "account: home\n\thost: a.example\naccount: work\n\tHOST: b.example  # b\n", "host", "c.example", "HOST: b.example  # b", "HOST: c.example  # b"},
		{"needs quotes", "account: work\n\tname: Bob\n", "name", "Bob # Smith", "name: Bob", `name: "Bob # Smith"`},
		// The old value isn't on the key's line, so was: names it as read.
		{"dash list", "account: work\n\tpath:\n\t\t- /a\n", "path", "/c", "path: [/a]", "path: /c"},
		{"fenced", "account: work\n\tname: ```\n\t\tBob\n\t\t```\n", "name", "Al", "name: Bob", "name: Al"},
	} {
		p, out, _ := testPrinter()
		a, file := setApp(t, tc.body, "work", tc.key, tc.value)
		a.out = p
		if err := a.preflight(); err != nil {
			t.Fatalf("%s: preflight: %v", tc.name, err)
		}
		a.preview("account-set")
		var was, becomes string
		for line := range strings.Lines(out.String()) {
			line = strings.TrimRight(line, "\n")
			if _, v, ok := strings.Cut(line, "  was:     "); ok {
				was = v
			}
			if _, v, ok := strings.Cut(line, "  becomes: "); ok {
				becomes = v
			}
		}
		if was != tc.was || becomes != tc.becomes {
			t.Errorf("%s: was %q, becomes %q; want %q, %q:\n%s", tc.name, was, becomes, tc.was, tc.becomes, out)
		}
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("%s: set: %v", tc.name, err)
		}
		lineIn := func(text, want string) bool {
			for line := range strings.Lines(text) {
				if strings.TrimSpace(strings.TrimPrefix(line, utf8BOM)) == want {
					return true
				}
			}
			return false
		}
		if !lineIn(tc.body, was) && !strings.Contains(tc.body, "\t\t") {
			t.Errorf("%s: was: %q isn't a line of the file before", tc.name, was)
		}
		if got := readBack(t, file); !lineIn(got, becomes) {
			t.Errorf("%s: becomes: %q isn't a line of the file written:\n%s", tc.name, becomes, got)
		}
	}
}

// A line the read dropped comes back as it was when the edit keeps the rest of
// the file. An edit that rewrites the file would lose it, and that is refused
// ahead of the plan.
func TestAccountSetKeepsALineItCouldntRead(t *testing.T) { // [ddcbm]
	body := "account: work\n\temail: a@x\n* stray\naccount: home\n\temail: h@x\n\tname: H\n"
	a, file := setApp(t, body, "home", "email", "n@x")
	if err := a.preflight(); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if a.set.reshapes {
		t.Errorf("plan says the file is reshaped")
	}
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got, want := readBack(t, file), strings.Replace(body, "h@x", "n@x", 1); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}

	a, file = unsetApp(t, body, "home", "name")
	plan, done, err := a.accountUnsetPlan()
	if err != nil || done {
		t.Fatalf("unset plan: done = %v, err = %v", done, err)
	}
	a.set = &plan
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if got, want := readBack(t, file), strings.Replace(body, "\tname: H\n", "", 1); got != want {
		t.Errorf("unset got:\n%q\nwant:\n%q", got, want)
	}

	// A key added under a dotted line rewrites the file, and the rewrite keeps a
	// line it couldn't read. One past the depth cap it can't keep, so that's refused.
	a, file = setApp(t, "account.work.email: a@x\n* stray\n", "work", "name", "N")
	if err := a.preflight(); err != nil || !a.set.reshapes {
		t.Fatalf("rewrite over a kept line: err = %v, reshapes = %v", err, a.set.reshapes)
	}
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("rewrite over a kept line: %v", err)
	}
	if got := readBack(t, file); !strings.Contains(got, "\n* stray\n") || !strings.Contains(got, "name: N") {
		t.Errorf("rewrite over a kept line:\n%q", got)
	}
	deep := "account.work.email: a@x\nd:\n"
	for i := 1; i <= shcl.MaxDepth+1; i++ {
		deep += strings.Repeat("\t", i) + "d:\n"
	}
	a, file = setApp(t, deep, "work", "name", "N")
	if err := a.preflight(); err == nil || !strings.Contains(err.Error(), "Edit it by hand") {
		t.Errorf("rewrite over a lost line: err = %v", err)
	}
	if got := readBack(t, file); got != deep {
		t.Errorf("refused edit changed the file:\n%q", got)
	}
}

// protocol takes the two values gitsby acts on, in any case, and writes them lower.
func TestAccountSetProtocol(t *testing.T) { // [dcnrq]
	a, file := setApp(t, keptBody, "work", "protocol", "SSH")
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := readBack(t, file); !strings.Contains(got, "\tprotocol: ssh\n") {
		t.Errorf("got %q", got)
	}
}

func TestLookupFix(t *testing.T) { // [dcmpq]
	quoted := filepath.Join(t.TempDir(), "it's")
	if err := os.Mkdir(quoted, 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		goos, file string
		cause      error
		want       []string
	}{
		{"linux", "/h/c.shcl", errors.New("input/output error"), []string{"Run this again once it can be looked up."}},
		{"windows", "C:/h/c.shcl", fs.ErrPermission, []string{"Give your account access to the folder it is in, then run this again."}},
		{"linux", filepath.Join(quoted, "c.shcl"), fs.ErrPermission, []string{"Make the folder it is in searchable, then run this again:", "  chmod u+x " + shellQuote(quoted)}},
		{"linux", "/nonexistent-top/h/c.shcl", fs.ErrPermission, []string{"Make the folders above it searchable, then run this again."}},
	}
	for _, tc := range tests {
		if got := lookupFix(tc.goos, tc.file, tc.cause); !slices.Equal(got, tc.want) {
			t.Errorf("lookupFix(%s, %s, %v) = %q, want %q", tc.goos, tc.file, tc.cause, got, tc.want)
		}
	}
}

// The item's case: two edits of one file at once, each saving the file whole. A
// run that says it wrote keeps its key, and at most one of the two refuses.
func TestAccountSetKeepsBothOfTwoEditsAtOnce(t *testing.T) { // [dcnk9]
	for try := range 20 {
		first, file := setApp(t, keptBody, "work", "email", "x@example.com")
		second := newApp(newPrinter())
		second.opt = first.opt
		if err := second.cfg.load(second.opt); err != nil {
			t.Fatalf("load: %v", err)
		}
		second.cmd = command{name: "account-set", arg: "work", arg2: "name", arg3: "Ada", mutating: true}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, a := range []*app{first, second} {
			wg.Go(func() { errs[i] = a.cmdAccountSet() })
		}
		wg.Wait()
		got := readBack(t, file)
		if errs[0] != nil && errs[1] != nil {
			t.Fatalf("try %d: both refused: %v; %v", try, errs[0], errs[1])
		}
		for i, want := range []string{"email: x@example.com", "name: Ada"} {
			switch {
			case errs[i] == nil && !strings.Contains(got, want):
				t.Fatalf("try %d: a run wrote %q and the file lacks it:\n%s", try, want, got)
			case errs[i] != nil && !strings.HasPrefix(errs[i].Error(), "The accounts file changed while this ran."):
				t.Fatalf("try %d: err = %v, want the changed refusal", try, errs[i])
			}
		}
	}
}

// A file written after the load is refused and kept, not saved over with what the
// plan read. The lock goes with the run.
func TestAccountSetRefusesAFileThatChanged(t *testing.T) { // [dcnka]
	a, file := setApp(t, keptBody, "work", "email", "x@example.com")
	const since = "account: work\n\tghaccount: keepme\n\tname: Ada\n"
	if err := os.WriteFile(file, []byte(since), 0o600); err != nil {
		t.Fatal(err)
	}
	err := a.cmdAccountSet()
	if err == nil {
		t.Fatal("set: no refusal")
	}
	for _, want := range []string{"The accounts file changed while this ran.", "File: " + nativePath(file), "Kept: Nothing was written."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if got := readBack(t, file); got != since {
		t.Errorf("the changed file was saved over:\n%q", got)
	}
	if _, err := os.Lstat(file + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the lock was left behind: %v", err)
	}
}

// A held lock is waited on and then refused by name. Unlocking removes this run's
// own lock, and leaves alone one another run made in its place.
func TestLockAccountsFile(t *testing.T) { // [dcnkb]
	file := filepath.Join(t.TempDir(), "config.shcl")
	lock := file + ".lock"
	unlock, err := lockAccountsFile(file, 0)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := lockAccountsFile(file, 60*time.Millisecond); err == nil || !strings.Contains(err.Error(), "Lock: "+nativePath(lock)) {
		t.Errorf("second lock: err = %v, want the refusal naming the lock", err)
	}
	unlock()
	if _, err := os.Lstat(lock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unlock left the lock: %v", err)
	}
	if unlock, err = lockAccountsFile(file, 0); err != nil {
		t.Fatalf("relock: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	unlock()
	if _, err := os.Lstat(lock); err != nil {
		t.Errorf("unlock removed a lock it didn't make: %v", err)
	}
}

// Another run's lock can keep the device and inode ours had, as on UFS, where a
// freed inode number goes straight to the next new file. Writing over ours in
// place gives the same on any filesystem.
func TestUnlockLeavesALockInItsInode(t *testing.T) { // [ddgnj]
	lock := filepath.Join(t.TempDir(), "config.shcl") + ".lock"
	unlock, err := lockAccountsFile(strings.TrimSuffix(lock, ".lock"), 0)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	before, err := os.Lstat(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(lock)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("the lock written over lost its identity, so this tests nothing")
	}
	unlock()
	if _, err := os.Lstat(lock); err != nil {
		t.Errorf("unlock removed a lock it didn't make: %v", err)
	}
}

// git writes ~/.gitconfig when it's there, else ~/.config/git/config when that is, else
// ~/.gitconfig. git var lists them in that reading order.
func TestGlobalWriteFile(t *testing.T) { // [dffzy]
	files := []string{"/h/.config/git/config", "/h/.gitconfig"}
	tests := []struct {
		have []string
		want string
	}{
		{nil, "/h/.gitconfig"},
		{[]string{"/h/.config/git/config"}, "/h/.config/git/config"},
		{[]string{"/h/.gitconfig"}, "/h/.gitconfig"},
		{files, "/h/.gitconfig"},
	}
	for _, tc := range tests {
		if got := globalWriteFile(files, func(f string) bool { return slices.Contains(tc.have, f) }); got != tc.want {
			t.Errorf("with %q there, globalWriteFile = %q, want %q", tc.have, got, tc.want)
		}
	}
	if got := globalWriteFile([]string{"/g"}, func(string) bool { return false }); got != "/g" {
		t.Errorf("GIT_CONFIG_GLOBAL alone gives %q, want /g", got)
	}
	if got := globalWriteFile(nil, func(string) bool { return true }); got != "" {
		t.Errorf("no file gives %q, want none", got)
	}
}

// apply asked git var for the global files in its plan, its write and the listing,
// and account list asked it with no fragment folder to point at
// (2026111910222745).
func TestGlobalConfigsAskedOnce(t *testing.T) { // [dfr3p]
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	log := filepath.Join(root, "git.log")
	fakeTool(t, "git", `echo "$*" >> '`+log+`'; exec '`+realGit+`' "$@"`)
	global := filepath.Join(root, ".gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	asked := func() int {
		got, _ := os.ReadFile(log) // no log is no git run
		return strings.Count(string(got), "var GIT_CONFIG_GLOBAL\n")
	}
	cfg := writeConfig(t, "account: b\n\tpath: /srv/b\n\temail: b@example.com\n")
	a := newApp(newPrinter())
	a.cfg = cfg
	if stale := cfg.relativeManagedIncludes(); stale != nil || cfg.liveManagedIncludes() != nil {
		t.Errorf("rules found with no fragment folder: %v", stale)
	}
	if n := asked(); n != 0 {
		t.Errorf("with no fragment folder, git var ran %d times, want 0", n)
	}
	a.preview("account-apply")
	if err := a.cmdAccountApply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := cfg.liveManagedIncludes(); len(got) != 1 || got[0].file != filepath.ToSlash(global) {
		t.Errorf("after apply, liveManagedIncludes = %v, want one rule in %s", got, global)
	}
	if n := asked(); n != 1 {
		t.Errorf("plan, apply and listing ran git var %d times, want 1", n)
	}
}

// The cache is keyed on what git reads to find the files, so moving one asks again.
func TestGlobalConfigsFollowTheEnvironment(t *testing.T) { // [dfr3q]
	root := t.TempDir()
	t.Setenv("PATH", root) // a fresh key, whatever ran before
	first, second := filepath.ToSlash(filepath.Join(root, "a")), filepath.ToSlash(filepath.Join(root, "b"))
	t.Setenv("GIT_CONFIG_GLOBAL", first)
	if got := globalGitConfigs(); !slices.Equal(got, []string{first}) {
		t.Errorf("globalGitConfigs() = %q, want %q", got, first)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", second)
	if got := globalGitConfigs(); !slices.Equal(got, []string{second}) {
		t.Errorf("after a move, globalGitConfigs() = %q, want %q", got, second)
	}
	got := globalGitConfigs()
	got[0] = "changed"
	if again := globalGitConfigs(); !slices.Equal(again, []string{second}) {
		t.Errorf("a caller's edit reached the cache: %q", again)
	}
}

func TestLockFix(t *testing.T) { // [dcnkc]
	tests := []struct {
		goos, lock string
		want       []string
	}{
		{"linux", "/h/c.shcl.lock", []string{"If no other gitsby is running, a run that was stopped left it behind. Remove it, then run this again:", "  rm '/h/c.shcl.lock'"}},
		{"windows", "C:/h/c.shcl.lock", []string{"If no other gitsby is running, a run that was stopped left it behind. Remove it, then run this again."}},
		{"linux", "/h/it's/c.shcl.lock", []string{"If no other gitsby is running, a run that was stopped left it behind. Remove it, then run this again:", `  rm '/h/it'\''s/c.shcl.lock'`}},
	}
	for _, tc := range tests {
		if got := lockFixFor(tc.goos, tc.lock, accountsLock.who); !slices.Equal(got, tc.want) {
			t.Errorf("lockFixFor(%s, %s) = %q, want %q", tc.goos, tc.lock, got, tc.want)
		}
	}
}

// Every variable set here decides which account the rest of the run acts as, so
// one that can't be set stops the run rather than leaving half an account applied.
// A NUL byte is a value no process environment can hold.
func TestSettingTheAccountEnvStopsOnFailure(t *testing.T) { // [dd5g7]
	for _, name := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GITSBY_TEST_ENV"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	var ue *usageError
	if err := setEnv("GITSBY_TEST_ENV", "a\x00b"); !errors.As(err, &ue) || !strings.Contains(err.Error(), "Couldn't set GITSBY_TEST_ENV") {
		t.Errorf("setEnv with a NUL = %v, want a usage error naming it", err)
	}
	if err := gitConfigEnv("user.name", "a\x00b"); err == nil {
		t.Error("gitConfigEnv with a NUL went on as if it had worked")
	}
	if count, set := os.LookupEnv("GIT_CONFIG_COUNT"); set {
		t.Errorf("GIT_CONFIG_COUNT = %q after its value failed to set, so git reads a half-written entry", count)
	}
}

// unsetApp is setApp for 'account unset': a run pointed at a real accounts file.
func unsetApp(t *testing.T, body, name, key string) (*app, string) {
	t.Helper()
	a, file := setApp(t, body, name, key, "")
	a.cmd = command{name: "account-unset", arg: name, arg2: key, mutating: true}
	return a, file
}

// Every line of the key goes, a repeated one included, and every other line of the
// file stays as typed: its spacing, its comments, the other block's key of the same
// name. A blank line above a removed one goes with it.
func TestAccountUnsetRemovesEveryLine(t *testing.T) { // [dd83g]
	body := "# mine\naccount: work\n    email: a@x   # trailing\n    path: /srv/w\n\n    path: /srv/w2\naccount: home\n    path: /srv/h\n"
	a, file := unsetApp(t, body, "Work", "PATH")
	plan, done, err := a.accountUnsetPlan()
	if err != nil || done {
		t.Fatalf("plan: done = %v, err = %v", done, err)
	}
	want := []goneLine{{4, "path: /srv/w"}, {6, "path: /srv/w2"}}
	if !slices.Equal(plan.gone, want) || plan.reshapes {
		t.Errorf("plan: gone = %v, reshapes = %v; want %v and no reshape", plan.gone, plan.reshapes, want)
	}
	a.set = &plan
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if got := readBack(t, file); got != "# mine\naccount: work\n    email: a@x   # trailing\naccount: home\n    path: /srv/h\n" {
		t.Errorf("file after unset:\n%s", got)
	}
}

// The plan names every line the unset takes out: a comment above the key, the
// lines under it and the comments among them, each by its number. The module
// takes those with the key, and the plan named only the key's own line. Checked
// against what left the file, worked out apart from the plan's own code.
func TestAccountUnsetPlanNamesEveryLineThatGoes(t *testing.T) { // [dfg0h]
	issue := "account: work\n\temail: a@x\n\t# about path\n\tpath: /srv/w\n\t\t# note\n\t\tsub: x\n\t\tmore: y\n\t# about host\n\thost: gitea.com\naccount: home\n\tpath: /srv/h\n"
	cases := []struct {
		body, key string
		want      []goneLine
	}{
		{issue, "path", []goneLine{{3, "# about path"}, {4, "path: /srv/w"}, {5, "# note"}, {6, "sub: x"}, {7, "more: y"}}},
		{issue, "host", []goneLine{{8, "# about host"}, {9, "host: gitea.com"}}},
		{"account: work\n\tpath:\n\t\t- /a\n\t\t# mid\n\t\t- /b\n\temail: e@x\n", "path", []goneLine{{2, "path:"}, {3, "- /a"}, {4, "# mid"}, {5, "- /b"}}},
		{"account: work\n\temail: e@x # tr\n\n\n\t# c1\n\n\t# c2\n\tname: N\n\temail: f\n", "name", []goneLine{{5, "# c1"}, {7, "# c2"}, {8, "name: N"}}},
		// The same comment over the same key in another block: the one that goes is
		// the one named.
		{"account: work\n\t# p\n\tpath: /a\naccount: home\n\t# p\n\tpath: /a\n", "path", []goneLine{{2, "# p"}, {3, "path: /a"}}},
		// Of 2 like comments in the block, the one above the key.
		{"account: work\n\t# x\n\tpath: /a\n\t# x\n\temail: e\n", "path", []goneLine{{2, "# x"}, {3, "path: /a"}}},
	}
	for _, c := range cases {
		a, file := unsetApp(t, c.body, "work", c.key)
		plan, done, err := a.accountUnsetPlan()
		if err != nil || done || plan.reshapes {
			t.Fatalf("%q: done = %v, reshapes = %v, err = %v", c.body, done, plan.reshapes, err)
		}
		if !slices.Equal(plan.gone, c.want) || len(plan.added) > 0 {
			t.Errorf("%q unset %s: plan names\n%v\nwant\n%v\nand adds %v", c.body, c.key, plan.gone, c.want, plan.added)
		}
		a.set = &plan
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("unset: %v", err)
		}
		// By text: of 2 like lines, either one going leaves the same file.
		if left := linesLeft(c.body, readBack(t, file)); !slices.Equal(texts(plan.gone), texts(left)) {
			t.Errorf("%q unset %s: plan names\n%v\nbut the file lost\n%v", c.body, c.key, plan.gone, left)
		}
	}
	// A save that rewrites the file has no line numbers to give, and still names
	// the comment that goes with the key.
	a, _ := unsetApp(t, "account: work\n\tpath: /a\naccount: home\n\tpath: /h\naccount: work\n\t# again\n\tpath: /a\n", "work", "path")
	plan, _, err := a.accountUnsetPlan()
	if err != nil || !plan.reshapes || !slices.Contains(plan.gone, goneLine{0, "# again"}) {
		t.Errorf("rewrite: reshapes = %v, gone = %v, err = %v; want the comment, unnumbered", plan.reshapes, plan.gone, err)
	}
}

// The module folds a line into an earlier one with the same value, and the save that follows rewrites the file without it. The plans named only the lines the module kept, so A, B, A listed 2 lines and the save took 3.
func TestUnsetPlanNamesAFoldedRepeat(t *testing.T) { // [dg839]
	cases := []struct {
		body    string
		gone    []string
		reshape bool
		saved   string
	}{
		{"account: work\n\temail: a@x\n\temail: b@x\n\temail: a@x\n\tname: N\n", []string{"email: a@x", "email: a@x", "email: b@x"}, false, ""},
		{"account: work\n\temail: a@x\n\temail: a@x\n\tname: N\n", []string{"email: a@x", "email: a@x"}, false, ""},
		// Not in the save's layout, so the folded line comes after the compare's.
		{"account: work\n    email: a@x\n    email: b@x\n    email: a@x\n    name: N\n", []string{"email: a@x", "email: a@x", "email: b@x"}, true, ""},
		// Another key's fold goes in the same rewrite.
		{"account: work\n\temail: a@x\n\temail: b@x\n\temail: a@x\n\tname: N\nprotocol: ssh\nprotocol: ssh\n", []string{"email: a@x", "email: a@x", "email: b@x", "protocol: ssh"}, false, "protocol: ssh\n"},
	}
	for _, c := range cases {
		a, file := unsetApp(t, c.body, "work", "email")
		plan, done, err := a.accountUnsetPlan()
		if err != nil || done || plan.unlisted || plan.reshapes != c.reshape {
			t.Fatalf("%q: done = %v, unlisted = %v, reshapes = %v, err = %v", c.body, done, plan.unlisted, plan.reshapes, err)
		}
		if !slices.Equal(texts(plan.gone), c.gone) || len(plan.added) > 0 {
			t.Errorf("%q: plan removes %v and adds %v; want %v", c.body, plan.gone, plan.added, c.gone)
		}
		a.set = &plan
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("unset: %v", err)
		}
		if got := readBack(t, file); got != "account: work\n\tname: N\n"+c.saved {
			t.Errorf("%q: saved\n%s", c.body, got)
		}
	}
	// Printed, one remove: line each.
	a, _ := unsetApp(t, cases[0].body, "work", "email")
	plan, _, err := a.accountUnsetPlan()
	if err != nil {
		t.Fatal(err)
	}
	p, buf, _ := testPrinter()
	a.out, a.set = p, &plan
	a.preview("account-set")
	out := buf.String()
	if n := strings.Count(out, "remove:  email: a@x"); n != 2 || strings.Contains(out, "also:") {
		t.Errorf("plan names email: a@x %d times, want 2, and no also: line:\n%s", n, out)
	}
}

// account set over A, A writes the new value on the first line and drops the second, which the plan didn't name. A rewrite for another reason drops another key's fold too. A save that keeps lines names nothing more.
func TestSetPlanNamesAFoldedRepeat(t *testing.T) { // [dg83a]
	cases := []struct {
		body, key string
		folded    []goneLine
		lost      []string
		reshape   bool
	}{
		{"account: work\n\temail: a@x\n\tname: N\n\temail: a@x\n", "email", []goneLine{{4, "email: a@x"}}, []string{"email: a@x", "email: a@x"}, false},
		{"account: work\n    email: a@x\n    name: N\n    email: a@x # tr\n", "email", []goneLine{{4, "email: a@x # tr"}}, nil, true},
		{"account: work\n\temail: a@x\n\tname: N\n\temail: a@x\n", "name", nil, []string{"name: N"}, false},
		// A key added under a dotted line rewrites the file, which drops another key's fold.
		{"account.work.host: h\naccount.work.email: a@x\naccount.work.email: a@x\n", "name", []goneLine{{3, "account.work.email: a@x"}}, nil, true},
	}
	for _, c := range cases {
		a, file := setApp(t, c.body, "work", c.key, "z@x")
		plan, err := a.accountSetPlan()
		if err != nil || plan.reshapes != c.reshape {
			t.Fatalf("%q: reshapes = %v, err = %v", c.body, plan.reshapes, err)
		}
		if !slices.Equal(plan.folded, c.folded) {
			t.Errorf("%q set %s: plan drops %v; want %v", c.body, c.key, plan.folded, c.folded)
		}
		p, buf, _ := testPrinter()
		a.out, a.set = p, &plan
		a.preview("account-set")
		out := buf.String()
		for _, f := range c.folded {
			if want := "remove:  line " + strconv.Itoa(f.num) + ", " + f.text; !strings.Contains(out, want) {
				t.Errorf("%q: plan has no %q:\n%s", c.body, want, out)
			}
		}
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("set: %v", err)
		}
		if c.lost != nil {
			if left := linesLeft(c.body, readBack(t, file)); !slices.Equal(texts(left), c.lost) {
				t.Errorf("%q set %s: the file lost %v; want %v", c.body, c.key, left, c.lost)
			}
		}
	}
}

// A key on a dotted line leaves its blocks behind as lines of their own when it
// goes, and the plan names those too. It named only the key line, so the save
// wrote lines the plan never showed. Checked both ways against what the save
// wrote, worked out apart from the plan's own code.
func TestAccountUnsetPlanNamesLinesTheSaveAdds(t *testing.T) { // [dfh9q]
	cases := []struct {
		body, key   string
		gone, added []string
	}{
		{"account.work.email: a@x\naccount.work.name: Me\n", "email", []string{"account.work.email: a@x"}, []string{"account:", "work:"}},
		{"account.work.email: a@x\n", "email", []string{"account.work.email: a@x"}, []string{"account:", "work:"}},
		// Under another dotted line of the block, nothing comes back.
		{"# mine\naccount.work.name: Me\naccount.work.email: a@x # tr\n", "email", []string{"account.work.email: a@x # tr"}, nil},
		{"account: work\n\temail: a@x\naccount.work.name: Me\n", "name", nil, nil},
	}
	for _, c := range cases {
		a, file := unsetApp(t, c.body, "work", c.key)
		plan, done, err := a.accountUnsetPlan()
		if err != nil || done || plan.unlisted {
			t.Fatalf("%q: done = %v, unlisted = %v, err = %v", c.body, done, plan.unlisted, err)
		}
		if c.gone != nil && (!slices.Equal(texts(plan.gone), c.gone) || !slices.Equal(texts(plan.added), c.added)) {
			t.Errorf("%q unset %s: plan removes %v and adds %v; want %v and %v", c.body, c.key, plan.gone, plan.added, c.gone, c.added)
		}
		a.set = &plan
		if err := a.cmdAccountSet(); err != nil {
			t.Fatalf("unset: %v", err)
		}
		saved := readBack(t, file)
		if left := linesLeft(c.body, saved); !slices.Equal(texts(plan.gone), texts(left)) {
			t.Errorf("%q unset %s: plan removes %v, but the file lost %v", c.body, c.key, plan.gone, left)
		}
		if put := linesLeft(saved, c.body); !slices.Equal(texts(plan.added), texts(put)) {
			t.Errorf("%q unset %s: plan adds %v, but the file gained %v\n%s", c.body, c.key, plan.added, put, saved)
		}
	}
	// The plan prints them, and with more than the key line in it, the header names
	// no single line.
	a, _ := unsetApp(t, cases[0].body, "work", "email")
	plan, _, err := a.accountUnsetPlan()
	if err != nil {
		t.Fatal(err)
	}
	p, buf, _ := testPrinter()
	a.out, a.set = p, &plan
	a.preview("account-unset")
	out := buf.String()
	for _, want := range []string{"remove:  line 1, account.work.email: a@x", "add:     account:", "add:     work:"} {
		if !strings.Contains(out, want) {
			t.Errorf("plan is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, ", line 1\n") {
		t.Errorf("plan header names one line, though the save changes 3:\n%s", out)
	}
}

// Too much to compare is said rather than guessed.
func TestLineChangesGivesUpOnAHugeDiff(t *testing.T) { // [dfh9r]
	var b, f strings.Builder
	for i := range 2100 {
		fmt.Fprintf(&b, "b%d\n", i)
		fmt.Fprintf(&f, "f%d\n", i)
	}
	if _, _, ok := lineChanges(b.String(), f.String(), nil); ok {
		t.Error("a 2100 by 2100 line table was built")
	}
	// The shared tail needs no table, so a long file with its first line gone is
	// still listed.
	if gone, added, ok := lineChanges("k\n"+b.String(), b.String(), []int{1}); !ok || !slices.Equal(gone, []goneLine{{1, "k"}}) || len(added) != 0 {
		t.Errorf("a long file with one line gone: gone = %v, added = %v, ok = %v", gone, added, ok)
	}
}

func texts(lines []goneLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.text)
	}
	slices.Sort(out)
	return out
}

// linesLeft is the non-blank lines of before that after lacks, by a longest
// common subsequence, so it shares nothing with removedLines.
func linesLeft(before, after string) []goneLine {
	b, f := strings.Split(before, "\n"), strings.Split(after, "\n")
	lcs := make([][]int, len(b)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(f)+1)
	}
	for i := len(b) - 1; i >= 0; i-- {
		for j := len(f) - 1; j >= 0; j-- {
			if b[i] == f[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var gone []goneLine
	for i, j := 0, 0; i < len(b); {
		switch {
		case j < len(f) && b[i] == f[j]:
			i, j = i+1, j+1
		case j < len(f) && lcs[i][j+1] > lcs[i+1][j]:
			j++
		default:
			if strings.TrimSpace(b[i]) != "" {
				gone = append(gone, goneLine{i + 1, strings.TrimSpace(b[i])})
			}
			i++
		}
	}
	return gone
}

// A key nothing reads can go where the block has one, which is how the listing's
// ignored line gets cleared. One the block lacks is refused, so a typo on the
// command line isn't answered with "nothing to do".
func TestAccountUnsetTakesAKeyNothingReads(t *testing.T) { // [dd83h]
	body := "account: work\n\temial: a@x\n\temail: b@x\n"
	a, file := unsetApp(t, body, "work", "emial")
	plan, done, err := a.accountUnsetPlan()
	if err != nil || done || len(plan.gone) != 1 {
		t.Fatalf("plan: gone = %v, done = %v, err = %v", plan.gone, done, err)
	}
	a.set = &plan
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("unset: %v", err)
	}
	if got := readBack(t, file); got != "account: work\n\temail: b@x\n" {
		t.Errorf("file after unset:\n%s", got)
	}
	a, _ = unsetApp(t, body, "work", "emali")
	if _, _, err := a.accountUnsetPlan(); err == nil || !strings.Contains(err.Error(), "has no such line") {
		t.Errorf("an unknown key the block lacks: err = %v, want a refusal", err)
	}
}

// Nothing to take out is a finished run, not a refusal, and the file is left alone.
func TestAccountUnsetNothingToDo(t *testing.T) { // [dd83j]
	for _, tc := range []struct{ name, key string }{{"work", "host"}, {"wrok", "email"}} {
		a, file := unsetApp(t, keptBody, tc.name, tc.key)
		if _, done, err := a.accountUnsetPlan(); !done || err != nil {
			t.Errorf("%s %s: done = %v, err = %v; want done", tc.name, tc.key, done, err)
		}
		if got := readBack(t, file); got != keptBody {
			t.Errorf("%s %s: the file changed:\n%s", tc.name, tc.key, got)
		}
	}
	a := createApp(t, newPrinter())
	a.cmd = command{name: "account-unset", arg: "work", arg2: "email", mutating: true}
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, done, err := a.accountUnsetPlan(); !done || err != nil {
		t.Errorf("no file at all: done = %v, err = %v; want done", done, err)
	}
}

// Unreadable is not absent: with a discovered file that can't be read, nothing
// loaded, and the key may be in it.
func TestAccountUnsetRefusesAnUnreadableFile(t *testing.T) { // [dd83k]
	if isWindows() || os.Geteuid() == 0 {
		t.Skip("needs a file this user can't read: Windows has no 0200, and root reads through one")
	}
	a := createApp(t, newPrinter())
	a.cmd = command{name: "account-unset", arg: "work", arg2: "ghaccount", mutating: true}
	file := putDefaultConfig(t, keptBody)
	if err := os.Chmod(file, 0o200); err != nil {
		t.Fatal(err)
	}
	// Put back so nothing left over is unreadable; a failed restore changes no result.
	t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	_, done, err := a.accountUnsetPlan()
	if done || err == nil {
		t.Fatalf("plan: done = %v, err = %v; want a refusal", done, err)
	}
	for _, want := range []string{"can't be read", "File: " + nativePath(file), "permission denied", "chmod u+r '" + file + "'"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
}

// A flat file converted on read comes out without the key, as a set would leave
// it.
func TestAccountUnsetOnAConvertedFlatFile(t *testing.T) { // [dd83m]
	a, file := unsetApp(t, "# old\naccount.work.email = a@x\naccount.work.name = Al\n", "work", "name")
	plan, done, err := a.accountUnsetPlan()
	if err != nil || done || plan.converts {
		t.Fatalf("plan: converts = %v, done = %v, err = %v; want nothing left to convert", plan.converts, done, err)
	}
	a.set = &plan
	if err := a.cmdAccountSet(); err != nil {
		t.Fatalf("unset: %v", err)
	}
	got := readBack(t, file)
	if !strings.HasPrefix(got, "# old\n\naccount: work\n\temail: a@x\n") || strings.Contains(got, "Al") {
		t.Errorf("file after unset:\n%s", got)
	}
}

// A write that fails keeps the OS's reason, and only a permissions error gets the
// permissions fix. Every write in the account commands refused with "check
// permissions", a full disk and a read-only filesystem included.
func TestWriteRefusalNamesPermissionsOnlyWhenTheyAreTheCause(t *testing.T) { // [ddf45]
	const permFix = "Make the folder it is in writable, then run this again."
	causes := []struct {
		err  error
		perm bool
	}{
		{&fs.PathError{Op: "open", Path: "/h/c.shcl", Err: fs.ErrPermission}, true},
		{&fs.PathError{Op: "open", Path: "/h/c.shcl", Err: errors.New("read-only file system")}, false},
		{&fs.PathError{Op: "write", Path: "/h/c.shcl", Err: errors.New("no space left on device")}, false},
		{&fs.PathError{Op: "open", Path: "/h/c.shcl", Err: errors.New("is a directory")}, false},
		{errors.New("/h/c.shcl: not a regular file"), false},
	}
	for _, c := range causes {
		err := writeRefusal("Couldn't save the accounts file.", "Saving it", c.err, "Nothing was written.", permFix, noteLines("File", "/h/c.shcl"))
		msg := err.Error()
		if !strings.Contains(msg, "Why:  Saving it failed with: "+causeText(c.err)+".") {
			t.Errorf("%v: the reason is missing:\n%s", c.err, msg)
		}
		if got := strings.Contains(msg, "writable"); got != c.perm {
			t.Errorf("%v: permissions fix shown = %v, want %v:\n%s", c.err, got, c.perm, msg)
		}
		if !errors.Is(err, c.err) {
			t.Errorf("%v: the cause is not on the chain", c.err)
		}
		// The module's own refusals have their path in the text, and come through as is.
		var pe *fs.PathError
		if errors.As(c.err, &pe) && strings.Count(msg, "/h/c.shcl") != 1 {
			t.Errorf("%v: the path should be on its File line only:\n%s", c.err, msg)
		}
	}
}

// The review's case through 'account apply': a folder where a fragment goes. It
// said to check permissions on the folder above and dropped "is a directory".
func TestAccountApplyKeepsTheReasonAFragmentFailed(t *testing.T) { // [ddf46]
	if isWindows() {
		t.Skip("Windows refuses a write to a folder as access denied, which is a permissions error")
	}
	cfg := writeConfig(t, "account: b\n\tpath: /srv/b\n\tghaccount: bacct\n")
	a := newApp(newPrinter())
	a.cfg = cfg
	fragment := filepath.Join(filepath.FromSlash(cfg.includeDir()), cfg.fragmentNames()["b"])
	if err := os.MkdirAll(fragment, 0o700); err != nil {
		t.Fatal(err)
	}
	err := a.cmdAccountApply()
	if err == nil {
		t.Fatal("apply: no refusal")
	}
	for _, want := range []string{"File: " + nativePath(fragment), "Why:  Writing it failed with: is a directory.", "Your global git config"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if strings.Contains(err.Error(), "ermission") {
		t.Errorf("refusal blames permissions:\n%s", err)
	}
}

// A failed apply emptied a fragment the global config already included, since it
// was cut to nothing and then written a key at a time (2026110912215201).
func TestAccountApplyFailureKeepsTheFragment(t *testing.T) { // [df35e]
	if isWindows() {
		t.Skip("the fake git is a shell script")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	const old = "[user]\n\tname = Before\n"
	setup := func(t *testing.T) (*app, string) {
		t.Helper()
		global := filepath.Join(t.TempDir(), ".gitconfig")
		if err := os.WriteFile(global, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", global)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		cfg := writeConfig(t, "account: b\n\tpath: /srv/b\n\tghaccount: bacct\n\tname: B\n\temail: b@example.com\n")
		a := newApp(newPrinter())
		a.cfg = cfg
		dir := filepath.FromSlash(cfg.includeDir())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		fragment := filepath.Join(dir, cfg.fragmentNames()["b"])
		if err := os.WriteFile(fragment, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		return a, fragment
	}
	kept := func(t *testing.T, fragment string) {
		t.Helper()
		// A failed read is empty, which fails the check too.
		if got, _ := os.ReadFile(fragment); string(got) != old {
			t.Errorf("the fragment changed on a failed apply:\n%s", got)
		}
		left, err := filepath.Glob(fragment + ".*")
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			t.Errorf("left behind: %v", left)
		}
	}
	t.Run("a key git won't write", func(t *testing.T) {
		a, fragment := setup(t)
		fakeTool(t, "git", `case " $* " in *" user.email "*) exit 1 ;; esac; exec '`+realGit+`' "$@"`)
		err := a.cmdAccountApply()
		if err == nil || !strings.Contains(err.Error(), "left as it was") {
			t.Fatalf("apply: %v", err)
		}
		if !strings.Contains(err.Error(), "\n  File: "+nativePath(fragment)) {
			t.Errorf("the fragment isn't on its own File line: %v", err)
		}
		kept(t, fragment)
	})
	t.Run("a stale lock beside it", func(t *testing.T) {
		a, fragment := setup(t)
		if err := os.WriteFile(fragment+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := a.cmdAccountApply(); err != nil {
			t.Fatalf("apply: %v", err)
		}
		// A failed read is empty, which fails the check too.
		if got, _ := os.ReadFile(fragment); !strings.Contains(string(got), "b@example.com") {
			t.Errorf("fragment:\n%s", got)
		}
	})
	t.Run("a folder that takes no new file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes anywhere")
		}
		a, fragment := setup(t)
		dir := filepath.Dir(fragment)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(dir, 0o700) }() // TempDir's cleanup needs it back
		err := a.cmdAccountApply()
		if err == nil || !strings.Contains(err.Error(), "Creating its replacement failed") {
			t.Fatalf("apply: %v", err)
		}
		kept(t, fragment)
	})
}

// A save renames a new file over the old one, and Windows refuses that while
// another program holds the old file. The Fix there named only the folder.
func TestReplaceFixNamesAHeldFileOnWindows(t *testing.T) { // [dfhmx]
	const permFix = "Make the folder it is in writable, then run this again."
	if got := replaceFix("linux", permFix); got != permFix {
		t.Errorf("linux: got %q, want %q", got, permFix)
	}
	if got := replaceFix("darwin", permFix); got != permFix {
		t.Errorf("darwin: got %q, want %q", got, permFix)
	}
	want := "Another program may have it open. Close that program, or make the folder it is in writable, then run this again."
	if got := replaceFix("windows", permFix); got != want {
		t.Errorf("windows: got %q, want %q", got, want)
	}
	err := writeRefusal("Couldn't save the accounts file.", replacingIt, &os.LinkError{Op: "rename", Old: "/h/c.shcl.1.tmp", New: "/h/c.shcl", Err: fs.ErrPermission},
		"Nothing was written.", replaceFix("windows", permFix), noteLines("File", "/h/c.shcl"))
	if !strings.Contains(err.Error(), "Fix:  Another program may have it open.") {
		t.Errorf("the held-file fix is missing:\n%s", err)
	}
}

// A rename's error names both paths, as the OS spells them, so the Why line
// repeated the File line and named the temp file as well.
func TestCauseTextDropsTheRenamePaths(t *testing.T) { // [dfhmy]
	err := &os.LinkError{Op: "rename", Old: `C:\A\c.shcl.1.tmp`, New: `C:\A/c.shcl`, Err: fs.ErrPermission}
	if got, want := causeText(err), strings.TrimSuffix(fs.ErrPermission.Error(), "."); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	wrapped := fmt.Errorf("saving: %w", err)
	if got := causeText(wrapped); strings.Contains(got, "c.shcl") {
		t.Errorf("wrapped: the path is still in %q", got)
	}
}

// A lock name past the filesystem's limit said to check permissions on the folder.
func TestLockKeepsTheReasonItFailed(t *testing.T) { // [ddf47]
	if isWindows() {
		t.Skip("needs a 255-byte name limit on one path part")
	}
	// 251 bytes is a name the folder takes, and its lock name at 256 is not.
	file := filepath.Join(t.TempDir(), strings.Repeat("z", 246)+".shcl")
	_, err := lockAccountsFile(file, 0)
	if err == nil {
		t.Fatal("lock: no refusal")
	}
	for _, want := range []string{"Lock: " + nativePath(file+".lock"), "Why:  Creating it failed with: file name too long.", "Kept: Nothing was written."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if strings.Contains(err.Error(), "writable") || strings.Contains(err.Error(), "ermission") {
		t.Errorf("refusal blames permissions:\n%s", err)
	}
}

// A plain file where the accounts file's folders go. The refusal named the folder
// and nothing else.
func TestAccountSetKeepsTheReasonItsFolderFailed(t *testing.T) { // [ddf48]
	a := createApp(t, newPrinter())
	blocker := filepath.Dir(filepath.Dir(defaultConfigFile()))
	if err := os.MkdirAll(filepath.Dir(blocker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.cfg.load(a.opt); err != nil {
		t.Fatalf("load: %v", err)
	}
	err := a.cmdAccountSet()
	if err == nil {
		t.Fatal("set: no refusal")
	}
	for _, want := range []string{"Couldn't create the folder the accounts file goes in.", "Why:  Creating it failed with: ", "Kept: Nothing was written."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
	if strings.Contains(err.Error(), "writable") {
		t.Errorf("refusal blames permissions:\n%s", err)
	}
	if !isWindows() && !strings.Contains(err.Error(), "File: "+nativePath(blocker)+"\n  Why:  Creating it failed with: not a directory.") {
		t.Errorf("refusal should name the file in the way and why:\n%s", err)
	}
}

// The flat file is read again to convert it, and a failure there dropped its reason.
func TestLoadForEditKeepsTheReasonTheReadFailed(t *testing.T) { // [ddf49]
	a := newApp(newPrinter())
	a.cfg.flat, a.cfg.file = true, t.TempDir()
	err := a.loadForEdit(&accountSetTarget{})
	if err == nil {
		t.Fatal("no refusal")
	}
	for _, want := range []string{"File: " + nativePath(a.cfg.file), "Why:  Reading it failed with: ", "Fix:  Run this again once it can be read."} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal is missing %q:\n%s", want, err)
		}
	}
}

// A relative path with no current folder to be relative to. It said only that it
// couldn't work the path out.
func TestAbsPathValueKeepsTheReasonTheFolderIsGone(t *testing.T) { // [ddf4a]
	if runtime.GOOS != "linux" {
		t.Skip("needs a current folder that can be removed out from under the run")
	}
	dir := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	_, err := absPathValue("tok.txt", "file")
	if err == nil || !strings.Contains(err.Error(), "since finding the current folder failed with: getwd: no such file or directory") {
		t.Errorf("err = %v, want the reason the current folder couldn't be found", err)
	}
}

// shWord reads s as one sh word: plain characters, '...' and backslash escapes.
// ok is false for anything a shell would split or expand.
func shWord(s string) (word string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return "", false
			}
			b.WriteString(s[i+1 : i+1+end])
			i += end + 1
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case strings.IndexByte(" \t\n;&|$`\"()<>*?[#~\\", c) >= 0:
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// A Fix command pastes as shown, whatever the path has in it. An apostrophe in one
// closed the quote early, or the command was left out. 2026110912215206.
func TestFixLiteralsPaste(t *testing.T) { // [df35x]
	// The loose token file's chmod line quotes through the same helper.
	for _, path := range []string{"/h/o'brien/tok", "''", "a'b'c"} {
		if got, ok := shWord(shellQuote(path)); !ok || got != path {
			t.Errorf("shellQuote(%q) reads back as %q", path, got)
		}
	}
	if isWindows() {
		t.Skip("the folders' names have a double quote and a backslash, which Windows can't hold, and the commands are for a POSIX shell")
	}
	base := t.TempDir()
	for _, name := range []string{"o'brien", "a b", "$HOME `x` \\y", "''", "it's \"q\""} {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "c.shcl")
		for cmd, lines := range map[string][]string{
			"chmod u+r": unreadableFix("linux", file, fs.ErrPermission),
			"chmod u+x": lookupFix("linux", file, fs.ErrPermission),
			"rm":        lockFixFor("linux", file+".lock", accountsLock.who),
		} {
			want := map[string]string{"chmod u+x": dir, "rm": file + ".lock"}[cmd]
			if want == "" {
				want = file
			}
			if len(lines) != 2 {
				t.Errorf("%s: no command for %q: %q", cmd, want, lines)
				continue
			}
			arg, found := strings.CutPrefix(lines[1], "  "+cmd+" ")
			if got, ok := shWord(arg); !found || !ok || got != want {
				t.Errorf("%s line %q reads as %q, want %q", cmd, lines[1], got, want)
			}
		}
	}
}

// gitsby reads the accounts file itself, so what apply's fragments set is a copy, stale
// after an account set. Only a key set some other way counts (2026112017135793).
func TestGitConfigOutsideFragments(t *testing.T) { // [dfjz0]
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := filepath.ToSlash(t.TempDir())
	fragments, repo, global := root+"/accounts", root+"/repo", root+"/.gitconfig"
	for _, dir := range []string{fragments, repo} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(fragments+"/github.com_old.gitconfig", "[gitsby]\n\tghAccount = fromfragment\n")
	write(root+"/hand.gitconfig", "[gitsby]\n\tghAccount = fromhand\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	if out, err := exec.Command("git", "init", "--quiet", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(repo)
	include := "[includeIf \"gitdir/i:" + repo + "/\"]\n\tpath = "
	for _, c := range []struct {
		what, global, local, scope, want string
		scopes                           []string
	}{
		{what: "only a fragment's", global: include + fragments + "/github.com_old.gitconfig\n"},
		{what: "a hand include, then a fragment", global: include + root + "/hand.gitconfig\n" + include + fragments + "/github.com_old.gitconfig\n", scope: "global", want: "fromhand"},
		{what: "a key set in the global file", global: "[gitsby]\n\tghAccount = plain\n" + include + fragments + "/github.com_old.gitconfig\n", scope: "global", want: "plain"},
		{what: "the repo's own, over the global", global: include + root + "/hand.gitconfig\n", local: "fromrepo", scope: "local", want: "fromrepo"},
		{what: "the repo's own, left out of your own scopes", global: include + root + "/hand.gitconfig\n", local: "fromrepo", scope: "global", want: "fromhand", scopes: []string{"global", "system"}},
	} {
		write(global, c.global)
		_ = exec.Command("git", "-C", repo, "config", "--local", "--unset-all", "gitsby.ghAccount").Run() // unset already is fine
		if c.local != "" {
			if out, err := exec.Command("git", "-C", repo, "config", "--local", "gitsby.ghAccount", c.local).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v %s", c.what, err, out)
			}
		}
		if scope, got := gitConfigOutsideFragments(fragments, "gitsby.ghAccount", c.scopes...); scope != c.scope || got != c.want {
			t.Errorf("%s: got %q from %q, want %q from %q", c.what, got, scope, c.want, c.scope)
		}
	}
	// With no fragment folder known, the fragment's key counts as any other.
	_ = exec.Command("git", "-C", repo, "config", "--local", "--unset-all", "gitsby.ghAccount").Run() // the last case set it
	write(global, include+fragments+"/github.com_old.gitconfig\n")
	if _, got := gitConfigOutsideFragments("", "gitsby.ghAccount"); got != "fromfragment" {
		t.Errorf("no fragment folder: got %q, want fromfragment", got)
	}
}

// The account read brings core.sshCommand with it, and the value has to be the one 'git config --get' gives, or the ssh -G read and the probes run another command than git does (2026120718074598).
func TestConfigEntriesGiveCoreSSHCommand(t *testing.T) { // [dgc0v]
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	global, repo := filepath.Join(root, ".gitconfig"), filepath.Join(root, "repo")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	if out, err := exec.Command("git", "init", "--quiet", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(repo)
	local := filepath.Join(repo, ".git", "config")
	base, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, global, local string }{
		{what: "neither"},
		{what: "only the global one", global: "[core]\n\tsshCommand = ssh -F /g/cfg\n"},
		{what: "the repo's over the global", global: "[core]\n\tsshCommand = ssh -F /g/cfg\n", local: "[core]\n\tsshCommand = \"ssh -i '/k y/key'\"\n"},
		{what: "the last of 2 in one file", global: "[core]\n\tsshCommand = ssh -1\n\tsshCommand = ssh -2\n"},
		{what: "a key with no value", local: "[core]\n\tsshCommand\n"},
		{what: "an account key beside it", global: "[gitsby]\n\tghAccount = bob\n[core]\n\tsshcommand = ssh -o User=x\n"},
		{what: "only an account key", local: "[gitsby]\n\tghAccount = bob\n"},
	} {
		if err := os.WriteFile(global, []byte(c.global), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(local, append(slices.Clip(base), c.local...), 0o600); err != nil {
			t.Fatal(err)
		}
		out, _ := exec.Command("git", "config", "--get", "core.sshCommand").Output()
		want := strings.TrimRight(string(out), "\n")
		entries := gitConfigEntries("gitsby.ghAccount", "core.sshCommand")
		if got := lastConfigValue(entries, "core.sshCommand"); got != want {
			t.Errorf("%s: got %q, want %q as git gives it", c.what, got, want)
		}
		_, wantWho := gitConfigOutsideFragments("", "gitsby.ghAccount")
		if _, got := entriesOutsideFragments(entries, "", "gitsby.ghAccount"); got != wantWho {
			t.Errorf("%s: account key %q, want %q", c.what, got, wantWho)
		}
	}
}

// Resolving the account in a repo leaves core.sshCommand read, so the ssh -G read after it asks git nothing more (2026120718074598).
func TestResolveAccountReadsCoreSSHCommand(t *testing.T) { // [dgc0w]
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GITSBY_ACCOUNT", "")
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "config", "core.sshCommand", "ssh -F /cfg/work")
	t.Chdir(clone)
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &bytes.Buffer{}
	a := newApp(p)
	loadConfigFile(t, a.cfg, &a.opt, "")
	a.opt.quiet = true
	if err := a.resolveAccount(a.contextDir(), ""); err != nil {
		t.Fatal(err)
	}
	if got := a.git.coreSSHCommand.get(func() string { t.Error("core.sshCommand was read again"); return "" }); got != "ssh -F /cfg/work" {
		t.Errorf("core.sshCommand = %q", got)
	}
}

// A name or email the repo sets for itself wins over the account's, a file .git/config includes and the worktree's own config counted. One from the global config doesn't, an includeIf for this folder there included.
func TestAccountKeepsTheReposIdentity(t *testing.T) { // [dh17h]
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ what, global, local, worktree, want string }{
		{what: "nothing set", want: "acct@x.test"},
		{what: "the repo's own", local: "[user]\n\temail = local@x.test\n", want: "local@x.test"},
		{what: "a file the repo's config includes", local: "[include]\n\tpath = ROOT/inc\n", want: "inc@x.test"},
		{what: "the worktree's own", local: "[extensions]\n\tworktreeConfig = true\n", worktree: "[user]\n\temail = tree@x.test\n", want: "tree@x.test"},
		{what: "a global one", global: "[user]\n\temail = global@x.test\n", want: "acct@x.test"},
		{what: "a global includeIf", global: "[includeIf \"gitdir/i:ROOT/repo/\"]\n\tpath = ROOT/inc\n", want: "acct@x.test"},
	} {
		for _, named := range []string{"", "work"} {
			t.Run(c.what+"/GITSBY_ACCOUNT="+named, func(t *testing.T) {
				root := filepath.ToSlash(t.TempDir())
				repo, global := root+"/repo", root+"/.gitconfig"
				t.Setenv("GIT_CONFIG_GLOBAL", global)
				t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
				t.Setenv("GIT_CONFIG_COUNT", "0")
				// selectAccount sets these for the process, so t.Setenv is here to put them back.
				for _, n := range []string{"0", "1"} {
					t.Setenv("GIT_CONFIG_KEY_"+n, "")
					t.Setenv("GIT_CONFIG_VALUE_"+n, "")
				}
				t.Setenv("GITSBY_ACCOUNT", named)
				if out, err := exec.Command("git", "init", "--quiet", repo).CombinedOutput(); err != nil {
					t.Fatalf("git init: %v %s", err, out)
				}
				base, err := os.ReadFile(repo + "/.git/config")
				if err != nil {
					t.Fatal(err)
				}
				for file, text := range map[string]string{root + "/inc": "[user]\n\temail = inc@x.test\n", global: c.global, repo + "/.git/config": string(base) + c.local, repo + "/.git/config.worktree": c.worktree} {
					if err := os.WriteFile(file, []byte(strings.ReplaceAll(text, "ROOT", root)), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(repo)
				a := newApp(newPrinter())
				loadConfigFile(t, a.cfg, &a.opt, "account: work\n\tpath: "+repo+"\n\tname: Acct Name\n\temail: acct@x.test\n")
				if err := a.resolveAccount(a.contextDir(), ""); err != nil {
					t.Fatal(err)
				}
				if err := a.selectAccount(true); err != nil {
					t.Fatal(err)
				}
				if got := runOut("git", "config", "user.email"); got != c.want {
					t.Errorf("user.email = %q, want %q", got, c.want)
				}
				if got := runOut("git", "config", "user.name"); got != "Acct Name" {
					t.Errorf("user.name = %q, want the account's, which nothing else sets", got)
				}
			})
		}
	}
}

// A link left after following every link is refused, by why: a rename over it replaces the link (2026120718074346).
func TestUnfollowedLink(t *testing.T) { // [dgazd]
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, filepath.Join(dir, "absent")} {
		if err := unfollowedLink(p, "Your global git config", "Kept."); err != nil {
			t.Errorf("%s: not a link, so nothing to refuse: %v", p, err)
		}
	}
	dangling, loop := filepath.Join(dir, "dangling"), filepath.Join(dir, "loop")
	if err := madeSymlink(filepath.Join(dir, "gone", "file"), dangling); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := madeSymlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, want string }{
		{dangling, "Your global git config is a link to something that isn't there."},
		{loop, "Couldn't follow the link that is your global git config."},
		{file + "link", "Couldn't follow the link that is your global git config."},
	} {
		if c.file == file+"link" {
			// Put right after lockBeside looked: still a link, so the rename would still replace it.
			if err := madeSymlink(file, c.file); err != nil {
				t.Fatal(err)
			}
		}
		err := unfollowedLink(c.file, "Your global git config", "Kept.")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.file, err, c.want)
		}
	}
}

// readingOf is what the load reads from body, by account and key, with each account's folder rules in the order declared.
func readingOf(t *testing.T, body string) (map[acctKey]string, *config) {
	t.Helper()
	cfg := writeConfig(t, body)
	out := map[acctKey]string{}
	for key, value := range cfg.values {
		k := acctKey{field: key}
		if rest, ok := strings.CutPrefix(key, "account."); ok {
			at := strings.LastIndexByte(rest, '.')
			k = acctKey{rest[:at], rest[at+1:]}
		}
		out[k] = value
	}
	for _, r := range cfg.paths {
		out[acctKey{r.acct, "path"}] += r.written + "\x00"
	}
	for _, r := range cfg.segments {
		out[acctKey{r.acct, "pathcontains"}] += r.written + "\x00"
	}
	return out, cfg
}

// editCase is one generated accounts file and one account set or unset on it: dotted lines and blocks of 2 accounts, keys given again with one of 2 values, and fenced names whose body sits at the key's indent.
func editCase(seed uint64) (body, acct, key, value string, unset bool) {
	r := rand.New(rand.NewPCG(seed, 0x6b657973))
	accts, keys := []string{"w", "v"}, []string{"name", "email", "user", "path"}
	vals := map[string][]string{"name": {"A", "B"}, "email": {"a@x", "b@x"}, "user": {"u1", "u2"}, "path": {"/srv/a", "/srv/b"}}
	var lines []string
	open := ""
	for range 2 + r.IntN(7) {
		a := accts[r.IntN(len(accts))]
		k := keys[r.IntN(len(keys))]
		v := vals[k][r.IntN(2)]
		if r.IntN(2) == 0 {
			lines, open = append(lines, "account."+a+"."+k+": "+v), ""
			continue
		}
		if open != a {
			lines, open = append(lines, "account: "+a), a
		}
		if r.IntN(5) == 0 {
			lines = append(lines, "\tname: ```", "\tname: "+v, "\t```")
			continue
		}
		lines = append(lines, "\t"+k+": "+v)
	}
	acct, key = []string{"w", "v", "x"}[r.IntN(3)], keys[r.IntN(len(keys))]
	return strings.Join(lines, "\n") + "\n", acct, key, vals[key][r.IntN(2)] + "z", r.IntN(3) == 0
}

// A save rewrote the file and changed what another key read, since the read takes a key's last line and the rewrite dropped a line the module had folded, or put dotted lines ahead of a block. Over generated files: every save keeps every other setting reading as it did, and the edited key reads what was set, or the save is refused before the plan, only where a key is given twice with 2 values.
func TestAccountEditKeepsTheReading(t *testing.T) { // [dgb01]
	refused, saved := 0, 0
	for seed := range uint64(400) {
		body, acct, key, value, unset := editCase(seed)
		was, cfg := readingOf(t, body)
		a, file := setApp(t, body, acct, key, value)
		a.out, _, _ = testPrinter()
		var plan accountSetTarget
		var err error
		if unset {
			a.cmd = command{name: "account-unset", arg: acct, arg2: key, mutating: true}
			var done bool
			if plan, done, err = a.accountUnsetPlan(); done {
				continue
			}
		} else {
			plan, err = a.accountSetPlan()
		}
		if err != nil {
			if !strings.Contains(err.Error(), "The save would change what") {
				continue
			}
			refused++
			if !slices.ContainsFunc(cfg.unknown, func(s string) bool { return strings.Contains(s, "gives it again") }) {
				t.Errorf("seed %d: refused with no key given twice with 2 values:\n%s\n%v", seed, body, err)
			}
			if got := readBack(t, file); got != body {
				t.Errorf("seed %d: the refusal wrote the file:\n%s", seed, got)
			}
			continue
		}
		a.set = &plan
		if err := a.cmdAccountSet(); err != nil {
			t.Errorf("seed %d: the save failed after its plan: %v", seed, err)
			continue
		}
		saved++
		now, _ := readingOf(t, readBack(t, file))
		edited := acctKey{acct, key}
		switch {
		case unset && now[edited] != "":
			t.Errorf("seed %d: unset %s %s left %q", seed, acct, key, now[edited])
		case !unset && key == "path" && !strings.Contains(now[edited], value+"\x00"):
			t.Errorf("seed %d: set %s path left %q", seed, acct, now[edited])
		case !unset && key != "path" && now[edited] != value:
			t.Errorf("seed %d: set %s %s %s reads %q", seed, acct, key, value, now[edited])
		}
		delete(was, edited)
		delete(now, edited)
		if !maps.Equal(was, now) {
			t.Errorf("seed %d: %s %s %s changed other settings:\n%s\nsaved:\n%s\nwas %q\nnow %q", seed, map[bool]string{true: "unset", false: "set"}[unset], acct, key, body, readBack(t, file), was, now)
		}
	}
	t.Logf("%d refused, %d saved", refused, saved)
	// The generator has to keep making both kinds of case, or the property checks nothing.
	if refused < 10 || saved < 100 {
		t.Errorf("only %d refused and %d saved of 400", refused, saved)
	}
}

// account set or unset rewrote a file with a key given on more than one line, and the rewrite read another of them: a dropped folded line, or dotted lines put ahead of a block. Refused before the plan, naming the key and the line read now, and the file kept. With no key given twice the same rewrite goes ahead.
func TestSaveRefusesToMoveAnotherKeysReading(t *testing.T) { // [dgb00]
	for _, c := range []struct {
		body, acct, key string
		unset           bool
		want            []string
	}{
		{"account.w.email: a@x\naccount.w.email: b@x\naccount.w.email: a@x\naccount.w.path: /srv/w\n", "w", "user", false,
			[]string{"The save would change what 'account.w.email' reads, from a@x to b@x.", "Line 3 is read now", "Leave it on one line"}},
		{"account.w.email: w@x\naccount: v\n\tuser: old\naccount.v.user: new\n", "x", "name", false,
			[]string{"The save would change what 'account.v.user' reads, from new to old.", "Line 4 is read now"}},
		{"account.v.email: a@x\naccount: w\n\tuser: u1\naccount.w.user: u2\n", "v", "email", true,
			[]string{"The save would change what 'account.w.user' reads, from u2 to u1.", "Line 4 is read now"}},
	} {
		a, file := setApp(t, c.body, c.acct, c.key, "zz")
		var err error
		if c.unset {
			a.cmd = command{name: "account-unset", arg: c.acct, arg2: c.key, mutating: true}
			_, _, err = a.accountUnsetPlan()
		} else {
			_, err = a.accountSetPlan()
		}
		if err == nil {
			t.Errorf("%q: not refused", c.body)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(strings.Join(strings.Fields(err.Error()), " "), w) {
				t.Errorf("%q: refusal has no %q:\n%v", c.body, w, err)
			}
		}
		if got := readBack(t, file); got != c.body {
			t.Errorf("%q: file changed:\n%s", c.body, got)
		}
	}
	a, file := setApp(t, "account.w.email: w@x\naccount: v\n\tuser: old\naccount.v.name: V\n", "x", "name", "N")
	a.out, _, _ = testPrinter()
	plan, err := a.accountSetPlan()
	if err != nil || !plan.reshapes {
		t.Fatalf("no key given twice: reshapes = %v, err = %v", plan.reshapes, err)
	}
	a.set = &plan
	if err := a.cmdAccountSet(); err != nil {
		t.Fatal(err)
	}
	if cfg := writeConfig(t, readBack(t, file)); cfg.value("v", "user") != "old" || cfg.value("v", "name") != "V" || cfg.value("w", "email") != "w@x" || cfg.value("x", "name") != "N" {
		t.Errorf("no key given twice: saved\n%s", readBack(t, file))
	}
}

// A save that rewrites the whole file is refused when the read dropped a line, before the plan, and ahead of the refusal for a moved setting. One that keeps the file's lines goes ahead.
func TestSaveRefusesToLoseALine(t *testing.T) { // [dh18k]
	const dropped = "odd:\n\t\tb: 1\n\tc: 2\n"
	for _, c := range []struct {
		body, key string
		unset     bool
		want      string // empty when the save goes ahead
	}{
		{"account.w.email: a@x\n" + dropped, "user", false, "1 line(s) of the accounts file couldn't be read"},
		{"account: w\n\t\temail: a@x\n\tname: Bob\n", "email", true, "1 line(s) of the accounts file couldn't be read"},
		{"account.w.email: a@x\naccount.w.email: b@x\naccount.w.email: a@x\n" + dropped, "user", false, "1 line(s) of the accounts file couldn't be read"},
		{"account.w.email: a@x\n" + dropped, "email", false, ""},
	} {
		a, file := setApp(t, c.body, "w", c.key, "zz")
		var err error
		if c.unset {
			a, file = unsetApp(t, c.body, "w", c.key)
			_, _, err = a.accountUnsetPlan()
		} else {
			_, err = a.accountSetPlan()
		}
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%q, %s: err = %v, want %q", c.body, c.key, err, c.want)
		}
		if got := readBack(t, file); got != c.body {
			t.Errorf("%q: file changed:\n%s", c.body, got)
		}
	}
}

// A fenced value whose body sits at its key's indent: with the key line swapped out, the body read as keys, so A, a fence holding 'name: B', A read B from inside the fence, and a plan named a fenced line as one the save drops. The body goes with its key line now.
func TestFenceBodyIsNotAKey(t *testing.T) { // [dgb02]
	cfg := writeConfig(t, "account: w\n\tname: A\n\tname: ```\n\tname: B\n\t```\n\tname: A\n")
	if want := []string{"account[w].name: name: B (line 3; line 6 gives it again, and that one is read)"}; cfg.value("w", "name") != "A" || !slices.Equal(cfg.unknown, want) {
		t.Errorf("name = %q, ignored = %q; want A and %q", cfg.value("w", "name"), cfg.unknown, want)
	}
	// Under a key line, its own fence indented under it, the body was already left alone.
	cfg = writeConfig(t, "account: w\n\tname: A\n\tname:\n\t\t```\n\t\tname: B\n\t\t```\n\tname: A\n")
	if cfg.value("w", "name") != "A" {
		t.Errorf("a fence indented under its key: name = %q, want A", cfg.value("w", "name"))
	}
	body := "account.w.name: ```\naccount.w.email: x@y\n```\naccount.w.host: h\n"
	for _, unset := range []bool{false, true} {
		a, file := setApp(t, body, "w", "user", "u")
		a.out, _, _ = testPrinter()
		var plan accountSetTarget
		var err error
		if unset {
			a.cmd = command{name: "account-unset", arg: "w", arg2: "host", mutating: true}
			plan, _, err = a.accountUnsetPlan()
		} else {
			plan, err = a.accountSetPlan()
		}
		if err != nil {
			t.Fatalf("unset = %v: %v", unset, err)
		}
		p, buf, _ := testPrinter()
		a.out, a.set = p, &plan
		a.preview("account-set")
		if len(plan.folded) > 0 || strings.Contains(buf.String(), "x@y") {
			t.Errorf("unset = %v: plan names a line inside the fence, folded = %v:\n%s", unset, plan.folded, buf.String())
		}
		if err := a.cmdAccountSet(); err != nil {
			t.Fatal(err)
		}
		saved := readBack(t, file)
		if cfg := writeConfig(t, saved); cfg.value("w", "name") != "account.w.email: x@y" || cfg.value("w", "email") != "" {
			t.Errorf("unset = %v: saved\n%s", unset, saved)
		}
	}
}

// The whole plan of a set and an unset, for each way the first line and the lines that go are worded.
func TestAccountPlanLines(t *testing.T) { // [dh1h5]
	const file = "/srv/config.shcl"
	set := accountSetTarget{file: file, disp: "account[w]", field: "email", value: "b@x"}
	one, two := []goneLine{{3, "email: a@x"}}, []goneLine{{3, "# mine"}, {4, "email: a@x"}}
	with := func(t accountSetTarget, change func(*accountSetTarget)) accountSetTarget {
		change(&t)
		return t
	}
	unset := with(set, func(s *accountSetTarget) { s.unset = true })
	path := nativePath(file)
	rewrite, also := "rewrite "+path+" in the current layout - it is in the old flat one", "  also:    the rest of the file comes out in the layout every save writes (tabs, lower-case keys)"
	for _, tc := range []struct {
		name string
		plan accountSetTarget
		want []string
	}{
		{"set, new file", with(set, func(s *accountSetTarget) { s.creates = true }), []string{"create " + path, "  add:     account[w].email: b@x"}},
		{"set, no line known", set, []string{"edit " + path, "  add:     account[w].email: b@x"}},
		{"set, over a line", with(set, func(s *accountSetTarget) {
			s.exists, s.lineNum, s.old, s.folded, s.reshapes = true, 2, "a@x", two, true
		}), []string{"edit " + path + ", line 2", "  was:     email: a@x", "  becomes: email: b@x", "  remove:  line 3, # mine", "  remove:  line 4, email: a@x", also}},
		{"set, flat file", with(set, func(s *accountSetTarget) {
			s.exists, s.converts, s.lineNum, s.oldLine, s.newLine, s.folded = true, true, 2, "Email: a@x", "email: b@x", one
		}), []string{rewrite, "  was:     Email: a@x", "  becomes: email: b@x", "  remove:  email: a@x"}},
		{"unset, one line", with(unset, func(s *accountSetTarget) { s.gone = one }), []string{"edit " + path + ", line 3", "  remove:  email: a@x"}},
		{"unset, one line and one put in", with(unset, func(s *accountSetTarget) { s.gone, s.added = one, []goneLine{{1, "account:"}} }), []string{"edit " + path, "  remove:  line 3, email: a@x", "  add:     account:"}},
		{"unset, two lines", with(unset, func(s *accountSetTarget) { s.gone, s.unlisted, s.reshapes = two, true, true }), []string{"edit " + path, "  remove:  line 3, # mine", "  remove:  line 4, email: a@x", "  also:    the save may change other lines too; too much differs to list them", also}},
		{"unset, no number", with(unset, func(s *accountSetTarget) { s.gone = []goneLine{{0, "email: a@x"}} }), []string{"edit " + path, "  remove:  email: a@x"}},
		{"unset, flat file", with(unset, func(s *accountSetTarget) { s.converts, s.gone = true, two }), []string{rewrite, "  remove:  # mine", "  remove:  email: a@x"}},
	} {
		p, out, _ := testPrinter()
		a := newApp(p)
		a.set = &tc.plan
		a.preview("account-set")
		if want := planPad + strings.Join(tc.want, "\n"+planPad) + "\n"; out.String() != want {
			t.Errorf("%s:\n%swant:\n%s", tc.name, out, want)
		}
	}
}
