// Saying a newer release is out. Off unless the accounts file turns it on. A run now and then asks GitHub while the command works, and names the command that upgrades. It never upgrades anything.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yottacore/gitsby/internal/kit/buildinfo"
	"github.com/yottacore/gitsby/internal/kit/tty"
	shcl "github.com/yottacore/shcl/source/go/v3"
)

// updateKeys are the settings under 'updates' in the accounts file, each with its default and what it takes.
var updateKeys = []struct {
	name, def string
	takes     []string
}{
	{"check", "off", onOff},
	{"frequency", "monthly", []string{"hourly", "daily", "weekly", "monthly", "quarterly", "yearly"}},
	{"major", "off", onOff},
	{"minor", "on", onOff},
	{"patch", "on", onOff},
	{"prerelease", "off", onOff},
}

var onOff = []string{"on", "off"}

// updateValue is a setting as the code reads it, or "" for one it doesn't take.
func updateValue(name, value string) string {
	value = strings.ToLower(value)
	switch value {
	case "true", "yes":
		value = "on"
	case "false", "no":
		value = "off"
	}
	for _, k := range updateKeys {
		if k.name == name && slices.Contains(k.takes, value) {
			return value
		}
	}
	return ""
}

// loadUpdates reads the 'updates' block. A value it doesn't take is listed as ignored, and the default stands.
func (c *config) loadUpdates(text string, doc *shcl.Document) {
	var fields []string
	for i := range doc.Count("updates") {
		at := fmt.Sprintf("updates(%d)", i)
		if v := doc.GetStringOr(at, ""); v != "" {
			c.unknown = append(c.unknown, "updates: "+v+" (its settings go on lines indented under it)")
		}
		for _, field := range dedupe(doc.Children(at)) {
			if !slices.Contains(fields, field) {
				fields = append(fields, field)
			}
			c.listNested(doc, at+"."+shcl.QuoteSegment(field), "updates."+field, field)
		}
	}
	for _, field := range fields {
		disp := "updates." + field
		var takes []string
		for _, k := range updateKeys {
			if k.name == field {
				takes = k.takes
			}
		}
		if takes == nil {
			c.unknown = append(c.unknown, disp)
			continue
		}
		find := func(d *shcl.Document) []binding {
			var out []binding
			for i := range d.Count("updates") {
				out = append(out, bindings(d, fmt.Sprintf("updates(%d).%s", i, field), disp)...)
			}
			return out
		}
		got := c.lastBinding(everyBinding(text, find(doc), find)).value
		if v := updateValue(field, got); v != "" {
			c.values[disp] = v
			continue
		}
		last := len(takes) - 1
		c.unknown = append(c.unknown, disp+": "+got+" (takes "+strings.Join(takes[:last], ", ")+" or "+takes[last]+")")
	}
}

func (c *config) update(name string) string {
	if v := c.values["updates."+name]; v != "" {
		return v
	}
	for _, k := range updateKeys {
		if k.name == name {
			return k.def
		}
	}
	return ""
}

func (c *config) releaseRules() releaseRules {
	on := func(name string) bool { return c.update(name) == "on" }
	return releaseRules{major: on("major"), minor: on("minor"), patch: on("patch"), pre: on("prerelease")}
}

const day = 24 * time.Hour

// checkGap is how long to leave between checks. Full releases don't come by the hour, so there hourly means daily.
func checkGap(frequency string, onPre bool) time.Duration {
	switch frequency {
	case "hourly":
		if onPre {
			return time.Hour
		}
		return day
	case "daily":
		return day
	case "weekly":
		return 7 * day
	case "quarterly":
		return 91 * day
	case "yearly":
		return 365 * day
	}
	return 30 * day
}

const (
	// A check gets this long from when the command starts, so an offline machine waits no longer than that at the end.
	checkWait = 3 * time.Second
	// One that failed isn't tried again sooner than this.
	checkRetry = time.Hour
	// The lock is held for a moment. One this old was left by a run that was killed.
	checkLockStale = time.Minute
)

// checkTimes are when a check last worked, and when one was last tried.
type checkTimes struct{ checked, tried time.Time }

// readCheckTimes takes a missing or garbled file as never, which costs one check.
func readCheckTimes(file string) checkTimes {
	data, err := os.ReadFile(file) // #nosec G304 -- our own cache file
	if err != nil {
		return checkTimes{}
	}
	var checked, tried int64
	if _, err := fmt.Sscanf(string(data), "checked %d\ntried %d\n", &checked, &tried); err != nil {
		return checkTimes{}
	}
	return checkTimes{time.Unix(checked, 0), time.Unix(tried, 0)}
}

func (t checkTimes) write(file string) error {
	return os.WriteFile(file, fmt.Appendf(nil, "checked %d\ntried %d\n", max(0, t.checked.Unix()), max(0, t.tried.Unix())), 0o600)
}

// due is whether enough time has passed. A time ahead of now means the clock was set back, so it doesn't count.
func (t checkTimes) due(now time.Time, gap time.Duration) bool {
	passed := func(since time.Time, gap time.Duration) bool { return since.After(now) || now.Sub(since) >= gap }
	return passed(t.checked, gap) && passed(t.tried, min(gap, checkRetry))
}

// claimCheck says whether this run is the one to ask. Runs starting together take turns on a lock, and the first writes down that it's trying, which the rest then read. When nothing can be written down there's no check, or every run would make one.
func claimCheck(file string, now time.Time, gap time.Duration) bool {
	if !readCheckTimes(file).due(now, gap) {
		return false
	}
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return false
	}
	lock := file + ".lock"
	if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > checkLockStale {
		_ = os.Remove(lock) // if it won't go, the create below says so
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- beside our own cache file
	if err != nil {
		return false
	}
	defer func() { _ = os.Remove(lock) }() // ours, and a stale one is cleared above
	_ = f.Close()                          // nothing was written
	times := readCheckTimes(file)
	if !times.due(now, gap) {
		return false
	}
	times.tried = now
	return times.write(file) == nil
}

// checkFile is in the cache folder, so it can be thrown away. That only brings the next check forward.
func checkFile() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, meName, "update-check")
}

// wantsUpdateCheck: only a release build told to, with a person there to read it. sudo keeps HOME on some systems, and a file root left there would stop every later check.
func (a *app) wantsUpdateCheck() bool {
	return buildinfo.IsRelease(version) && a.cfg.update("check") == "on" && !a.opt.quiet && a.opt.fetch && os.Getenv("SUDO_UID") == ""
}

// startUpdateCheck asks while the command does its work, where a check is due. Not with either output piped, or it would write over a pager.
func (a *app) startUpdateCheck() {
	if file := checkFile(); file != "" && a.wantsUpdateCheck() && tty.IsTerminal(os.Stdout) && tty.IsTerminal(os.Stderr) {
		a.askForUpdate(newReleaseSource(), file, time.Now(), runtime.GOOS, runtime.GOARCH)
	}
}

func (a *app) askForUpdate(src releaseSource, file string, now time.Time, goos, goarch string) {
	from := "v" + strings.TrimPrefix(version, "v")
	if !claimCheck(file, now, checkGap(a.cfg.update("frequency"), ghRelease{Tag: from}.isPre())) {
		return
	}
	rules := a.cfg.releaseRules()
	ctx, cancel := context.WithTimeout(a.probeContext(), checkWait)
	a.update = startAhead(func() updateNews {
		defer cancel()
		list, err := src.releases(ctx, assetName(goos, goarch))
		if err != nil {
			return updateNews{} // nobody asked just now, so it goes unsaid and is tried again later
		}
		_ = checkTimes{now, now}.write(file) // unwritten, the next run checks again
		tag, _ := pickRelease(list, from, rules)
		bare, _ := pickRelease(list, from, defaultRules)
		return updateNews{tag, tag == bare}
	})
}

// updateNews is the release a check found, if any. bare is whether 'upgrade' picks it with no settings to read, as under sudo, where the accounts file is root's.
type updateNews struct {
	tag  string
	bare bool
}

// tellUpdate goes last, so it can't scroll away, and on stderr, so it stays out of what a command prints.
func (a *app) tellUpdate() {
	if a.update == nil {
		return
	}
	news := a.update.wait()
	if news.tag == "" {
		return
	}
	writable := true
	if exe, err := installedProgram(); err == nil {
		writable = folderWritable(filepath.Dir(exe))
	}
	for _, l := range updateLines(news, runtime.GOOS, writable) {
		a.out.warn(l)
	}
}

func updateLines(news updateNews, goos string, writable bool) []string {
	tag := news.tag
	if news.bare {
		tag = ""
	}
	how := "To upgrade: "
	if goos == "windows" && !writable {
		how = "To upgrade, in a terminal opened as administrator: "
	}
	return []string{"Release " + news.tag + " of " + meName + " is out. This is v" + strings.TrimPrefix(version, "v") + ".", "  " + how + upgradeCommand(goos, writable, tag), ""}
}
