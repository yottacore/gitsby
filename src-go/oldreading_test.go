// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	shcl2 "github.com/jim-collier/shcl/source/go/v2"
	shcl "github.com/yottacore/shcl/source/go/v3"
)

// realReading2x is every value the real 2.x module reads from text, spelled as reading2x writes it.
func realReading2x(text string) []heldValue {
	doc := shcl2.Parse(text)
	var out []heldValue
	var walk func(at, prefix string)
	walk = func(at, prefix string) {
		for _, name := range dedupe(doc.Children(at)) {
			p := shcl2.QuoteSegment(name)
			if at != "" {
				p = at + "." + p
			}
			lines := doc.Lines(p)
			for i := range doc.Count(p) {
				inst := fmt.Sprintf("%s[#%d]", p, i)
				list, _ := doc.GetStringArray(inst)
				str, _ := doc.GetString(inst)
				held := prefix + name + "(" + strconv.Itoa(i) + ")"
				line := 0
				if i < len(lines) {
					line = lines[i]
				}
				out = append(out, heldValue{held, line, heldText(name, list, str)})
				walk(inst, held+".")
			}
		}
	}
	walk("", "")
	return sortedHeld(out)
}

// realReadingNow is every value the current module reads from text, walked by name and count. It isn't readingNow, and sameReading isn't readingsDiffer, so a fault in the conversion's own comparison can't pass its own check.
func realReadingNow(text string) []heldValue {
	doc, _ := shcl.ParseKeepLines(text, shcl.Standard)
	var out []heldValue
	var walk func(at, prefix string)
	walk = func(at, prefix string) {
		seen := map[string]bool{}
		for _, name := range doc.Children(at) {
			low := strings.ToLower(name)
			if seen[low] {
				continue
			}
			seen[low] = true
			p := shcl.QuoteSegment(name)
			if at != "" {
				p = at + "." + p
			}
			for i := range doc.Count(p) {
				inst := p + "(" + strconv.Itoa(i) + ")"
				list, _ := doc.GetStringArray(inst)
				str, _ := doc.GetString(inst)
				held := prefix + low + "(" + strconv.Itoa(i) + ")"
				out = append(out, heldValue{held, 0, heldText(low, list, str)})
				walk(inst, held+".")
			}
		}
	}
	walk("", "")
	return out
}

// sameReading is whether 2 readings hold the same values at the same paths, each one once, whatever lines they came from.
func sameReading(a, b []heldValue) bool {
	keys := func(h []heldValue) []string {
		out := make([]string, 0, len(h))
		for _, v := range h {
			out = append(out, v.path+"\x00"+v.value)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(keys(a), keys(b))
}

func sortedHeld(h []heldValue) []heldValue {
	h = slices.Clone(h)
	slices.SortFunc(h, func(a, b heldValue) int { return cmp.Compare(a.path, b.path) })
	return h
}

// The whole 2.x file reads back as 2.x read it after the conversion, or the file is kept as it was and the notice names a line. Each case is a review item's own input, where the line checks passed a file that read differently.
func TestOld2xWholeReading(t *testing.T) { // [dg530]
	for _, c := range []struct{ name, body string }{
		{"item 7, a comma in a name", "account: w\n\tname: Doe, Jane\n\temail: j@x\n"},
		{"item 8, star items with a quote", "account: w\n\tpathcontains:\n\t\t* dev/O'Brien#2\n\t\t* other\n"},
		{"item 8, a star item with a comma", "account: w\n\tpathcontains:\n\t\t* O'Brien, x\n\t\t* other\n"},
		{"item 20, a line of only a no-break space", "account: w\n\temail: e@x\n\u00a0\n\tpath: /srv/w\n"},
		{"item 20, a line of only a form feed", "account: w\n\temail: e@x\n\f\n\tpath: /srv/w\n"},
		{"item 21, a mark before line 1", utf8BOM + "account.w.name: O\"Brien#2\n"},
		{"plain", "# mine\naccount: w\n\tname: Ada\n\temail: a@x # me\n\tpathcontains:\n\t\t* dev\n\t\t* work\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := c.body + shcl2Footer
			cfg := writeConfig(t, body)
			if cfg.migration == nil {
				t.Fatal("not seen as 2.x")
			}
			if !cfg.migration.done {
				if readBack(t, cfg.file) != body || !strings.HasPrefix(cfg.migration.why, "line ") {
					t.Errorf("refused, but %+v, and the file:\n%s", cfg.migration, readBack(t, cfg.file))
				}
				t.Logf("refused: %s", cfg.migration.why)
				return
			}
			if bad := readingsDiffer(realReading2x(body), readingNow(readBack(t, cfg.file))); bad > 0 {
				t.Errorf("line %d reads differently after the conversion:\n%s", bad, readBack(t, cfg.file))
			}
			if !sameReading(realReading2x(body), realReadingNow(readBack(t, cfg.file))) {
				t.Errorf("reads differently after the conversion:\n%s", readBack(t, cfg.file))
			}
		})
	}
	if cfg := writeConfig(t, "# mine\naccount: w\n\tname: Ada\n\tpathcontains:\n\t\t* dev\n"+shcl2Footer); cfg.migration == nil || !cfg.migration.done {
		t.Errorf("a plain file wasn't converted: %+v", cfg.migration)
	}
}

// The line kinds of Code Review 20261203 items 7, 8, 20 and 21 convert, where they were kept: a list under a key read as one value goes in quotes as the one string 2.x read, a '* item' gets the quoting a value gets, a line of only Unicode spaces is written blank, and a mark before line 1 doesn't hide it from the line checks.
func TestOld2xLineKindsConvert(t *testing.T) { // [dg5h9]
	for _, c := range []struct {
		name, body string
		check      func(t *testing.T, cfg *config, file string)
	}{
		{"item 7, a comma in a name, email and key file", "account: w\n\tname: Doe,Jane\n\temail: j@x, k@y\n\ttokenfile: /k/a, b\n\tsshkey: ,/k/c\n", func(t *testing.T, cfg *config, _ string) {
			wantValue(t, cfg, "w", "name", "Doe, Jane")
			wantValue(t, cfg, "w", "email", "j@x, k@y")
			wantValue(t, cfg, "w", "tokenfile", "/k/a, b")
			wantValue(t, cfg, "w", "sshkey", "/k/c")
		}},
		{"item 7, quoted pieces", "account: w\n\tname: \"Doe Jr\", Jane # me\n", func(t *testing.T, cfg *config, _ string) {
			wantValue(t, cfg, "w", "name", `"Doe Jr", Jane`)
		}},
		{"item 8, star items with a quote, a hash and a comma", "account: w\n\tname: W\n\tpathcontains:\n\t\t* dev/O'Brien#2\n\t\t* O'Brien, x\n\t\t* other # c\n\t\t* a, b\n", func(t *testing.T, cfg *config, _ string) {
			var got []string
			for _, r := range cfg.segments {
				got = append(got, r.written)
			}
			if want := []string{"dev/O'Brien#2", "O'Brien, x", "other"}; !slices.Equal(got, want) {
				t.Errorf("folder rules %q, want %q", got, want)
			}
		}},
		{"item 20, lines of only Unicode spaces", driveFixture("account: w\r\n\temail: e@x\r\n \r\n\f\r\n　 \r\n\tpath: /srv/w\r\n"), func(t *testing.T, cfg *config, file string) {
			wantValue(t, cfg, "w", "email", "e@x")
			if len(cfg.paths) != 1 || cfg.paths[0].acct != "w" {
				t.Errorf("path rules %+v", cfg.paths)
			}
			if lines := strings.Split(readBack(t, file), "\n"); lines[2] != "\r" || lines[3] != "\r" || lines[4] != "\r" {
				t.Errorf("not written blank: %q", lines[:5])
			}
		}},
		{"a name with no colon and Unicode spaces after it", "account: w\r\n\tname\u00a0\r\n\tuser\u3000\f# c\r\n\temail: e@x\r\n", func(t *testing.T, cfg *config, file string) {
			wantValue(t, cfg, "w", "email", "e@x")
			if lines := strings.Split(readBack(t, file), "\n"); lines[1] != "\tname\r" || lines[2] != "\tuser  # c\r" {
				t.Errorf("not written as 2.x read it: %q", lines[:4])
			}
		}},
		{"item 21, a mark before line 1", utf8BOM + "account.w.name: O\"Brien#2\naccount.w.email: a@x\n", func(t *testing.T, cfg *config, file string) {
			wantValue(t, cfg, "w", "name", `O"Brien#2`)
			if !strings.HasPrefix(readBack(t, file), utf8BOM+"account.w.name: ") {
				t.Errorf("the mark or the line moved:\n%q", readBack(t, file))
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := c.body + shcl2Footer
			cfg := writeConfig(t, body)
			if cfg.migration == nil || !cfg.migration.done {
				t.Fatalf("not converted: %+v", cfg.migration)
			}
			if bad := readingsDiffer(realReading2x(body), readingNow(readBack(t, cfg.file))); bad > 0 {
				t.Errorf("line %d reads differently after the conversion:\n%s", bad, readBack(t, cfg.file))
			}
			if !sameReading(realReading2x(body), realReadingNow(readBack(t, cfg.file))) {
				t.Errorf("reads differently after the conversion:\n%s", readBack(t, cfg.file))
			}
			if cfg.migration.changed == 0 {
				t.Error("no line counted as re-spelled")
			}
			c.check(t, cfg, cfg.file)
		})
	}
	// A string 2.x read that no quote keeps, here one with a backslash, still keeps the file.
	body := "account: w\n\tname: a\\tb, c\n" + shcl2Footer
	if cfg := writeConfig(t, body); cfg.migration == nil || cfg.migration.done || cfg.migration.why != "line 2 reads one way in the old format and another in the new" || readBack(t, cfg.file) != body {
		t.Errorf("not kept: %+v", cfg.migration)
	}
}

// A 2.x file kept for a line the conversion can't follow, or can't keep, gets the Why and Fix for that kind of line, and doing what the Fix says converts it. Code Review 20261207 item 14.
func TestOld2xKeptFixFits(t *testing.T) { // [dgb3j]
	const differs, cant = "reads one way in the old format and another in the new", "is written in a way the conversion can't check"
	for _, c := range []struct{ body, why, fix, fixed string }{
		{"account: w\n\t\"email\": \"e@x\"\n", "line 2 " + cant, "Take the quotes off the name on line 2", "account: w\n\temail: \"e@x\"\n"},
		{"account: w\n\temail:\n\t\t* a@x\n\t\t* b@x\n", "line 2 " + differs, "Replace the * items under line 2 with one value on that line", "account: w\n\temail: a@x\n"},
		{"account: w\n\tname[x]: y\n", "line 2 " + cant, "Take the [ ] selector off the name on line 2", "account: w\n\tname: y\n"},
		{"account: w\n\tpath: [a, b]\n", "line 2 " + cant, "Take the brackets off the list on line 2", "account: w\n\tpath: a, b\n"},
		{"account: w\n\tname: ```\n\tx\n\t```\n", "line 2 " + cant, "Put the fenced value at line 2 on one line", "account: w\n\tname: x\n"},
		{"account: w\n\tpath:\n\t\t* a\n\tpath:\n\t\t* a\n", "line 4 " + cant, "Merge the block on line 4 into the earlier one with the same name and items", "account: w\n\tpath:\n\t\t* a\n"},
		{"account: w\n\tna\u00e9me: x\n", "line 2 was skipped by the old format, and the new one reads it differently", "Put a # at the start of line 2", "account: w\n#\tna\u00e9me: x\n"},
		{"account: w\n\tname: \"1\", x\n", "line 2 " + differs, "Put the value on line 2 in quotes", "account: w\n\tname: '\"1\", x'\n"},
		{"account: w\n\taccount.0.name: x\n", "line 2 " + differs, "Start each name on line 2 with a letter", "account: w\n\taccount.v0.name: x\n"},
		{"0\n", "line 1 " + differs, "Start each name on line 1 with a letter", "v0\n"},
		// 20261208: such a line converts now, as 2.x read it (2026120723364446), so it keeps no file and has no Fix.
		// {"account: w\n\tname\u00a0\n", "line 2 " + differs, "Take the spaces off the end of line 2", "account: w\n\tname\n"},
		{"account: w\n\temail:\u00a0\n\t\t* a@x\n\t\t* b@x\n", "line 2 " + differs, "Replace the * items under line 2 with one value on that line", "account: w\n\temail: a@x\n"},
		{"account: w\n\tpath:\n\t\t* /p\n\t\tname: x\n", "line 4 " + differs, "Check the indent of line 4 and of the lines above it", "account: w\n\tpath:\n\t\t* /p\n\tname: x\n"},
		{"account: w\n\t(\n\t\tname: x\n", "line 2 was skipped by the old format, and the new one reads it differently", "Put a # at the start of line 2", "account: w\n#\t(\n\tname: x\n"},
		// A second mark is a line 1 of its own to both readers, which 2.x skipped and the new format drops the lines under. 2026120819491081.
		{utf8BOM + utf8BOM + "\n A\n", "line 1 was skipped by the old format, and the new one reads it differently", "Put a # at the start of line 1", utf8BOM + "#" + utf8BOM + "\n A\n"},
		{utf8BOM + utf8BOM + "account: w\n\tname: n\n", "line 1 was skipped by the old format, and the new one reads it differently", "Put a # at the start of line 1", utf8BOM + "#" + utf8BOM + "account: w\n\tname: n\n"},
	} {
		body := c.body + shcl2Footer
		cfg := writeConfig(t, body)
		if cfg.migration == nil || cfg.migration.done || readBack(t, cfg.file) != body {
			t.Errorf("%q: not kept: %+v", c.body, cfg.migration)
			continue
		}
		if fix := c.fix + ", then run this again."; cfg.migration.why != c.why || cfg.migration.fix != fix {
			t.Errorf("%q:\nwhy %q\nfix %q\nwant\nwhy %q\nfix %q", c.body, cfg.migration.why, cfg.migration.fix, c.why, fix)
		}
		if after := writeConfig(t, c.fixed+shcl2Footer); after.migration == nil || !after.migration.done {
			t.Errorf("%q: still kept after the Fix: %+v", c.fixed, after.migration)
		}
	}
}

// A line the copy can't follow, after the line a 2.x file is kept for, leaves that line's Why and Fix as they are with a plain line there. Code Review 20261208 item 5.
func TestOld2xKeptFixLaterLine(t *testing.T) { // [dgc9k]
	heads := []struct{ body, fix string }{
		{"account: w\n\tname: it's a\"b#c \\x\n", "Put the value on line 2 in quotes, then run this again."},
		{"account: w\n\tna\u00e9me: x\n", "Put a # at the start of line 2, then run this again."},
	}
	laters := []string{"\t\"user\": u\n", "\tname[x]: y\n", "\tpath: [a, b]\n", "\temail: ```\n\tx\n\t```\n", "\tuser: \"1\", x\n", "\temail:\n\t\t* a@x\n\t\t* b@x\n", "\tpath:\n\t\t* a\n\tpath:\n\t\t* a\n"}
	for _, h := range heads {
		plain := writeConfig(t, h.body+"\tuser: u\n"+shcl2Footer)
		if plain.migration == nil || plain.migration.done || plain.migration.fix != h.fix {
			t.Errorf("%q with a plain line after it: %+v, want the Fix %q", h.body, plain.migration, h.fix)
			continue
		}
		for _, later := range laters {
			cfg := writeConfig(t, h.body+later+shcl2Footer)
			if cfg.migration == nil || cfg.migration.done || cfg.migration.why != plain.migration.why || cfg.migration.fix != plain.migration.fix {
				t.Errorf("%q then %q:\n%+v\nwant\nwhy %q\nfix %q", h.body, later, cfg.migration, plain.migration.why, plain.migration.fix)
			}
		}
	}
	// Under a line with no value of its own, a line the copy can't follow is the one to fix, not one to put a # on. The whole reading names that line first, so keptAt is called here with the line above.
	text := "account: w\n\tname\n\t\t\"q\": x\n" + shcl2Footer
	_, m, _ := convert2x(text)
	if k := keptAt(text, m.Text, 2); k.line != 3 || k.why != keepName {
		t.Errorf("under a line with no value, %+v", k)
	}
}

// A # on a line 2.x skipped gets a Fix that says when it changes what 2.x read, as when the line ended a block, and not when it doesn't. Code Review 20261208 enhancement 1.
func TestOld2xHashFixSaysWhatMoves(t *testing.T) { // [dgc9m]
	for _, c := range []struct {
		body, fix string
		moves     bool
	}{
		{"account: w\n\tname: n\n(\n\temail: e@x\n", "Put a # at the start of line 3, then run this again. Line 4 then reads differently, since the old format ended a block at line 3.", true},
		{"account: w\n\t(\n\t\tname: x\n", "Put a # at the start of line 2, then run this again.", false},
		{"account: w\n\tna\u00e9me: x\n\temail: e@x\n", "Put a # at the start of line 2, then run this again.", false},
	} {
		body := c.body + shcl2Footer
		cfg := writeConfig(t, body)
		if cfg.migration == nil || cfg.migration.done || cfg.migration.fix != c.fix {
			t.Errorf("%q:\n%+v\nwant the Fix %q", c.body, cfg.migration, c.fix)
			continue
		}
		var n int
		if _, err := fmt.Sscanf(c.fix, "Put a # at the start of line %d", &n); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(body, "\n")
		lines[n-1] = "#" + lines[n-1]
		hashed := strings.Join(lines, "\n")
		if moved := !sameReading(realReading2x(body), realReading2x(hashed)); moved != c.moves {
			t.Errorf("%q: 2.x reads it differently with the # %v, want %v", c.body, moved, c.moves)
		}
		if after := writeConfig(t, hashed); after.migration == nil || !after.migration.done {
			t.Errorf("%q: still kept after the Fix: %+v", c.body, after.migration)
		}
	}
	// The whole reading names a later line the copy can't follow first, so a check that names the skipped line itself is called here.
	text := "account: w\n\tname: n\n(\n\temail: e@x\n\t\"user\": u\n" + shcl2Footer
	_, m, _ := convert2x(text)
	if _, fix := keptAt(text, m.Text, 3).notes(); fix != "Put a # at the start of line 3, then run this again. Line 4 then reads differently, since the old format ended a block at line 3." {
		t.Errorf("with a quoted name after it, the Fix is %q", fix)
	}
	// A second mark is text on line 1 to 2.x, with or without the # there, so nothing moves.
	text = utf8BOM + utf8BOM + "account: w\n\tname: it's a\"b#c \\x\n\tq: x\n" + shcl2Footer
	_, m, _ = convert2x(text)
	if k := keptAt(text, m.Text, 2); k.line != 1 || k.why != keepSkipped || k.moves != 0 {
		t.Errorf("with a second mark, %+v", k)
	}
}

// Where the copy can't follow a line of the file with the # or without it, the 2 readings are held to the same lines, and a line up to the # that it can't follow leaves nothing to compare. Each case stops one way of breaking moved2x's re-read loop: stopping after the first read, or comparing past a line it can't follow. Code Review 20261209 enhancement 1.
func TestOld2xHashFixReadsOverSameLines(t *testing.T) { // [dgejf]
	for _, c := range []struct {
		body, fix string
		cant      int // the line of the file with the # the copy can't follow
	}{
		// With the #, the path on line 5 is a second one under the account, made equal to the first by its item, which the copy can't follow. Lines 1 to 4 read the same, so nothing is said.
		{"account: w\n\tpath:\n\t\t* a\n(\n\tpath:\n\t\t* a\n\tuser: u\n", "Put a # at the start of line 4, then run this again.", 5},
		// As above, but line 5 moves under the account first.
		{"account: w\n\tpath:\n\t\t* a\n(\n\temail: e@x\n\tpath:\n\t\t* a\n", "Put a # at the start of line 4, then run this again. Line 5 then reads differently, since the old format ended a block at line 4.", 6},
		// With the #, the items on lines 4 and 5 are line 2's, one in quotes it doesn't need, which the copy can't follow.
		{"account: w\n\tname\n(\n\t\t* 'a'\n\t\t* b\n\tuser: u\n", "Put a # at the start of line 3, then run this again.", 2},
	} {
		body := c.body + shcl2Footer
		cfg := writeConfig(t, body)
		if cfg.migration == nil || cfg.migration.done || cfg.migration.fix != c.fix {
			t.Errorf("%q:\n%+v\nwant the Fix %q", c.body, cfg.migration, c.fix)
			continue
		}
		var n, moved int
		if _, err := fmt.Sscanf(c.fix, "Put a # at the start of line %d", &n); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(body, "\n")
		lines[n-1] = "#" + lines[n-1]
		hashed := strings.Join(lines, "\n")
		// The case stays one the loop has to cut.
		if _, cant := reading2x(body); cant != 0 {
			t.Errorf("%q: the copy can't follow line %d", c.body, cant)
		}
		if _, cant := reading2x(hashed); cant != c.cant {
			t.Errorf("%q with the #: the copy can't follow line %d, want %d", c.body, cant, c.cant)
		}
		// A line the Fix names reads differently in the real module too.
		if _, err := fmt.Sscanf(c.fix[strings.Index(c.fix, ".")+1:], " Line %d then reads differently", &moved); err == nil {
			if slices.Equal(pathsAt(realReading2x(body), moved), pathsAt(realReading2x(hashed), moved)) {
				t.Errorf("%q: 2.x reads line %d the same with the #", c.body, moved)
			}
		}
	}
}

// The copy of 2.x's reader reads each kind of line the way the real module does, or names the line as one it can't follow.
func TestOld2xReadingCopy(t *testing.T) { // [dg531]
	for _, c := range []struct {
		body string
		cant int
	}{
		{"account: w\n\tname: Ada\n\temail: a@x # me\n", 0},
		{"account: w\n\tname: a, b\n\tuser: 'q, r'\n\thost: \"x\\\"\n", 0},
		{"account: w\n\tpathcontains:\n\t\t* a\n\t\t* 'b c'\n\t\t* x, y\n\t\t*z\n", 0},
		{"account: w\n\tname: x\n\t\t* stray\n", 0},
		{"account: w\n\tname: x\naccount: w\n\temail: y\n", 0},
		{"account: w\n\temail: e\n\u00a0\n\tpath: /p\n\u3000x: 1\n", 0},
		{utf8BOM + "account.w.name: O\"Brien#2\n\tuser: u\n", 0},
		{"account: w\n  name: two\n\temail: bad indent\n", 0},
		{"a:\n\tb\n\tc :\n\td . e: f\nname: \x87\xff\n", 0},
		{"account: w\r\n\tname: crlf \r\n", 0},
		{"account: w\n\tname: ```\n", 2},
		{"account: w\n```\nx\n```\n", 2},
		{"account: w\n\tname[x]: y\n", 2},
		{"account: w\n\tname: [a, b]\n", 2},
		{"account: w\n\t'quoted': y\n", 2},
		{"k:\n\t* a\nk:\n\t* a\n", 3},
	} {
		body := c.body + shcl2Footer
		got, cant := reading2x(body)
		if cant != c.cant {
			t.Errorf("%q: can't read line %d, want %d", c.body, cant, c.cant)
			continue
		}
		if cant == 0 && !slices.Equal(sortedHeld(got), realReading2x(body)) {
			t.Errorf("%q:\ncopy %+v\nreal %+v", c.body, sortedHeld(got), realReading2x(body))
		}
	}
}

// A v2.1.0 file with a value the conversion would read differently, here a byte that isn't UTF-8, is kept flat and read as it is. The notice names the line, and an edit refuses with a Fix that names it too.
func TestFlatKeptWhenAValueReadsDifferently(t *testing.T) { // [dg52z]
	body := "account.w.name = Jos\xe9\naccount.w.email = j@x\naccount.w.path = /srv/w\n"
	file := filepath.Join(t.TempDir(), "config.shcl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	p := newPrinter()
	p.out, p.err = &bytes.Buffer{}, &stderr
	a := newApp(p)
	a.opt.configFile, a.opt.configGiven, a.opt.quiet = file, true, true
	if err := a.resolveAccount(filepath.Dir(file), ""); err != nil {
		t.Fatal(err)
	}
	wantValue(t, a.cfg, "w", "name", "Jos\xe9")
	if !a.cfg.flat || a.cfg.migration == nil || a.cfg.migration.done {
		t.Errorf("flat %v, %+v", a.cfg.flat, a.cfg.migration)
	}
	if names := dirEntries(t, filepath.Dir(file)); len(names) != 1 || readBack(t, file) != body {
		t.Errorf("file touched: %v", names)
	}
	for _, want := range []string{"flat 'key = value' layout of v2.1.0 and couldn't be converted", "This run read it in that format.", "Why:  line 1 reads one way", "Fix:  Retype the value on line 1"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("notice is missing %q: %q", want, stderr.String())
		}
	}
	a.cmd = command{name: "account-set", arg: "w", arg2: "user", arg3: "u", mutating: true}
	if err := a.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "Retype the value on line 1") {
		t.Errorf("set: %v", err)
	}
	if readBack(t, file) != body {
		t.Error("set wrote the file")
	}
	// A file with a line v2.1.0 couldn't read isn't converted on load, so the edit's own rewrite is held to the same rule.
	partly := "account.w.name = Jos\xe9\naccount.w.email = j@x\nnot a setting\n"
	if err := os.WriteFile(file, []byte(partly), 0o600); err != nil {
		t.Fatal(err)
	}
	b := newApp(p)
	b.opt.configFile, b.opt.configGiven, b.opt.quiet = file, true, true
	if err := b.resolveAccount(filepath.Dir(file), ""); err != nil {
		t.Fatal(err)
	}
	b.cmd = command{name: "account-set", arg: "w", arg2: "user", arg3: "u", mutating: true}
	if err := b.cmdAccountSet(); err == nil || !strings.Contains(err.Error(), "Retype the value on line 1") {
		t.Errorf("set on a partly flat file: %v", err)
	}
	if readBack(t, file) != partly {
		t.Errorf("set wrote the partly flat file:\n%s", readBack(t, file))
	}
}

// Whole 2.x files, line kinds and all. The copy of 2.x's reader reads what the real module reads wherever it can follow the file, and a converted file reads every value as 2.x read it; otherwise the file is kept as it was and a line is named.
func FuzzOld2xWholeFile(f *testing.F) { // [dg532]
	for _, seed := range []string{
		"# mine\naccount: w\n\tname: Ada\n\temail: a@x # me\n\tpathcontains: dev, O'Brien's, work\n\tpath: /srv/w\n",
		"account: w\n\tname: Doe, Jane\n\tpathcontains:\n\t\t* dev/O'Brien#2\n\t\t* O'Brien, x\n\t\t* other\n",
		"account: w\n\temail: e@x\n\u00a0\n\tpath: /srv/w\n\f\n\u3000\naccount: v\n\tname: V\n",
		utf8BOM + "account.w.name: O\"Brien#2\naccount.w.email: x\\\f\n",
		"account: w\r\n\tname: a\\ , b\r\n\tuser: \x87\r\n\tsshkey: 'C:\\k'\r\n",
		"protocol: ssh\naccount: w\n  name: spaces\n  host: \"h\"#c\naccount: w\n  user: again\n",
		"account: w\n\tpathcontains:\n\t\t*x\n\t\t* \n\t\t* \"a, b\"\n\tname: ,x\"00,0000\n",
		"account: w\n\tna\u00e9me: x\n\temail:\n\t\t* a@x\n\t\t* b@x\n\t\"user\": \"u\"\n",
		utf8BOM + utf8BOM + "\n A",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		text := body + "\n" + shcl2Footer
		was := realReading2x(text)
		if got, cant := reading2x(text); cant == 0 && !slices.Equal(sortedHeld(got), was) {
			t.Fatalf("2.x read\n%+v\nand the copy reads\n%+v\nfrom\n%q", was, sortedHeld(got), text)
		}
		cfg := writeConfig(t, text)
		if cfg.migration == nil || cfg.migration.kind != oldMajor {
			return
		}
		if !cfg.migration.done {
			if readBack(t, cfg.file) != text || !strings.HasPrefix(cfg.migration.why, "line ") {
				t.Errorf("refused, but %+v, and the file:\n%s", cfg.migration, readBack(t, cfg.file))
			}
			// Quotes go only on a value written on the line named. Code Review 20261207 item 14.
			var n int
			if _, err := fmt.Sscanf(cfg.migration.fix, "Put the value on line %d in quotes", &n); err == nil {
				if _, _, own := onLine2x(text, n); own == "" {
					t.Errorf("line %d of\n%q\nhas no value to put in quotes", n, text)
				}
			}
			// A # says so when it changes what 2.x read. Code Review 20261208 enhancement 1.
			if _, err := fmt.Sscanf(cfg.migration.fix, "Put a # at the start of line %d", &n); err == nil {
				rest := strings.TrimPrefix(text, utf8BOM)
				lines := strings.Split(rest, "\n")
				lines[n-1] = "#" + lines[n-1]
				hashed := text[:len(text)-len(rest)] + strings.Join(lines, "\n")
				_, cant := reading2x(text)
				_, cantHashed := reading2x(hashed)
				if says, moved := strings.Contains(cfg.migration.fix, "reads differently"), !sameReading(was, realReading2x(hashed)); cant == 0 && cantHashed == 0 && says != moved {
					t.Errorf("%q\nwith a # on line %d, 2.x reads it differently %v, and the Fix is %q", text, n, moved, cfg.migration.fix)
				}
			}
			// A line the copy can't follow, after the file, leaves the Fix for a line it names as it was. Code Review 20261208 item 5.
			tail := []string{"\"q\": x", "q[x]: y", "q: [a, b]"}[len(body)%3]
			if later := writeConfig(t, body+"\n"+tail+"\n"+shcl2Footer); later.migration != nil && !later.migration.done && later.migration.why == cfg.migration.why && later.migration.fix != cfg.migration.fix {
				t.Errorf("%q\nhas the Fix %q, and with %q after it %q", text, cfg.migration.fix, tail, later.migration.fix)
			}
			return
		}
		if bad := readingsDiffer(was, readingNow(readBack(t, cfg.file))); bad > 0 {
			t.Errorf("line %d of\n%q\nreads differently after the conversion:\n%q", bad, text, readBack(t, cfg.file))
		}
		if now := realReadingNow(readBack(t, cfg.file)); !sameReading(was, now) {
			t.Errorf("%q\nreads\n%+v\nafter the conversion, where 2.x read\n%+v\n%q", text, sortedHeld(now), was, readBack(t, cfg.file))
		}
	})
}

// Whole v2.1.0 files. A converted one reads, on the next run, what v2.1.0's own reader made of it; otherwise it is kept flat and read as it is.
func FuzzOldFlatWholeFile(f *testing.F) { // [dg533]
	for _, seed := range []string{
		"# mine\nprotocol = ssh\naccount.w.name = O'Brien # x\naccount.w.email = \"C:\\new\"\naccount.w.path = /srv/w\naccount.w.pathcontains = dev\n",
		"account.w.name = Jos\xe9\naccount.w.email = j@x\n",
		"account.w.name = a\naccount.v.name = b\naccount.w.name = c\naccount.w.user = 'u' # c\n",
		"account.w.name = \"#\"\naccount.w.host = h#x\naccount.w.sshkey = ~/.ssh/k\n",
		"account.work.path = /a\naccount.work.path = /b\naccount.v.pathcontains = x\n",
		"account.w.name = Ann#2\t# x\naccount.w.pathcontains = a#b\n",
		"account.w.name = # #\naccount.w.email = #a #b\naccount.w.path = /p\v#x\n",
		"\faccount.w.sshkey\v=\f/k\f\naccount.w.name = n\f# note\n\v# c\naccount.w.pathcontains = a\vb\v\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		if !isFlatConfig(body) || !wholeFlat(strings.TrimPrefix(body, utf8BOM)) {
			return
		}
		was := &config{values: map[string]string{}}
		was.loadFlat(strings.TrimPrefix(body, utf8BOM))
		// v2.1.0's bash build read a mark as part of line 1's key, so it is given the file without one, as the load is. The load is held to it whether the file converts or not.
		var want *config
		if !v210Split(body) {
			if old, ok := v210Reading(t, strings.TrimPrefix(body, utf8BOM)); ok {
				want = v210Model(old, was)
				if !maps.Equal(want.values, was.values) || !slices.Equal(want.paths, was.paths) || !slices.Equal(want.segments, was.segments) {
					t.Errorf("v2.1.0 read\n%+v %v %v\nfrom %q, and the load reads\n%+v %v %v", want.values, want.paths, want.segments, body, was.values, was.paths, was.segments)
				}
			}
		}
		cfg := writeConfig(t, body)
		if cfg.migration == nil || !cfg.migration.done {
			if !cfg.flat || readBack(t, cfg.file) != body {
				t.Errorf("not converted, but flat %v, %+v", cfg.flat, cfg.migration)
			}
			return
		}
		now := writeConfig(t, readBack(t, cfg.file))
		// The load's own flat reading is the one the conversion is checked against, so this half only shows the check ran. The v2.1.0 half below is what can catch a wrong conversion.
		if !maps.Equal(was.values, now.values) || !slices.Equal(was.paths, now.paths) || !slices.Equal(was.segments, now.segments) {
			t.Errorf("the load read\n%+v %v %v\nfrom %q, and the converted file reads\n%+v %v %v\n%q", was.values, was.paths, was.segments, body, now.values, now.paths, now.segments, readBack(t, cfg.file))
		}
		if want == nil {
			return
		}
		if !maps.Equal(want.values, now.values) || !slices.Equal(want.paths, now.paths) || !slices.Equal(want.segments, now.segments) {
			t.Errorf("v2.1.0 read\n%+v %v %v\nfrom %q, and the converted file reads\n%+v %v %v\n%q", want.values, want.paths, want.segments, body, now.values, now.paths, now.segments, readBack(t, cfg.file))
		}
	})
}

// flatRead210 is what v2.1.0's fpLoadConfig kept from a flat file: each value by its lower-case key, and each folder rule, as typed, with its account.
type flatRead210 struct {
	values              map[string]string
	paths, pathsContain [][2]string
}

var v210Script = sync.OnceValues(func() (string, string) {
	if runtime.GOOS == "windows" {
		return "", "the bash on PATH here may be WSL's, which reads another file system"
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		return "", "no bash"
	}
	out, err := exec.Command(bash, "-c", "echo ${BASH_VERSINFO[0]}").Output()
	if major, _ := strconv.Atoi(strings.TrimSpace(string(out))); err != nil || major < 4 {
		return "", "no bash 4 or later, which v2.1.0 needs"
	}
	src, err := os.ReadFile(filepath.Join("..", "legacy", "bin", "gitsby"))
	if err != nil {
		return "", "no legacy/bin/gitsby"
	}
	from := strings.Index(string(src), "\nfpLoadConfig(){\n")
	if from < 0 {
		return "", "legacy/bin/gitsby has no fpLoadConfig"
	}
	body, _, found := strings.Cut(string(src[from+1:]), "\n:;}\n")
	if !found {
		return "", "legacy/bin/gitsby's fpLoadConfig has no end"
	}
	// The canon functions are left out, so each folder rule comes back as typed and the load's own canon applies to both sides.
	return bash + "\x00" + `declare -A gitsbyConfig=(); gitsbyConfigPaths=(); gitsbyConfigSegments=(); gitsbyConfigUnknown=(); gitsbyConfigLoaded=0
fpConfigFile(){ printf '%s\n' "${1:-${cfgFile}}"; }
fpCanonPath(){ printf '%s' "${1:-}"; }
fpCanonSegment(){ printf '%s' "${1:-}"; }
` + body + "\n:;}\n" + `cfgFile="$1"; fpLoadConfig
for k in "${!gitsbyConfig[@]}"; do printf 'v\0%s\0%s\0' "${k}" "${gitsbyConfig[${k}]}"; done
for e in "${gitsbyConfigPaths[@]}"; do printf 'p\0%s\0' "${e}"; done
for e in "${gitsbyConfigSegments[@]}"; do printf 's\0%s\0' "${e}"; done
`, ""
})

// v210Reading runs v2.1.0's own reader, fpLoadConfig in legacy/bin/gitsby, over text. ok is false where it can't run here: no bash 4, no legacy/, or Windows.
func v210Reading(t *testing.T, text string) (flatRead210, bool) {
	t.Helper()
	script, why := v210Script()
	if script == "" {
		t.Logf("v2.1.0's reader isn't compared: %s", why)
		return flatRead210{}, false
	}
	bash, script, _ := strings.Cut(script, "\x00")
	file := filepath.Join(t.TempDir(), "flat.shcl")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	// The C locale, so a space and a case fold are ASCII ones and the reading doesn't move with the box's locale.
	cmd := exec.Command(bash, "--norc", "--noprofile", "-c", script, "_", file)
	cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH")}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("v2.1.0's reader: %v", err)
	}
	r := flatRead210{values: map[string]string{}}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i++ {
		switch fields[i] {
		case "v":
			r.values[fields[i+1]] = fields[i+2]
			i += 2
		case "p", "s":
			value, acct, _ := cutLast(fields[i+1], "\t")
			if fields[i] == "p" {
				r.paths = append(r.paths, [2]string{acct, value})
			} else {
				r.pathsContain = append(r.pathsContain, [2]string{acct, value})
			}
			i++
		default:
			t.Fatalf("v2.1.0's reader wrote %q", out)
		}
	}
	return r, true
}

// v210Split is a file this fuzz can't hold to v2.1.0. Its 2 builds read a stray CR (bash a space, PowerShell a line end), a NUL byte (bash drops it) and a key outside ASCII (case folded by locale or by invariant culture) differently.
func v210Split(text string) bool {
	text = strings.ReplaceAll(strings.TrimSuffix(text, "\r"), "\r\n", "\n")
	if strings.ContainsAny(text, "\r\x00") {
		return true
	}
	for _, line := range flatLines(text) {
		if line.setting && strings.ContainsFunc(line.key, func(r rune) bool { return r >= utf8.RuneSelf }) {
			return true
		}
	}
	return false
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// v210Model is what the load makes of v2.1.0's reading, through the same rules a flat file's values go through. host and user came after v2.1.0, which ignored them, so those two are the load's flat reading.
func v210Model(r flatRead210, flat *config) *config {
	c := &config{values: map[string]string{}}
	for key, value := range r.values {
		if key == "protocol" {
			c.values[key] = c.protocolValue(key, value)
			continue
		}
		acct, field, _ := splitAccountKey(key)
		c.absorb(acct, field, value, key)
	}
	for _, p := range r.paths {
		c.absorb(p[0], "path", p[1], "account."+p[0]+".path")
	}
	for _, p := range r.pathsContain {
		c.absorb(p[0], "pathcontains", p[1], "account."+p[0]+".pathcontains")
	}
	for key, value := range flat.values {
		if _, field, ok := splitAccountKey(key); ok && (field == "host" || field == "user") {
			c.values[key] = value
		}
	}
	return c
}
