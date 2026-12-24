// The blank-line rhythm and the framing each ending prints. Both are contracts:
// the suite compares whole transcripts, so a blank that collapses where it used
// to print is a visible change.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

func testPrinter() (*printer, *strings.Builder, *strings.Builder) {
	var out, err strings.Builder
	return &printer{out: &out, err: &err}, &out, &err
}

func TestPrinterCollapsesRepeatedBlanks(t *testing.T) { // [dbfr8]
	p, out, _ := testPrinter()
	p.clean("")
	p.clean("")
	p.clean("one")
	p.clean("")
	p.clean("")
	p.clean("two")
	if got, want := out.String(), "\none\n\ntwo\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// forceClean is for the framing that has to be a fixed number of lines rather
// than a rhythm.
func TestPrinterForceClean(t *testing.T) { // [dbfr9]
	p, out, _ := testPrinter()
	p.clean("")
	p.forceClean("")
	p.forceClean("")
	if got, want := out.String(), "\n\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPrinterStatus(t *testing.T) { // [dbfra]
	p, out, _ := testPrinter()
	p.status("Done.")
	p.status("")
	if got, want := out.String(), "[ Done. ]\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Only 'y' or 'yes' is yes: a typo, a stray newline, or an EOF is a no, because
// the fallback has to be the harmless answer.
func TestPrinterConfirm(t *testing.T) { // [dbfrb]
	for _, tc := range []struct {
		answer string
		want   bool
	}{
		{"y\n", true}, {"Y\n", true}, {"yes\n", true}, {" YES \n", true},
		{"n\n", false}, {"\n", false}, {"", false}, {"yep\n", false}, {"ya\n", false},
	} {
		p, _, _ := testPrinter()
		p.in = strings.NewReader(tc.answer)
		if got := p.confirm("Continue? (y|n): "); got != tc.want {
			t.Errorf("confirm(%q) = %v, want %v", tc.answer, got, tc.want)
		}
	}
}

// An error ends with two blanks where success ends with one; the message itself
// goes to stderr.
func TestUsageErrorFraming(t *testing.T) { // [dbfrc]
	p, out, errOut := testPrinter()
	code := reportExit(p, usagef("no such thing: '%s'.", "x"))
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if got, want := out.String(), "\n\n\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := errOut.String(), "gitsby: no such thing: 'x'.\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

// The errors the scripts raise inside a command substitution print with one
// trailing blank, because the subshell swallowed the wrapping ones.
func TestUsageSubErrorFraming(t *testing.T) { // [dbfrd]
	p, out, errOut := testPrinter()
	if code := reportExit(p, usageSubf("bad config.")); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if got, want := out.String(), "\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := errOut.String(), "gitsby: bad config.\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

// Nothing to do is a success everywhere here; a nonzero exit would tell a calling
// script the opposite.
func TestErrDoneExitsZeroAndSilently(t *testing.T) { // [dbfre]
	p, out, errOut := testPrinter()
	if code := reportExit(p, errDone); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if out.String() != "" || errOut.String() != "" {
		t.Errorf("errDone printed something: %q / %q", out.String(), errOut.String())
	}
}

func TestStepErrorFraming(t *testing.T) { // [dbfrf]
	p, out, errOut := testPrinter()
	if code := reportExit(p, &stepError{disp: "git push", code: 128}); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if got, want := out.String(), "\n\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := errOut.String(), "gitsby: 'git push' failed (exit 128).\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestSilentExitSaysNothing(t *testing.T) { // [dbfrg]
	p, out, errOut := testPrinter()
	if code := reportExit(p, silentExit(3)); code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	if out.String() != "" || errOut.String() != "" {
		t.Errorf("silentExit printed something: %q / %q", out.String(), errOut.String())
	}
}

// A wrapped error still has to be recognized as the ending it is.
func TestWrappedErrorsKeepTheirFraming(t *testing.T) { // [dbfrh]
	p, _, _ := testPrinter()
	if code := reportExit(p, errors.Join(errDone)); code != 0 {
		t.Errorf("wrapped errDone gave %d, want 0", code)
	}
}

// A usage error built around a cause still answers errors.Is and errors.As for it,
// and is still a usage error to anything asking.
func TestUsageWrapfKeepsTheCause(t *testing.T) { // [dd5gc]
	err := usageWrapf(fs.ErrPermission, "Couldn't run '%s'", "git")
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v lost its cause", err)
	}
	var ue *usageError
	if !errors.As(err, &ue) {
		t.Errorf("%v is not a usage error", err)
	}
	if got, want := err.Error(), "Couldn't run 'git': "+fs.ErrPermission.Error(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// cached is what keeps "not asked yet" apart from "asked, and the answer is
// nothing" - the difference between one lookup and the same five over and over.
func TestCachedRemembersAnEmptyAnswer(t *testing.T) { // [dbfrj]
	var c cached[string]
	asked := 0
	ask := func() string { asked++; return "" }
	for range 3 {
		if got := c.get(ask); got != "" {
			t.Fatalf("get = %q", got)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times, want 1", asked)
	}
	c.forget()
	c.get(ask)
	if asked != 2 {
		t.Errorf("forget did not take: asked %d times", asked)
	}
}

// A step forgets what it could have moved, and keeps the 3 answers no step changes.
func TestForgetKeepsWhatNoStepChanges(t *testing.T) { // [dh1hv]
	var r repoState
	for _, c := range []*cached[string]{&r.originURL, &r.coreSSHCommand, &r.currentBranch, &r.originHead, &r.ownTokenFile, &r.contextDir, &r.defaultBranch, &r.mergeTarget} {
		c.set("x")
	}
	r.originRef.set(remoteRef{})
	r.upstream.set(upstreamRef{})
	r.branches.set(branchRefs{})
	r.ownIdentity.set(map[string]bool{})
	r.aheadBehind.set([2]int{1, 2})
	r.originFetch.set(nil)
	r.pushConfig.set(nil)
	r.submoduleRecurse.set(true)
	r.forget()
	if r.originURL.known || r.originRef.known || r.coreSSHCommand.known || r.currentBranch.known || r.upstream.known || r.branches.known || r.originHead.known ||
		r.ownTokenFile.known || r.ownIdentity.known || r.aheadBehind.known || r.contextDir.known || r.originFetch.known || r.pushConfig.known {
		t.Errorf("a step's answer outlived it: %+v", r)
	}
	if !r.defaultBranch.known || !r.mergeTarget.known || !r.submoduleRecurse.known {
		t.Errorf("an answer no step changes was dropped: %+v", r)
	}
}

// A capture read as a whole and then split kept the interior carriage returns:
// only the very end of the string had been trimmed. 'pr ok' read the PR's head
// branch out of a two-line answer that way, so on a host that writes CRLF the
// branch name had one and matched no ref anywhere.
func TestSplitLines(t *testing.T) { // [dbfx4]
	tests := []struct {
		in   string
		want []string
	}{
		{"one\r\ntwo", []string{"one", "two"}},
		{"one\ntwo", []string{"one", "two"}},
		{"", []string{""}},
		{"only\r", []string{"only"}},
	}
	for _, tc := range tests {
		got := splitLines(tc.in)
		if !slices.Equal(got, tc.want) {
			t.Errorf("splitLines(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// A path in a note is printed on one line, space and all, however long it is.
func TestNoteKeepsAPathWhole(t *testing.T) { // [ddc2v]
	path := "/Users/someone/Library/Application Support/gitsby/" + strings.Repeat("x", 40) + "/config.shcl"
	got := noteLines("File", path)
	if want := []string{"File: " + path}; !slices.Equal(got, want) {
		t.Errorf("noteLines = %q, want %q", got, want)
	}
}

// A refusal quotes back what was typed, and a URL typed with a token in it
// printed the token. Each writer that takes Sprintf args goes through escArgs.
func TestTypedURLsAreMasked(t *testing.T) { // [dfg4x]
	typed := "https://user:SECRET@example.com/o/n.git\nx"
	p, _, errOut := testPrinter()
	p.errorf("'%s'", typed)
	for name, got := range map[string]string{
		"usagef":     usagef("'%s'", typed).Error(),
		"usageSubf":  usageSubf("'%s'", typed).Error(),
		"usageWrapf": usageWrapf(errors.New("cause"), "'%s'", typed).Error(),
		"errorf":     errOut.String(),
	} {
		if strings.Contains(got, "SECRET") || !strings.Contains(got, "'https://***@example.com/o/n.git◉NEWLINE◉x'") {
			t.Errorf("%s printed %q", name, got)
		}
	}
}

// A value prints on one line, with nothing in it that drives the terminal, and a
// printable character comes out as written - a path is never re-spelled.
func TestPrintableEscapesControlsOnly(t *testing.T) { // [ddjz7]
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{`C:\Users\pat\dev`, `C:\Users\pat\dev`},
		{`a\nb`, `a\nb`},
		{"/srv/caf\u00e9 \u2028x/\u00a0", "/srv/caf\u00e9 \u2028x/\u00a0"},
		{"n\nemail ..: evil@x", "n◉NEWLINE◉email ..: evil@x"},
		{"a\tb\rc\x1b[31md\x7fe\x00f\u0085g", "a◉TAB◉b◉CR◉c◉ESC◉[31md◉DEL◉e◉NUL◉f◉U+0085◉g"},
		{"a\r\nb\x01", "a◉CRLF◉b◉U+0001◉"},
		{"\xff\n", "\xff◉NEWLINE◉"},
	}
	for _, c := range cases {
		if got := printable(c.in); got != c.want {
			t.Errorf("printable(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// The same spelling the accounts file gives each one, so the listing and the
	// file read alike.
	for _, v := range []string{"a\nb", "a\tb", "a\rb", "a\r\nb", "a\x1bb", "a\x7fb", "a\x01b", "a\u0085b", "a\x00b", "a\x07b", "a\x08b", "a\x0bb", "a\x0cb"} {
		if got, file := printable(v), shclValue(v); `"`+got+`"` != file {
			t.Errorf("printable(%q) = %q, the file writes %s", v, got, file)
		}
	}
}

func mustUsage(t *testing.T, err error) *usageError {
	t.Helper()
	var ue *usageError
	if !errors.As(err, &ue) {
		t.Fatalf("%v is not a usage error", err)
	}
	return ue
}

// Every line out is escaped, wherever the value came from, while a usage error
// built from lines keeps them.
func TestEveryLineOutIsEscaped(t *testing.T) { // [ddk41]
	p, out, errOut := testPrinter()
	evil := "x\nRemote .......: y\x1b[2J"
	p.clean("Git host .....: " + evil)
	p.status("Wrote " + evil)
	p.warn("WARNING: " + evil)
	p.errorf("acting as %s", evil)
	mustUsage(t, usagef("'%s' isn't a usable account name", evil)).report(p)
	mustUsage(t, usageWrapf(errors.New(evil), "Couldn't run '%s'", "gh")).report(p)
	for _, s := range []string{out.String(), errOut.String()} {
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(line, "Remote") || strings.ContainsRune(line, '\x1b') {
				t.Errorf("a value broke out of its line: %q", s)
			}
		}
	}
	p, _, errOut = testPrinter()
	mustUsage(t, accountUnsetUsage()).report(p)
	if n := strings.Count(errOut.String(), "\n"); n < 5 || strings.Contains(errOut.String(), `\n`) {
		t.Errorf("the syntax help lost its lines: %q", errOut.String())
	}
}

// The first line of a syntax error or a refusal often quotes what was typed, and
// those leads were built outside the escaping constructors. 2026110912215205.
func TestLeadsAreEscaped(t *testing.T) { // [df35w]
	evil := "1.0\x1b[31mX\nSyntax: y"
	opt := defaultOptions()
	_, _, rawErr := scanPassthrough([]string{"raw", "--bogus" + evil}, &opt)
	errs := []error{
		(&app{cmd: command{arg: evil}}).resolveRelease(),
		rawErr,
		syntaxUsage("'"+evil+"' is not a version.", "release [version]"),
		refusalBlock("'"+evil+"' would not merge cleanly.", [][]string{noteLines("Why", evil), {"Fix:  " + evil}}, nil),
		configFileRefusal("'"+evil+"' can't be used.", "/h/c.shcl"),
	}
	for i, err := range errs {
		p, _, errOut := testPrinter()
		mustUsage(t, err).report(p)
		got := errOut.String()
		if strings.ContainsRune(got, '\x1b') || strings.Contains(got, "\nSyntax: y") || !strings.Contains(got, "◉ESC◉") {
			t.Errorf("error %d let a control character through:\n%q", i, got)
		}
	}
}

// widthOn is the width a run finds with f as its stdout.
func widthOn(f *os.File) int {
	stdout := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = stdout }()
	return newApp(newPrinter()).terminalWidth()
}
