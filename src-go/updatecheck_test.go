// The check for a newer release at startup: its settings, its schedule, and what it says.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUpdateSettings(t *testing.T) { // [dh28z]
	for _, c := range []struct {
		body, check, frequency string
		rules                  releaseRules
		unknown                string
	}{
		{"", "off", "monthly", releaseRules{minor: true, patch: true}, ""},
		{"updates:\n\tcheck: on\n", "on", "monthly", releaseRules{minor: true, patch: true}, ""},
		{"Updates:\n\tCheck: TRUE\n\tfrequency: Weekly\n\tmajor: yes\n\tminor: no\n\tpatch: off\n\tprerelease: on\n", "on", "weekly", releaseRules{major: true, pre: true}, ""},
		{"updates.check: on\nupdates.frequency: yearly\n", "on", "yearly", releaseRules{minor: true, patch: true}, ""},
		// Anything it doesn't take is listed, and the default stands.
		{"updates:\n\tcheck: always\n\tfrequency: fortnightly\n", "off", "monthly", releaseRules{minor: true, patch: true}, "updates.check: always (takes on or off)|updates.frequency: fortnightly (takes hourly, daily, weekly, monthly, quarterly or yearly)"},
		{"updates:\n\tchek: on\n", "off", "monthly", releaseRules{minor: true, patch: true}, "updates.chek"},
		{"updates: on\n", "off", "monthly", releaseRules{minor: true, patch: true}, "updates: on (its settings go on lines indented under it)"},
		{"updates:\n\tcheck: on\n\t\tmajor: on\n", "on", "monthly", releaseRules{minor: true, patch: true}, "updates.check.major (indented under check)"},
		// The last line is read, across blocks too, and the earlier one listed.
		{"updates:\n\tcheck: on\n\nupdates:\n\tcheck: off\n", "off", "monthly", releaseRules{minor: true, patch: true}, "updates.check: on (line 2; line 5 gives it again, and that one is read)"},
	} {
		cfg := writeConfig(t, c.body)
		if cfg.update("check") != c.check || cfg.update("frequency") != c.frequency || cfg.releaseRules() != c.rules {
			t.Errorf("%q: check %s, %s, %+v", c.body, cfg.update("check"), cfg.update("frequency"), cfg.releaseRules())
		}
		if got := strings.Join(cfg.unknown, "|"); got != c.unknown {
			t.Errorf("%q: ignored %q, want %q", c.body, got, c.unknown)
		}
		if len(cfg.accountNames()) != 0 {
			t.Errorf("%q: read as accounts %q", c.body, cfg.accountNames())
		}
	}
}

// Off by default, never on a dev build whatever the file says, and never where nobody would read it.
func TestWantsUpdateCheck(t *testing.T) { // [dh290]
	keepStamp(t)
	t.Setenv("SUDO_UID", "")
	const on = "updates:\n\tcheck: on\n"
	for _, c := range []struct {
		version, body, sudo string
		quiet, noFetch      bool
		want                bool
	}{
		{version: "3.0.0", body: on, want: true},
		{version: "3.0.0-rc.1", body: on, want: true},
		{version: "3.0.0"},
		{version: "3.0.0", body: "updates:\n\tfrequency: hourly\n"},
		{version: "3.0.0-rc.1-14-gabc1234", body: on},
		{version: "3.0.0-dirty", body: on},
		{version: "0.0.0-dev", body: on},
		{version: "3.0.0", body: on, quiet: true},
		{version: "3.0.0", body: on, noFetch: true},
		{version: "3.0.0", body: on, sudo: "1000"},
	} {
		version = c.version
		t.Setenv("SUDO_UID", c.sudo)
		a := newApp(newPrinter())
		a.cfg, a.opt.quiet, a.opt.fetch = writeConfig(t, c.body), c.quiet, !c.noFetch
		if got := a.wantsUpdateCheck(); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestUpdateSchedule(t *testing.T) { // [dh291]
	for frequency, want := range map[string]time.Duration{"daily": day, "weekly": 7 * day, "monthly": 30 * day, "quarterly": 91 * day, "yearly": 365 * day} {
		if got := checkGap(frequency, true); got != want {
			t.Errorf("%s: %v", frequency, got)
		}
	}
	if pre, full := checkGap("hourly", true), checkGap("hourly", false); pre != time.Hour || full != day {
		t.Errorf("hourly is %v on a pre-release and %v on a full one", pre, full)
	}
	now := time.Unix(1_800_000_000, 0)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, c := range []struct {
		name  string
		times checkTimes
		want  bool
	}{
		{"never", checkTimes{}, true},
		{"last week", checkTimes{ago(7 * day), ago(7 * day)}, false},
		{"last month", checkTimes{ago(30 * day), ago(30 * day)}, true},
		{"failed a minute ago", checkTimes{ago(40 * day), ago(time.Minute)}, false},
		{"failed an hour ago", checkTimes{ago(40 * day), ago(time.Hour)}, true},
		{"clock set back", checkTimes{ago(-day), ago(-day)}, true},
	} {
		if got := c.times.due(now, 30*day); got != c.want {
			t.Errorf("%s: due %v", c.name, got)
		}
	}
}

// However many runs start at once, one of them asks.
func TestOneRunChecks(t *testing.T) { // [dh292]
	file := filepath.Join(t.TempDir(), "cache", "gitsby", "update-check")
	now := time.Now()
	claims := func(n int, at time.Time) int {
		var wg sync.WaitGroup
		won := make(chan bool, n)
		for range n {
			wg.Go(func() { won <- claimCheck(file, at, day) })
		}
		wg.Wait()
		close(won)
		got := 0
		for w := range won {
			if w {
				got++
			}
		}
		return got
	}
	if got := claims(40, now); got != 1 {
		t.Errorf("%d of 40 took the check", got)
	}
	if got := claims(5, now.Add(time.Minute)); got != 0 {
		t.Errorf("%d took it again a minute later", got)
	}
	if got := claims(40, now.Add(2*time.Hour)); got != 1 {
		t.Errorf("%d of 40 took it once the wait was over", got)
	}
	// A lock left by a killed run delays the check once at most, and a live one is left alone.
	lock := file + ".lock"
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	later := now.Add(4 * time.Hour)
	if claimCheck(file, later, day) {
		t.Error("took it past another run's lock")
	}
	old := time.Now().Add(-2 * checkLockStale)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if !claimCheck(file, later, day) {
		t.Error("a stale lock still holds it up")
	}
	// A garbled file reads as never, and nowhere to write means no check.
	if err := os.WriteFile(file, []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !claimCheck(file, later, day) {
		t.Error("a garbled file stopped the check")
	}
	if claimCheck(filepath.Join(file, "under", "a-file"), later, day) {
		t.Error("checks with nowhere to note it")
	}
}

// From the request to the words, and what each result leaves for the next run to read.
func TestUpdateCheckTells(t *testing.T) { // [dh293]
	keepStamp(t)
	version = "3.0.0"
	list := "[" + relJSON("v4.0.0", false) + "," + relJSON("v3.1.0", false) + "," + relJSON("v3.0.2", false) + "]"
	now := time.Now()
	for _, c := range []struct{ name, list, body, want string }{
		{"minor", list, "", "Release v3.1.0 of gitsby is out. This is v3.0.0.\n  To upgrade: gitsby upgrade\n\n"},
		// Named wherever a run that can't read these settings would pick another.
		{"major", list, "updates:\n\tmajor: on\n", "Release v4.0.0 of gitsby is out. This is v3.0.0.\n  To upgrade: gitsby upgrade v4.0.0\n\n"},
		{"patch only", list, "updates:\n\tminor: off\n", "Release v3.0.2 of gitsby is out. This is v3.0.0.\n  To upgrade: gitsby upgrade v3.0.2\n\n"},
		{"none taken", list, "updates:\n\tminor: off\n\tpatch: off\n", ""},
		{"up to date", "[" + relJSON("v3.0.0", false) + "]", "", ""},
		{"no answer", "<html>", "", ""},
	} {
		file := filepath.Join(t.TempDir(), "update-check")
		h := newRelHost(t, c.list)
		var out, errOut bytes.Buffer
		a := newApp(&printer{out: &out, err: &errOut})
		a.cfg = writeConfig(t, c.body)
		a.askForUpdate(h.src, file, now, runtime.GOOS, runtime.GOARCH)
		a.tellUpdate()
		a.endProbes()
		if errOut.String() != c.want || out.Len() != 0 {
			t.Errorf("%s: said %q, and %q on stdout", c.name, errOut.String(), out.String())
		}
		if times := readCheckTimes(file); times.tried.Unix() != now.Unix() || (times.checked.Unix() == now.Unix()) != (c.name != "no answer") {
			t.Errorf("%s: noted %+v", c.name, times)
		}
		if asked := h.asked(); len(asked) != 1 || asked[0].path != "/list" || asked[0].head.Get("Authorization") != "" {
			t.Errorf("%s: asked %v", c.name, asked)
		}
	}
	news := updateNews{"v3.1.0", true}
	if got := updateLines(news, "linux", false)[1]; got != "  To upgrade: sudo gitsby upgrade" {
		t.Errorf("a system install: %q", got)
	}
	if got := updateLines(news, "windows", false)[1]; got != "  To upgrade, in a terminal opened as administrator: gitsby upgrade" {
		t.Errorf("a Windows system install: %q", got)
	}
}
