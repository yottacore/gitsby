// Version bumping. The suffix cases are the ones that matter: a candidate's own
// version is what follows it, and calling that an invented version would let the
// "nothing new to release" guard refuse a deliberate promotion.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

func TestNextVersion(t *testing.T) { // [dbfrk]
	tests := []struct {
		latest string
		want   string
		bumped bool
	}{
		{"v2.1.0", "2.1.1", true},
		{"2.1.0", "2.1.1", true},
		{"v2.1.9", "2.1.10", true},
		{"v1.2", "1.2.1", true}, // short tags pad out
		{"v2020", "2020.0.1", true},
		{"v2.0.0-rc1", "2.0.0", false}, // promoting a candidate is deliberate
		{"v2.0.0.beta", "2.0.0", false},
		{"", "0.1.0", true}, // first release ever
		{"nonsense", "0.1.0", true},
	}
	for _, tc := range tests {
		got, bumped := nextVersion(tc.latest)
		if got != tc.want || bumped != tc.bumped {
			t.Errorf("nextVersion(%q) = %q,%v; want %q,%v", tc.latest, got, bumped, tc.want, tc.bumped)
		}
	}
}

// The scan only read tags with a 'v', so a repo tagged 1.4.2 started over at 0.1.0,
// and pushed it.
func TestNewestReleaseTag(t *testing.T) { // [dcnqj]
	tests := []struct {
		sorted []string
		want   string
	}{
		{nil, ""},
		{[]string{"v1.2.0", "v1.1.0"}, "v1.2.0"},
		{[]string{"1.4.2", "1.4.1"}, "1.4.2"},
		{[]string{"v1.0.0", "2.0.0"}, "2.0.0"},
		{[]string{"2.9.9", "v3.0.0"}, "v3.0.0"},
		{[]string{"20260915", "1.0.0"}, "1.0.0"}, // a date is not a version
		{[]string{"20260915"}, ""},
		{[]string{"v2.0.0", "2.0.0-rc1"}, "v2.0.0"},
		{[]string{"v2.0.0-rc1", "2.0.0"}, "2.0.0"},
	}
	for _, tc := range tests {
		if got := newestReleaseTag(tc.sorted); got != tc.want {
			t.Errorf("newestReleaseTag(%q) = %q, want %q", tc.sorted, got, tc.want)
		}
	}
}

// The lists are in the order git's tag scan gives, versionsort.suffix=- and all. It
// put v3.0.0.rc1 above v3.0.0, so the next version came out as v3.0.0 again, and a
// failed push was finished on the candidate's tag rather than the release's.
func TestNewestReleaseTagDotCandidate(t *testing.T) { // [dfj8g]
	tests := []struct {
		sorted []string
		want   string
	}{
		{[]string{"v3.0.0.rc1", "v3.0.0", "v3.0.0-rc.2"}, "v3.0.0"},
		{[]string{"v3.0.0.rc1.2", "v3.0.0.rc1", "v3.0.0"}, "v3.0.0"},
		{[]string{"3.0.0.rc1", "3.0.0"}, "3.0.0"},
		{[]string{"v3.0.0.rc1", "3.0.0"}, "3.0.0"},
		{[]string{"v3.0.0.rc1", "v3.0.0-rc.2"}, "v3.0.0.rc1"}, // a tie keeps git's order
		{[]string{"v3.0.0-rc.2", "v3.0.0-rc.1"}, "v3.0.0-rc.2"},
		{[]string{"v3.0.1", "v3.0.0.rc1", "v3.0.0"}, "v3.0.1"},
		{[]string{"v1.2.1", "v1.2"}, "v1.2.1"},
	}
	for _, tc := range tests {
		if got := newestReleaseTag(tc.sorted); got != tc.want {
			t.Errorf("newestReleaseTag(%q) = %q, want %q", tc.sorted, got, tc.want)
		}
	}
}

// Every new tag used to gain a 'v', so a repo tagged 1.4.2 went on with v1.4.3.
func TestNextReleaseTag(t *testing.T) { // [dcnqp]
	tests := []struct{ latest, want string }{
		{"", "v0.1.0"},
		{"v1.4.2", "v1.4.3"},
		{"1.4.2", "1.4.3"},
		{"1.3.0-rc1", "1.3.0"},
	}
	for _, tc := range tests {
		if got, _ := nextReleaseTag(tc.latest); got != tc.want {
			t.Errorf("nextReleaseTag(%q) = %q, want %q", tc.latest, got, tc.want)
		}
	}
}

func TestReleaseVersionShape(t *testing.T) { // [dbfrm]
	for _, ok := range []string{"1.0.0", "10.20.30", "2.0.0-rc1", "2.0.0.beta"} {
		if !releaseVerRE.MatchString(ok) {
			t.Errorf("%q was refused", ok)
		}
	}
	for _, bad := range []string{"1", "1.0", "v1.0.0", "1.0.0 ", "one.two.three", ""} {
		if releaseVerRE.MatchString(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// A version git can't tag passed, and 'release' stopped at 'git tag' with the
// release merge already on main. Each short suffix from these pieces that passes
// has to be a tag git takes, and the ones it refuses have to be refused here.
func TestReleaseVersionGitCanTag(t *testing.T) { // [df4yj]
	for _, bad := range []string{"1.2.3.lock", "1.2.3-rc.lock", "1.2.3-a..b", "1.2.3-", "1.2.3.", "1.2.3-a.", "1.2.3rc1"} {
		if releaseVersionOK(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, ok := range []string{"1.2.3", "1.2.3-beta.1", "1.2.3.4", "1.2.3-lock", "1.2.3-x.lock1", "1.2.3--a"} {
		if !releaseVersionOK(ok) {
			t.Errorf("%q was refused", ok)
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	pieces := []string{"-", ".", "a", "0", "lock"}
	suffixes := []string{""}
	for n, from := 0, 0; n < 3; n++ {
		to := len(suffixes)
		for _, s := range suffixes[from:to] {
			for _, p := range pieces {
				suffixes = append(suffixes, s+p)
			}
		}
		from = to
	}
	accepted := 0
	for _, s := range suffixes {
		ver := "1.2.3" + s
		if !releaseVersionOK(ver) {
			continue
		}
		accepted++
		if err := exec.Command("git", "check-ref-format", "refs/tags/v"+ver).Run(); err != nil {
			t.Errorf("%q passes, and git can't tag it", ver)
		}
	}
	if accepted < 20 {
		t.Errorf("only %d of %d versions passed, so git was asked about too few", accepted, len(suffixes))
	}
}

// A tag named like a branch the guard reads must not stand in for it. Each case
// has unreleased work, so the guard has to let the release go ahead.
func TestReleaseGuardBesideSameNamedTags(t *testing.T) { // [ddgc1]
	for _, tc := range []struct {
		name string
		dev  string
		tags []string
	}{
		{"main and origin/main", "", []string{"main", "origin/main"}},
		{"origin/dev", "push", []string{"origin/dev"}},
		{"local dev", "local", []string{"dev"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, clone := gittest.Repo(t)
			gittest.Git(t, clone, "tag", "-a", "v1.0.0", "-m", "v1.0.0")
			for _, tag := range tc.tags {
				gittest.Git(t, clone, "tag", tag)
			}
			if tc.dev != "" {
				gittest.Git(t, clone, "checkout", "-q", "-b", "dev")
				gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "unreleased")
				if tc.dev == "push" {
					gittest.Git(t, clone, "push", "-q", "-u", "origin", "dev")
				}
				gittest.Git(t, clone, "checkout", "-q", "main")
			} else {
				gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "unreleased")
				gittest.Git(t, clone, "push", "-q", "origin", "refs/heads/main")
			}
			gittest.Git(t, clone, "remote", "set-head", "origin", "main")
			t.Chdir(clone)
			a := newApp(newPrinter())
			a.rel = releasePlan{tag: "v1.0.1", bumped: true}
			if err := a.releasePreflight(); err != nil {
				t.Errorf("releasePreflight() with unreleased work = %v, want nil", err)
			}
		})
	}
}

// Only a tag the numbering counts says the tip is out. Any other tag there, such as one for a demo, is no reason to refuse the work since the last release.
func TestReleaseGuardCountsReleaseTags(t *testing.T) { // [dh1gc]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "tag", "-a", "v1.0.0", "-m", "v1.0.0")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "unreleased")
	gittest.Git(t, clone, "tag", "demo")
	gittest.Git(t, clone, "push", "-q", "--tags", "origin", "refs/heads/main")
	gittest.Git(t, clone, "remote", "set-head", "origin", "main")
	t.Chdir(clone)
	preflight := func() (string, error) {
		p, out, _ := testPrinter()
		a := newApp(p)
		if err := a.resolveRelease(); err != nil {
			t.Fatal(err)
		}
		err := a.releasePreflight()
		return out.String(), err
	}
	if out, err := preflight(); err != nil {
		t.Errorf("with only 'demo' on the tip, releasePreflight() = %v, want nil: %s", err, out)
	}
	gittest.Git(t, clone, "tag", "-a", "v1.0.1", "-m", "v1.0.1")
	if _, err := preflight(); !errors.Is(err, errDone) {
		t.Errorf("with v1.0.1 on the tip too, releasePreflight() = %v, want errDone", err)
	}
}

// A bare 'v' is a version typed wrong, not one left out, which cuts the next release.
func TestReleaseBareV(t *testing.T) { // [dh1gd]
	gittest.Isolate(t)
	t.Chdir(t.TempDir())
	a := &app{cmd: command{arg: "v"}}
	if err := a.resolveRelease(); err == nil || !strings.Contains(err.Error(), "'v' is not a version.") {
		t.Errorf("resolveRelease() with 'v' = %v, tag %q, want a refusal naming it", err, a.rel.tag)
	}
}

// What a release that stopped part way has left, by where the 4 branches sit. A branch that went its own way, or on past the release, is no part of one.
func TestUnpushedRelease(t *testing.T) { // [dh1h6]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "remote", "set-head", "origin", "main")
	gittest.Git(t, clone, "checkout", "-q", "--detach")
	for _, at := range []string{"first", "aside"} {
		gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", at)
		gittest.Git(t, clone, "branch", at)
	}
	gittest.Git(t, clone, "checkout", "-q", "--detach", "first")
	for _, at := range []string{"release", "past"} {
		gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", at)
		gittest.Git(t, clone, "branch", at)
	}
	gittest.Git(t, clone, "tag", "v1.0.0", "release")
	t.Chdir(clone)
	for _, tc := range []struct {
		mainAt, dev, onOrigin string // onOrigin is origin's dev
		left                  int
	}{
		{"first", "release", "first", leftMain},
		{"", "", "", leftMain},
		{"past", "release", "first", leftNone},
		{"aside", "release", "first", leftNone},
		{"release", "release", "release", leftNone},
		{"release", "release", "first", leftDevPush},
		{"release", "release", "aside", leftNone},
		{"release", "first", "first", leftDev},
		{"release", "first", "aside", leftNone},
		{"release", "first", "release", leftNone},
		{"release", "past", "first", leftNone},
		{"release", "aside", "first", leftNone},
		{"release", "", "first", leftNone},
		{"release", "first", "", leftNone},
	} {
		for ref, at := range map[string]string{"refs/heads/main": "release", "refs/remotes/origin/main": tc.mainAt, "refs/heads/dev": tc.dev, "refs/remotes/origin/dev": tc.onOrigin} {
			if at == "" {
				gittest.Git(t, clone, "update-ref", "-d", ref)
			} else {
				gittest.Git(t, clone, "update-ref", ref, "refs/heads/"+at)
			}
		}
		want := ""
		if tc.left != leftNone {
			want = "v1.0.0"
		}
		if tag, left := newApp(newPrinter()).unpushedRelease(); tag != want || left != tc.left {
			t.Errorf("origin's main at %q, dev at %q, origin's dev at %q: unpushedRelease() = %q, %d, want %q, %d", tc.mainAt, tc.dev, tc.onOrigin, tag, left, want, tc.left)
		}
	}
}
