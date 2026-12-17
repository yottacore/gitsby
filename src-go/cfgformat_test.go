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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	shcl2 "github.com/jim-collier/shcl/source/go/v2"
	shcl "github.com/yottacore/shcl/source/go/v3"
)

// The footer shcl 2.x wrote, as it sits in files gitsby made before 3.0.
const shcl2Footer = "#\n" +
	"# This config file format is SHCL.\n" +
	"# \"Simple Hierarchical Config Language\"\n" +
	"#    Home     https://github.com/jim-collier/shcl\n" +
	"#    Syntax   https://github.com/jim-collier/shcl/blob/main/project/spec.md\n" +
	"#    Legal    SHCL is Copyright © 2026 Jim Collier. License: MIT. No warranty.\n" +
	"#\n"

// A bare '\\' was one backslash under 2.x and is two now.
const shcl2Body = "# mine\naccount: w\n\tname: Ada\n\temail: C:\\\\new\n\n" + shcl2Footer

func TestOldFormat(t *testing.T) { // [ddezz]
	cases := map[string]int{
		shcl2Body:                           2,
		"account: w\n\tname: Ada\n":         0,
		"account: w\n" + shcl.GenBanner:     0,
		"account: w\n" + shcl.FormatLine:    0,
		"account: w\n##    Format   2\n":    2,
		"account: w\n## " + shcl2Banner[2:]: 0,
		shcl2Body + shcl.FormatLine + "\n":  0,
	}
	for text, want := range cases {
		if got := oldFormat(text); got != want {
			t.Errorf("oldFormat(%q) = %d, want %d", text, got, want)
		}
	}
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

// backupIn is the one backup beside config.shcl in dir, named for the format
// given and for a time this test ran.
func backupIn(t *testing.T, dir, format string) string {
	t.Helper()
	names := dirEntries(t, dir)
	if len(names) != 2 {
		t.Fatalf("want the file and one backup, got %v", names)
	}
	name := names[0]
	if name == "config.shcl" {
		name = names[1]
	}
	stamp, ok := strings.CutPrefix(name, "config_backup_")
	stamp, ok2 := strings.CutSuffix(stamp, "_format-"+format+".shcl")
	when, err := time.ParseInLocation("20060102-150405", stamp, time.Local)
	if !ok || !ok2 || err != nil || time.Since(when) > 2*time.Hour || time.Until(when) > time.Second {
		t.Errorf("backup name %q", name)
	}
	return filepath.Join(dir, name)
}

// A 2.x file is kept under a dated name and replaced by one the module converted,
// with the current banner. The values are the ones 2.x read, and the next run
// leaves it alone.
func TestOldFormatFileIsConverted(t *testing.T) { // [ddf00]
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(shcl2Body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "w", "email", `C:\new`)
	wantValue(t, a.cfg, "w", "name", "Ada")
	backup := backupIn(t, dir, "v2")
	if got := readBack(t, backup); got != shcl2Body {
		t.Errorf("backup holds %q", got)
	}
	if fi, err := os.Stat(backup); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("backup mode: %v %v", fi.Mode(), err)
	}
	got := readBack(t, file)
	if v, ok := shcl.FormatVersion(got); !ok || v != shcl.FormatMajor {
		t.Errorf("converted file names format %d %v:\n%s", v, ok, got)
	}
	if strings.Contains(got, "\n"+shcl2Banner+"\n") || !strings.Contains(got, shcl.GenBanner) || !strings.HasPrefix(got, "# mine\n") {
		t.Errorf("converted file:\n%s", got)
	}
	msg := stderr.String()
	if !strings.Contains(msg, "SHCL 2.x") || !strings.Contains(msg, nativePath(backup)) || !strings.Contains(msg, "1 line(s) were re-spelled") {
		t.Errorf("notice: %q", msg)
	}
	// What a 3.0 reader makes of the new file is what 2.x made of the old one.
	again := writeConfig(t, got)
	wantValue(t, again, "w", "email", `C:\new`)
	if again.migration != nil {
		t.Errorf("a converted file was converted again: %+v", again.migration)
	}
	second := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := second.load(opt); err != nil {
		t.Fatal(err)
	}
	if second.migration != nil || len(dirEntries(t, dir)) != 2 {
		t.Errorf("second run: %+v, %v", second.migration, dirEntries(t, dir))
	}
}

// A file typed by hand names no format and is read as the current one, untouched.
func TestUnmarkedFileIsLeftAlone(t *testing.T) { // [ddf01]
	body := "account: w\n\temail: C:\\\\new\n"
	cfg := writeConfig(t, body)
	wantValue(t, cfg, "w", "email", `C:\\new`)
	if cfg.migration != nil {
		t.Errorf("migration: %+v", cfg.migration)
	}
	if names := dirEntries(t, filepath.Dir(cfg.file)); len(names) != 1 || readBack(t, cfg.file) != body {
		t.Errorf("file touched: %v", names)
	}
}

// Where the new file can't be written, nothing is: no backup, the file as it was,
// the values still read the 2.x way, and an edit refuses rather than mixing the
// two formats in one file.
func TestOldFormatUnwritable(t *testing.T) { // [ddf02]
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(shcl2Body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	// TempDir's cleanup needs it back, and says so if this fails.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "w", "email", `C:\new`)
	if names := dirEntries(t, dir); len(names) != 1 || readBack(t, file) != shcl2Body {
		t.Errorf("left behind: %v", names)
	}
	if !strings.Contains(stderr.String(), "couldn't be converted") {
		t.Errorf("notice: %q", stderr.String())
	}
	a.cmd = command{name: "account-set", arg: "w", arg2: "name", arg3: "Bob", mutating: true}
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "still in the SHCL 2.x format") {
		t.Errorf("set: %v", err)
	}
	if readBack(t, file) != shcl2Body {
		t.Error("set wrote the file")
	}
}

// A linked config is converted where it lives, and the link stays a link.
func TestOldFormatThroughALink(t *testing.T) { // [ddf03]
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges there")
	}
	targetDir, linkDir := t.TempDir(), t.TempDir()
	target := filepath.Join(targetDir, "accounts.shcl")
	if err := os.WriteFile(target, []byte(shcl2Body), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(linkDir, "config.shcl")
	if err := madeSymlink(target, link); err != nil {
		t.Fatal(err)
	}
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = link, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link replaced: %v", err)
	}
	if names := dirEntries(t, linkDir); len(names) != 1 {
		t.Errorf("backup beside the link: %v", names)
	}
	names := dirEntries(t, targetDir)
	if len(names) != 2 || !strings.HasPrefix(names[1], "accounts_backup_") {
		t.Errorf("want accounts_backup_* beside the target: %v", names)
	}
	if v, ok := shcl.FormatVersion(readBack(t, target)); !ok || v != shcl.FormatMajor {
		t.Errorf("target not converted")
	}
}

// A config folder reached through a link is named the way it was given, on the
// File and From lines alike. macOS keeps t.TempDir() under /var, a link to /private/var.
func TestOldFormatThroughAFolderLink(t *testing.T) { // [df0ex]
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges there")
	}
	realDir, linkParent := t.TempDir(), t.TempDir()
	linkDir := filepath.Join(linkParent, "cfg")
	if err := madeSymlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(linkDir, "config.shcl")
	if err := os.WriteFile(file, []byte(shcl2Body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven = file, true
	if err := a.resolveAccount(t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	a.reportMigration()
	if a.cfg.migration == nil || a.cfg.migration.backup == "" {
		t.Fatalf("not converted: %+v", a.cfg.migration)
	}
	if got := filepath.Dir(a.cfg.migration.backup); got != linkDir {
		t.Errorf("backup in %q, want the folder as given, %q", got, linkDir)
	}
	if want := "From: " + nativePath(a.cfg.migration.backup); !strings.Contains(stderr.String(), want) || strings.Contains(stderr.String(), realDir) {
		t.Errorf("notice %q", stderr.String())
	}
}

// Another run converted the file between this one's read and its lock. It keeps
// what that run wrote, makes no second backup, and says nothing more.
func TestOldFormatConvertedByAnotherRun(t *testing.T) { // [ddf04]
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	converted, _ := migrateText(shcl2Body)
	if err := os.WriteFile(file, []byte(converted), 0o600); err != nil {
		t.Fatal(err)
	}
	mig := &formatMigration{from: 2}
	replaceOldFormat(file, shcl2Body, converted, mig)
	if !mig.done || !mig.reported || mig.backup != "" {
		t.Errorf("%+v", mig)
	}
	if names := dirEntries(t, dir); len(names) != 1 {
		t.Errorf("left behind: %v", names)
	}
	// Changed to something else: left as it is, and an edit will refuse.
	if err := os.WriteFile(file, []byte("account: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mig = &formatMigration{from: 2}
	replaceOldFormat(file, shcl2Body, converted, mig)
	if mig.done || readBack(t, file) != "account: x\n" {
		t.Errorf("%+v", mig)
	}
}

// What v2.1.0 read: flat lines, a comment, quotes and a trailing comment.
const flatBody = "# mine\r\naccount.w.name = \"O'Brien # x\"\r\naccount.w.email = 'C:\\new'  # work\r\nprotocol = ssh\r\n"

// A whole v2.1.0 file is kept under a dated name and replaced by the same values
// in SHCL, with a notice naming both files. The next run leaves it alone.
func TestFlatFileIsConverted(t *testing.T) { // [df065]
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(utf8BOM+flatBody), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "w", "name", "O'Brien # x")
	wantValue(t, a.cfg, "w", "email", `C:\new`)
	if a.cfg.values["protocol"] != "ssh" || a.cfg.flat {
		t.Errorf("protocol %q, flat %v", a.cfg.values["protocol"], a.cfg.flat)
	}
	backup := backupIn(t, dir, "flat")
	if got := readBack(t, backup); got != utf8BOM+flatBody {
		t.Errorf("backup holds %q", got)
	}
	got := readBack(t, file)
	if v, ok := shcl.FormatVersion(got); !ok || v != shcl.FormatMajor || !strings.HasPrefix(got, "# mine\n") {
		t.Errorf("converted file:\n%s", got)
	}
	msg := stderr.String()
	for _, want := range []string{"flat 'key = value' layout of v2.1.0", "File: " + nativePath(file), "From: " + nativePath(backup)} {
		if !strings.Contains(msg, want) {
			t.Errorf("notice is missing %q: %q", want, msg)
		}
	}
	again := writeConfig(t, got)
	wantValue(t, again, "w", "name", "O'Brien # x")
	wantValue(t, again, "w", "email", `C:\new`)
	if again.migration != nil || again.flat {
		t.Errorf("a converted file was converted again: %+v", again.migration)
	}
}

// A line v2.1.0 couldn't read, or a key it refused, keeps the file as it is. The
// flat reader lists that line, as it always has.
func TestPartlyFlatFileIsLeftAlone(t *testing.T) { // [df066]
	for _, body := range []string{
		"account.w.email = a@x\nnot a setting\n",
		"account.w.email = a@x\naccount.../x.path = /srv\n",
		"account.w.email = a@x\n= x\n",
	} {
		cfg := writeConfig(t, body)
		wantValue(t, cfg, "w", "email", "a@x")
		if !cfg.flat || cfg.migration != nil {
			t.Errorf("%q: flat %v, migration %+v", body, cfg.flat, cfg.migration)
		}
		if names := dirEntries(t, filepath.Dir(cfg.file)); len(names) != 1 || readBack(t, cfg.file) != body {
			t.Errorf("%q: file touched: %v", body, names)
		}
	}
}

// Where the new file can't be written, the flat file is read as v2.1.0 read it,
// and an edit refuses rather than writing past the conversion.
func TestFlatFileUnwritable(t *testing.T) { // [df067]
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(flatBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	// TempDir's cleanup needs it back, and says so if this fails.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "w", "email", `C:\new`)
	if names := dirEntries(t, dir); len(names) != 1 || readBack(t, file) != flatBody {
		t.Errorf("left behind: %v", names)
	}
	if !strings.Contains(stderr.String(), "flat 'key = value' layout of v2.1.0 and couldn't be converted") {
		t.Errorf("notice: %q", stderr.String())
	}
	a.cmd = command{name: "account-set", arg: "w", arg2: "name", arg3: "Bob", mutating: true}
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "still in the flat 'key = value' layout") {
		t.Errorf("set: %v", err)
	}
	if readBack(t, file) != flatBody {
		t.Error("set wrote the file")
	}
}

// What the earlier Format 3 module wrote for O'Brien \ x, a tab, and a file name
// with no escape in it. Same text whichever module reads it.
const oldPinBody = "account: work\n\tname: \"O'Brien \\\\ x\"  # me\n\tghaccount: \"a\\tb'c\"\n\temail: 'C:\\new'\n" + shcl.GenBanner

func writeOldPin(t *testing.T, body string, old bool) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if old {
		was := oldPinCutover.Add(-time.Hour)
		if err := os.Chtimes(file, was, was); err != nil {
			t.Fatal(err)
		}
	}
	return dir, file
}

// A Format 3 file last written before the move to v3.0.0-beta1 came from the
// earlier module, so its double-quoted escapes are re-spelled, the file as it was
// is kept beside it, and the run says so. The next run leaves it alone.
func TestOldPinFileIsConverted(t *testing.T) { // [df08m]
	dir, file := writeOldPin(t, oldPinBody, true)
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "work", "name", `O'Brien \ x`)
	wantValue(t, a.cfg, "work", "ghaccount", "a\tb'c")
	wantValue(t, a.cfg, "work", "email", `C:\new`)
	backup := backupIn(t, dir, "v3old")
	if got := readBack(t, backup); got != oldPinBody {
		t.Errorf("backup holds %q", got)
	}
	got := readBack(t, file)
	if !strings.Contains(got, "\tname: \"O'Brien \\ x\"  # me\n") || !strings.Contains(got, "\tghaccount: \"a◉TAB◉b'c\"\n") || !strings.Contains(got, "\temail: 'C:\\new'\n") {
		t.Errorf("converted file:\n%s", got)
	}
	msg := stderr.String()
	for _, want := range []string{"from the earlier SHCL 3 spelling, which read a backslash in double quotes as an escape.", "2 line(s) were re-spelled", "File: " + nativePath(file), "From: " + nativePath(backup)} {
		if !strings.Contains(msg, want) {
			t.Errorf("notice is missing %q: %q", want, msg)
		}
	}
	again := writeConfig(t, got)
	wantValue(t, again, "work", "name", `O'Brien \ x`)
	if again.migration != nil {
		t.Errorf("a converted file was converted again: %+v", again.migration)
	}
}

// The same text written since the move was written by v3, where a backslash is
// text, so it is read as it is. The file's time is the only way to tell the two
// apart: both stamp Format 3.
func TestNewFileEscapesAreText(t *testing.T) { // [df08n]
	dir, file := writeOldPin(t, oldPinBody, false)
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	wantValue(t, cfg, "work", "name", `O'Brien \\ x`)
	if cfg.migration != nil || len(dirEntries(t, dir)) != 1 || readBack(t, file) != oldPinBody {
		t.Errorf("a v3 file was converted: %+v", cfg.migration)
	}
}

// An old file with nothing to re-spell is left as it is, time and all, with no
// backup and no notice.
func TestOldPinFileWithoutEscapesIsLeftAlone(t *testing.T) { // [df08p]
	body := "account: work\n\tname: \"O'Brien x\"\n\temail: 'C:\\new'\n" + shcl.GenBanner
	dir, file := writeOldPin(t, body, true)
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	wantValue(t, cfg, "work", "email", `C:\new`)
	after, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.migration != nil || len(dirEntries(t, dir)) != 1 || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("an old file with no escapes was touched: %+v, %v", cfg.migration, dirEntries(t, dir))
	}
}

// The earlier module's escapes, and the lines it couldn't have read, which stay.
func TestOldPinRespelling(t *testing.T) { // [df08q]
	for _, tc := range []struct {
		line, want string
		changed    int
	}{
		{`k: "a\\b"`, `k: a\b`, 1}, // bare where nothing needs a quote
		{`k: "a\"b"`, `k: 'a"b'`, 1},
		{`k: "a\'b"`, `k: "a'b"`, 1},
		{`k: "a\nb" # c`, `k: "a◉NEWLINE◉b" # c`, 1},
		{`k: "\u00e9\U0001F600"`, `k: é😀`, 1},
		{"\tk:\t\"a\\tb\"", "\tk:\t\"a◉TAB◉b\"", 1},
		{`k: "a\qb"`, `k: "a\qb"`, 0},                 // not an escape that module read
		{`k: "a\U00110000b"`, `k: "a\U00110000b"`, 0}, // past the last rune
		{`k: "a\UFFFFFFFFb"`, `k: "a\UFFFFFFFFb"`, 0}, // too big for a rune
		{`k: "a\uD800b"`, `k: "a\uD800b"`, 0},         // a surrogate
		{`k: "a\\b`, `k: "a\\b`, 0},                   // never closed
		{`k: 'a\\b'`, `k: 'a\\b'`, 0},                 // single quotes read a backslash as text there too
		{`k: a\\b`, `k: a\\b`, 0},                     // and so did a bare value
		{`k: "ab"`, `k: "ab"`, 0},                     // nothing to re-spell
		{`# "a\\b"`, `# "a\\b"`, 0},                   // a comment
		{`"a\\b": x`, `"a\\b": x`, 0},                 // a key
		{`k: "a\\b", "c\\d"`, `k: a\b, "c\\d"`, 1},    // only the first piece, since that build wrote one
	} {
		got, n := oldPinRespelled(tc.line + "\n")
		if got != tc.want+"\n" || n != tc.changed {
			t.Errorf("%q -> %q (%d); want %q (%d)", tc.line, got, n, tc.want, tc.changed)
		}
	}
}

// The notice names the old format one way, in both its sentences. "The earlier
// module" meant nothing to anyone who never built gitsby.
func TestFormatNoticeOneName(t *testing.T) { // [df367]
	for _, mig := range []formatMigration{
		{kind: oldPinned, why: "the folder is read-only"},
		{kind: oldPinned, done: true, backup: "/h/old.shcl"},
	} {
		p, _, stderr := testPrinter()
		a := newApp(p)
		a.cfg = &config{file: "/h/config.shcl", migration: &mig, values: map[string]string{}}
		a.reportMigration()
		if got := stderr.String(); !strings.Contains(got, "earlier SHCL 3 spelling") || strings.Contains(got, "module") {
			t.Errorf("done=%v: %q", mig.done, got)
		}
	}
}

// A file stamped with a format newer than this build's is read by this build's
// rules, said once, and never rewritten, even with a time from before the move to
// v3.0.0-beta1, where a Format 3 file would be re-spelled.
const newerBody = "account: work\n\tname: \"O'Brien \\\\ x\"\n##\n##    Format   4\n##\n"

func TestNewerFormatIsSaid(t *testing.T) { // [dfg44]
	dir, file := writeOldPin(t, newerBody, true)
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	a.reportMigration()
	wantValue(t, a.cfg, "work", "name", `O'Brien \\ x`)
	msg := stderr.String()
	for _, want := range []string{"is in SHCL format 4, newer than this build reads.", "by format 3's rules", "File: " + nativePath(file)} {
		if !strings.Contains(msg, want) {
			t.Errorf("notice is missing %q: %q", want, msg)
		}
	}
	if strings.Count(msg, "newer than this build") != 1 {
		t.Errorf("said more than once: %q", msg)
	}
	if a.cfg.migration != nil || len(dirEntries(t, dir)) != 1 || readBack(t, file) != newerBody {
		t.Errorf("a newer file was converted: %+v, %v", a.cfg.migration, dirEntries(t, dir))
	}
}

// 'account set' and 'account unset' refuse before the plan, and the file stays.
func TestNewerFormatEditRefusesBeforePlan(t *testing.T) { // [dfg45]
	for _, unset := range []bool{false, true} {
		a, file := setApp(t, newerBody, "work", "name", "B")
		var err error
		if unset {
			a.cmd = command{name: "account-unset", arg: "work", arg2: "name", mutating: true}
			_, _, err = a.accountUnsetPlan()
		} else {
			_, err = a.accountSetPlan()
		}
		if err == nil || !strings.Contains(err.Error(), "newer SHCL format than this build writes") || !strings.Contains(err.Error(), "It names format 4.") || !strings.Contains(err.Error(), "Update ") {
			t.Errorf("unset=%v: %v", unset, err)
		}
		if a.set != nil || readBack(t, file) != newerBody {
			t.Errorf("unset=%v: planned or wrote", unset)
		}
	}
}

// The module's own save refusal reads the same, should a newer file reach the save.
func TestNewerFormatSaveRefusal(t *testing.T) { // [dfg46]
	a, file := setApp(t, newerBody, "work", "name", "B")
	tgt := accountSetTarget{file: file, read: newerBody, doc: shcl.Parse(newerBody), base: "account(0)", field: "name", value: "B"}
	tgt.doc.SetString("account(0).name", "B")
	a.set = &tgt
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "newer SHCL format than this build writes") || strings.Contains(err.Error(), "once that is fixed") {
		t.Errorf("save: %v", err)
	}
	if readBack(t, file) != newerBody {
		t.Error("the save wrote the file")
	}
}

// Only a time while the earlier module was in use says a file is its own. One older
// than the first build on it, or with no real time, as a Nix store gives, is read as
// v3 text and left alone.
func TestOldPinNeedsATimeInItsWindow(t *testing.T) { // [dfg49]
	for _, was := range []time.Time{time.Unix(1, 0), oldPinStart.Add(-time.Second), oldPinCutover} {
		dir, file := writeOldPin(t, oldPinBody, false)
		if err := os.Chtimes(file, was, was); err != nil {
			t.Fatal(err)
		}
		cfg := &config{values: map[string]string{}}
		opt := defaultOptions()
		opt.configFile, opt.configGiven = file, true
		if err := cfg.load(opt); err != nil {
			t.Fatal(err)
		}
		wantValue(t, cfg, "work", "name", `O'Brien \\ x`)
		if cfg.migration != nil || len(dirEntries(t, dir)) != 1 {
			t.Errorf("%v: converted: %+v", was, cfg.migration)
		}
	}
	for _, was := range []time.Time{oldPinStart, oldPinCutover.Add(-time.Second)} {
		if !fromOldPin(was) {
			t.Errorf("%v reads as outside the window", was)
		}
	}
}

// The kept copy has the file's own time, so moving it back reads as the file did,
// and is converted again the same way.
func TestOldPinBackupKeepsItsTime(t *testing.T) { // [dfg4a]
	dir, file := writeOldPin(t, oldPinBody, true)
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	load := func() *config {
		cfg := &config{values: map[string]string{}}
		opt := defaultOptions()
		opt.configFile, opt.configGiven = file, true
		if err := cfg.load(opt); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if cfg := load(); cfg.migration == nil || !cfg.migration.done {
		t.Fatalf("not converted: %+v", cfg.migration)
	}
	backup := backupIn(t, dir, "v3old")
	kept, err := os.Stat(backup)
	if err != nil || !kept.ModTime().Equal(before.ModTime()) {
		t.Fatalf("backup time %v, want %v (%v)", kept.ModTime(), before.ModTime(), err)
	}
	if err := os.Rename(backup, file); err != nil {
		t.Fatal(err)
	}
	cfg := load()
	wantValue(t, cfg, "work", "name", `O'Brien \ x`)
	if cfg.migration == nil || !cfg.migration.done {
		t.Errorf("the restored copy read as v3 text: %+v", cfg.migration)
	}
}

// Where the folder can't be written, the reason says so, not that a lock was busy.
func TestOldPinUnwritableNamesTheFolder(t *testing.T) { // [dfg4b]
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write")
	}
	dir, file := writeOldPin(t, oldPinBody, true)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	if cfg.migration == nil || cfg.migration.done || cfg.migration.why != "the folder it is in can't be written" {
		t.Errorf("%+v", cfg.migration)
	}
}

// In a folder that can't be written, every kind of old file gets a Fix naming the folder, in the notice and in account set's refusal, not one to run it again, which fails the same way.
func TestOldFormatUnwritableFolderFix(t *testing.T) { // [dg6c7]
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write")
	}
	const want = "Make the folder it is in writable, then run this again."
	for _, c := range []struct {
		name, body string
		old        bool
	}{{"2.x", shcl2Body, false}, {"flat", flatBody, false}, {"old pin", oldPinBody, true}} {
		t.Run(c.name, func(t *testing.T) {
			dir, file := writeOldPin(t, c.body, c.old)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			var stderr bytes.Buffer
			p := newPrinter()
			p.out, p.err = &bytes.Buffer{}, &stderr
			a := newApp(p)
			a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
			if err := a.resolveAccount(dir, ""); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("notice: %q", stderr.String())
			}
			a.cmd = command{name: "account-set", arg: "w", arg2: "name", arg3: "Bob", mutating: true}
			err := a.cmdAccountSet()
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "next run") {
				t.Errorf("set: %v", err)
			}
			if readBack(t, file) != c.body {
				t.Error("set wrote the file")
			}
		})
	}
}

// A read-only filesystem refuses a conversion the same way every run, so it gets its own Fix, and a permissions error keeps the folder one. Any other reason gets none, for account set to say run it again.
func TestConversionFixByCause(t *testing.T) { // [dg82p]
	wrapped := &shcl.WriteError{Err: fmt.Errorf("couldn't save: %w", &fs.PathError{Op: "open", Path: "x", Err: syscall.EROFS})}
	for _, c := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EROFS}, readOnlyFix},
		{wrapped, readOnlyFix},
		{&usageError{msg: "lock", cause: &fs.PathError{Op: "open", Path: "x", Err: syscall.EROFS}}, readOnlyFix},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EACCES}, "perm"},
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.ENOSPC}, ""},
		{errors.New("other"), ""},
	} {
		if got := conversionFix(c.err, "perm"); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}

// On a read-only mount, every kind of old file gets the read-only Fix in the notice and in account set's refusal, never the run-again one, and the file is left as it was. Runs itself again in a user and mount namespace, where the folder is bound read-only.
func TestOldFormatReadOnlyMountFix(t *testing.T) { // [dg82q]
	const env = "GITSBY_TEST_READONLY_DIR"
	kinds := []struct {
		name, body string
		old        bool
	}{{"2x", shcl2Body, false}, {"flat", flatBody, false}, {"oldpin", oldPinBody, true}}
	if root := os.Getenv(env); root != "" {
		if f, err := os.Create(filepath.Join(root, "probe")); err == nil || !errors.Is(err, syscall.EROFS) {
			if f != nil {
				_ = f.Close()
			}
			t.Fatalf("folder isn't read-only: %v", err)
		}
		for _, c := range kinds {
			t.Run(c.name, func(t *testing.T) {
				dir := filepath.Join(root, c.name)
				file := filepath.Join(dir, "config.shcl")
				var stderr bytes.Buffer
				p := newPrinter()
				p.out, p.err = &bytes.Buffer{}, &stderr
				a := newApp(p)
				a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
				if err := a.resolveAccount(dir, ""); err != nil {
					t.Fatal(err)
				}
				// Notes wrap at the terminal's width.
				flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
				if !strings.Contains(flat(stderr.String()), readOnlyFix) {
					t.Errorf("notice: %q", stderr.String())
				}
				a.cmd = command{name: "account-set", arg: "w", arg2: "name", arg3: "Bob", mutating: true}
				err := a.cmdAccountSet()
				if err == nil || !strings.Contains(flat(err.Error()), readOnlyFix) || strings.Contains(flat(err.Error()), "next run") {
					t.Errorf("set: %v", err)
				}
				if readBack(t, file) != c.body {
					t.Error("set wrote the file")
				}
			})
		}
		return
	}
	if runtime.GOOS != "linux" {
		t.Skip("needs unshare, which is Linux only")
	}
	if err := exec.Command("unshare", "-rm", "true").Run(); err != nil {
		t.Skipf("needs unprivileged user namespaces: %v", err)
	}
	root := t.TempDir()
	for _, c := range kinds {
		dir := filepath.Join(root, c.name)
		file := filepath.Join(dir, "config.shcl")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.old {
			was := oldPinCutover.Add(-time.Hour)
			if err := os.Chtimes(file, was, was); err != nil {
				t.Fatal(err)
			}
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("unshare", "-rm", "sh", "-c", `mount --bind "$1" "$1" && mount -o remount,bind,ro "$1" && exec "$2" -test.run='^TestOldFormatReadOnlyMountFix$' -test.count=1`, "sh", root, self) // #nosec G204 -- the test binary and its own temp folder
	cmd.Env = append(os.Environ(), env+"="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	for _, c := range kinds {
		if readBack(t, filepath.Join(root, c.name, "config.shcl")) != c.body {
			t.Errorf("%s: file changed", c.name)
		}
	}
}

// Hand-typed 2.x values where a quote mid-value opened a run, so a '#' or ',' after
// it was text. The converted file reads each the way the real 2.x module did, and
// keeps the comments 2.x saw.
func TestOld2xQuoteRuns(t *testing.T) { // [dfg4e]
	values := []string{`O"Brien#2`, `dev/c"#/proj`, `it's#1`, `O"Brien #2`, `0',0`, `x"y" #z`, `a"b#c" # mine`, `plain # note`}
	body := "account: w\n"
	for i, v := range values {
		body += "\tk" + strconv.Itoa(i) + ": " + v + "\n"
	}
	body += "\tpathcontains: dev/c\"#/proj\n" + shcl2Footer
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	if cfg.migration == nil || !cfg.migration.done {
		t.Fatalf("not converted: %+v", cfg.migration)
	}
	old, now := shcl2.Parse(body), shcl.Parse(readBack(t, file))
	for i := range values {
		k := "k" + strconv.Itoa(i)
		was, _ := old.GetString("account[#0]." + k)
		if got, _ := now.GetString("account(0)." + k); got != was {
			t.Errorf("%s: 2.x read %q, now %q", values[i], was, got)
		}
	}
	if got := readBack(t, file); !strings.Contains(got, "\tk6: 'a\"b#c\"' # mine\n") || !strings.Contains(got, "\tk7: plain # note\n") {
		t.Errorf("comments not kept:\n%s", got)
	}
	if len(cfg.segments) != 1 || cfg.segments[0].written != `dev/c"#/proj` {
		t.Errorf("folder rule: %+v", cfg.segments)
	}
}

// A value no quote can keep, here for its backslash, keeps the file as it is. The
// notice names the line, and an edit refuses with a fix that names it too.
func TestOld2xUnquotableRefuses(t *testing.T) { // [dfg4f]
	body := "account: w\n\tname: C:\\it's#x\n" + shcl2Footer
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(dir, ""); err != nil {
		t.Fatal(err)
	}
	if names := dirEntries(t, dir); len(names) != 1 || readBack(t, file) != body {
		t.Errorf("left behind: %v", names)
	}
	for _, want := range []string{"couldn't be converted", "Why:  line 2 reads one way in the old format", "Fix:  Put the value on line 2 in quotes"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("notice is missing %q: %q", want, stderr.String())
		}
	}
	a.cmd = command{name: "account-set", arg: "w", arg2: "email", arg3: "e@x", mutating: true}
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "Put the value on line 2 in quotes") || strings.Contains(err.Error(), "next run tries") {
		t.Errorf("set: %v", err)
	}
	if readBack(t, file) != body {
		t.Error("set wrote the file")
	}
}

// A 2.x file that isn't converted gives one account of how the run read it, and
// it is the reading the values have. A line no quote fits reads the new way; a
// file kept only because its folder can't be written reads as 2.x read it.
func TestOld2xNoticeOneReading(t *testing.T) { // [dfhjk]
	for _, c := range []struct {
		name, value, read, says, not string
		lock                         bool
	}{
		{"a line no quote fits", `it's a"b#c`, `it's a"b`, "This run read it in the new format.", "in that format", false},
		{"a folder that can't be written", `O"Brien#2`, `O"Brien#2`, "This run read it in that format.", "in the new format", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.lock && (isWindows() || os.Geteuid() == 0) {
				t.Skip("needs a folder this user can't write")
			}
			body := "account: w\n\tname: " + c.value + "\n" + shcl2Footer
			dir := t.TempDir()
			file := filepath.Join(dir, "config.shcl")
			if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.lock {
				if err := os.Chmod(dir, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			}
			var stderr bytes.Buffer
			p := newPrinter()
			p.out, p.err = &bytes.Buffer{}, &stderr
			a := newApp(p)
			a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
			if err := a.resolveAccount(dir, ""); err != nil {
				t.Fatal(err)
			}
			wantValue(t, a.cfg, "w", "name", c.read)
			out := stderr.String()
			if !strings.Contains(out, "couldn't be converted. "+c.says) || strings.Contains(out, c.not) || strings.Contains(out, "this run read") {
				t.Errorf("notice: %q", out)
			}
			a.cmd = command{name: "account-set", arg: "w", arg2: "email", arg3: "e@x", mutating: true}
			if err := a.cmdAccountSet(); err == nil || strings.Contains(err.Error(), "this run read") {
				t.Errorf("set: %v", err)
			}
		})
	}
}

// 2.x trimmed every Unicode space at a piece's edges, and the module keeps one a backslash takes, such as `\` then a form feed. The converted file reads what 2.x read, lists and comments included.
func TestOld2xEdgeSpaces(t *testing.T) { // [dg4h1]
	values := []string{"\\\f", "a\\\v", "x\\\u3000", "\\\u00a0", "\\\f # c", "\\\f#c", "\f\\", "\\\f\\\f", "a, \\\f", "plain\t"}
	// The list goes under a key gitsby reads as a list. Under any other, 2.x read it as one string, which the module's list doesn't read back, so the whole file was kept (20261203).
	key := func(i int) string {
		if i == 8 {
			return "pathcontains"
		}
		return "k" + strconv.Itoa(i)
	}
	body := "account: w\n"
	for i, v := range values {
		body += "\t" + key(i) + ": " + v + "\n"
	}
	body += shcl2Footer
	cfg := writeConfig(t, body)
	if cfg.migration == nil || !cfg.migration.done {
		t.Fatalf("not converted: %+v", cfg.migration)
	}
	got := readBack(t, cfg.file)
	old, now := shcl2.Parse(body), shcl.Parse(got)
	for i, v := range values {
		k := key(i)
		was, _ := old.GetStringArray("account[#0]." + k)
		is, _ := now.GetStringArray("account(0)." + k)
		if strings.Join(was, "\x00") != strings.Join(is, "\x00") {
			t.Errorf("%q: 2.x read %q, now %q", v, was, is)
		}
	}
	for _, want := range []string{"\tk4: \\  # c\n", "\tk5: \\ #c\n", "\tk9: plain\t\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in\n%s", want, got)
		}
	}
}

// A list piece ending in a lone backslash before a gap has no spelling that keeps the gap apart from the comma, so the file is kept as it was and the notice names the line.
func TestOld2xListBackslashRefuses(t *testing.T) { // [dg4h2]
	for _, v := range []string{"a\\ , b", "a\\\t, b", "\\\f, b", "x, a\\\\\\ ,b"} {
		body := "account: w\n\tpathcontains: " + v + "\n" + shcl2Footer
		cfg := writeConfig(t, body)
		if cfg.migration == nil || cfg.migration.done || !strings.HasPrefix(cfg.migration.why, "line 2 ") {
			t.Errorf("%q: %+v", v, cfg.migration)
		}
		if readBack(t, cfg.file) != body {
			t.Errorf("%q: the file changed", v)
		}
	}
	// An even run is a backslash the escape kept, so the list converts.
	cfg := writeConfig(t, "account: w\n\tpathcontains: a\\\\ , b\n"+shcl2Footer)
	if cfg.migration == nil || !cfg.migration.done {
		t.Errorf("even run: %+v", cfg.migration)
	}
}

// In a list, 2.x ran a quote mid-piece to the end of the line, so dev, O'Brien, work was 2 pieces, and the module reads 3. The file is kept as it was; a list with the quote run closed converts.
func TestOld2xListQuoteRunRefuses(t *testing.T) { // [dg4hq]
	for _, v := range []string{"dev, O'Brien, work", ", a'b,c", ",x\"00,0000", "dev, O'Brien, work # mine"} {
		body := "account: w\n\tpathcontains: " + v + "\n" + shcl2Footer
		cfg := writeConfig(t, body)
		if cfg.migration == nil || cfg.migration.done || !strings.HasPrefix(cfg.migration.why, "line 2 ") {
			t.Errorf("%q: %+v", v, cfg.migration)
		}
		if readBack(t, cfg.file) != body {
			t.Errorf("%q: the file changed", v)
		}
	}
	body := "account: w\n\tpathcontains: dev, O'Brien's, work\n" + shcl2Footer
	cfg := writeConfig(t, body)
	was, _ := shcl2.Parse(body).GetStringArray("account[#0].pathcontains")
	if got, _ := shcl.Parse(readBack(t, cfg.file)).GetStringArray("account(0).pathcontains"); cfg.migration == nil || !cfg.migration.done || len(got) != 3 || strings.Join(got, "\x00") != strings.Join(was, "\x00") {
		t.Errorf("closed run: %+v, 2.x read %q, now %q", cfg.migration, was, got)
	}
}

// 2.x read a byte that isn't UTF-8 as U+FFFD, one per byte, and v3 keeps the byte.
// The converted file holds U+FFFD where 2.x read it, counted as a line re-spelled,
// and the comments keep their bytes. The kept copy is the file as it was.
func TestOld2xBrokenByte(t *testing.T) { // [dfg5b]
	body := "# n\x87te\naccount: w\n\tname: \x87\n\temail: a\xff\xfe@x # b\x87\n\tsshkey: O\"Br\xe9en#2\n" + shcl2Footer
	dir := t.TempDir()
	file := filepath.Join(dir, "config.shcl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config{values: map[string]string{}}
	opt := defaultOptions()
	opt.configFile, opt.configGiven = file, true
	if err := cfg.load(opt); err != nil {
		t.Fatal(err)
	}
	if cfg.migration == nil || !cfg.migration.done || cfg.migration.changed != 3 {
		t.Fatalf("%+v", cfg.migration)
	}
	old, now := shcl2.Parse(body), shcl.Parse(readBack(t, file))
	for _, k := range []string{"name", "email", "sshkey"} {
		was, _ := old.GetString("account[#0]." + k)
		if got, _ := now.GetString("account(0)." + k); got != was || !utf8.ValidString(got) {
			t.Errorf("%s: 2.x read %q, now %q", k, was, got)
		}
	}
	if got := cfg.value("w", "name"); got != "�" {
		t.Errorf("name reads %q", got)
	}
	got := readBack(t, file)
	for _, want := range []string{"# n\x87te\n", "\tname: �\n", "\temail: a��@x # b\x87\n", "\tsshkey: 'O\"Br�en#2'\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in\n%s", want, got)
		}
	}
	if readBack(t, backupIn(t, dir, "v2")) != body {
		t.Error("the kept copy isn't the file as it was")
	}
}
