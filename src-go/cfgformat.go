// An accounts file written under an older SHCL format. A new format major changes
// what some lines mean, so such a file is kept aside under a dated name and a new
// one written in its place, converted by the module. Done once, on the first run
// that reads it.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	shcl "github.com/yottacore/shcl/source/go/v3"
)

// The second line of the banner shcl 2.x put under a file it generated. 3.0's
// starts '##', and comes with a Format line, which is asked first anyway.
const shcl2Banner = "# This config file format is SHCL."

// oldPinCutover is when the installed build moved to shcl v3.0.0-beta1. The earlier
// module wrote the same Format line, so a file is told by its mtime. Backlog
// 2026110710480989.
var oldPinCutover = time.Date(2026, 11, 7, 3, 37, 0, 0, time.UTC)

// oldPinStart is the commit time of the first module ca0e55c pinned, so no build on
// it wrote anything earlier. A file older than that, or with no real time, as a Nix
// store gives, isn't from it.
var oldPinStart = time.Date(2026, 9, 24, 19, 49, 10, 0, time.UTC)

// fromOldPin is whether a Format 3 file last written at mtime could be the earlier
// module's.
func fromOldPin(mtime time.Time) bool {
	return !mtime.Before(oldPinStart) && mtime.Before(oldPinCutover)
}

// oldKind is which older layout a file was in.
type oldKind int

const (
	oldMajor  oldKind = iota // an older SHCL format major, the one in from
	oldFlat                  // v2.1.0's flat 'key = value' layout
	oldPinned                // Format 3 from the earlier module, escapes and all
)

// formatMigration is what the load did with a file in an older format.
type formatMigration struct {
	kind     oldKind
	from     int    // the format major, for oldMajor
	backup   string // where the file as it was went; empty when nothing was written
	changed  int    // lines re-spelled so they mean what they did
	lost     int    // lines that set something under the old rules and set nothing now
	why      string // why the file couldn't be replaced, when it couldn't
	fix      string // what to do about it, when running again won't
	readNew  bool   // not done, and read by the new format's rules, unlike the old's
	done     bool   // the converted text is what the file has now
	reported bool
}

// oldFormat is the earlier format major a file was written in, or 0 for the current one.
// With no Format line or 2.x banner it's current, since a hand-typed one follows the
// docs.
func oldFormat(text string) int {
	if v, ok := shcl.FormatVersion(text); ok {
		if v >= shcl.FormatMajor {
			return 0
		}
		return v
	}
	for _, line := range splitLines(text) {
		if strings.TrimRight(line, " \t") == shcl2Banner {
			return 2
		}
	}
	return 0
}

// migrateText converts an old file through the module. The 2.x banner, where it
// is there whole, is swapped for the current one, which names the format; a file
// without it gets the module's own Format line at the end.
func migrateText(text string) (string, shcl.Migration) {
	lines := splitLines(text)
	start, end := oldBannerAt(lines)
	if start < 0 {
		m := shcl.Migrate(text, true)
		return m.Text, m
	}
	m := shcl.MigrateUnstamped(text, true)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	out := splitLines(m.Text)
	banner := strings.Split(strings.TrimSuffix(shcl.GenBanner, "\n"), "\n")
	out = append(out[:start], append(banner, out[end+1:]...)...)
	return strings.Join(out, eol), m
}

// convert2x is migrateText for a 2.x file, checked against how 2.x read it. A byte
// that isn't UTF-8 is spelled the way 2.x read it, and a value the module would cut
// or split is put in quotes first. kept is the first line that still reads
// differently, which keeps the file as it is, and why; a zero line when none does.
func convert2x(text string) (converted string, m shcl.Migration, kept kept2x) {
	// 2.x took the mark off before line 1, and the line checks would read it as part of the key. It goes back on after, as the module keeps it.
	bom := ""
	if strings.HasPrefix(text, utf8BOM) {
		bom, text = utf8BOM, text[len(utf8BOM):]
	}
	defer func() { converted, m.Text = bom+converted, bom+m.Text }()
	trimmed, bad := trim2xEdges(broken2xBytes(text))
	quoted, unquotable := quote2xRuns(trimmed)
	if bad == 0 || (unquotable != 0 && unquotable < bad) {
		bad = unquotable
	}
	converted, m = migrateText(quoted)
	if bad == 0 {
		bad = readings2xDiffer(text, m.Text)
	}
	// Last, the whole file: every value, list items and the first line included. The module's text keeps the old line numbers; only the banner's comment lines differ from what is written. Both are read with the mark back on, as written, since each reader takes off one and a second one stays on line 1.
	if bad == 0 {
		bad = wholeReading2xDiffers(bom+text, bom+m.Text)
	}
	if bad == 0 {
		return converted, m, kept2x{}
	}
	return converted, m, keptAt(bom+text, bom+m.Text, bad)
}

// scan2x is where 2.x found stop in s: outside a quoted run and not after a
// backslash, or -1. A quote anywhere opens a run, even mid-value as in O"Brien#2,
// and it ends at the same quote or the end of the line. splitComment and
// splitUnquotedCommas in shcl 2.x, which is frozen, so this can't drift from it;
// FuzzOld2xHandTyped holds it to the real module.
func scan2x(s string, stop byte) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == stop:
			return i
		}
	}
	return -1
}

// line2x is one line as 2.x split it: the value's text, trimmed as 2.x did (any Unicode space), and where the
// comment starts, or -1. ok is false for a line binding nothing. tok holds the
// module's own 2.x reading of the line, for its separator.
func line2x(body string, tok *shcl.Tokens) (value string, region [2]int, hash int, ok bool) {
	if body == "" || body[0] == '#' {
		return "", region, -1, false
	}
	// A '* item' is a value with no key, and the module reads it as one.
	if star2x(body) {
		shcl.TokenizeValue(body, 1, shcl.RulesV2, tok)
		hash = scan2x(body, '#')
		region = [2]int{1, len(body)}
		if hash >= 0 {
			region[1] = hash
		}
		return strings.TrimSpace(body[region[0]:region[1]]), region, hash, true
	}
	shcl.Tokenize(body, ':', false, shcl.RulesV2, tok)
	hash = scan2x(body, '#')
	if tok.Sep < 0 || (hash >= 0 && hash < tok.Sep) {
		return "", region, hash, false
	}
	region = [2]int{tok.Sep + 1, len(body)}
	if hash >= 0 {
		region[1] = hash
	}
	return strings.TrimSpace(body[region[0]:region[1]]), region, hash, true
}

// star2x is a 2.x list item line: a '*' and a space or tab.
func star2x(body string) bool {
	return len(body) > 1 && body[0] == '*' && (body[1] == ' ' || body[1] == '\t')
}

// key2x is the last name of the key line line2x took apart into tok, lower case as 2.x matched it; empty for an item, or a quoted name the 2.x reading here doesn't follow.
func key2x(body string, tok *shcl.Tokens) string {
	if star2x(body) || len(tok.Segments) == 0 {
		return ""
	}
	name := tok.Segments[len(tok.Segments)-1].Name
	if name.Quote != shcl.QuoteNone {
		return ""
	}
	return asciiLower(body[name.Start:name.End])
}

// broken2xBytes spells each byte of a value that isn't UTF-8 as U+FFFD. 2.x did that to the rest of a line when it read it, and v3 keeps the byte. A comment keeps its bytes, since nothing reads it and readings2xDiffer compares it with the file as it was.
func broken2xBytes(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	var tok shcl.Tokens
	return respell2x(text, func(_ int, body string) string {
		_, region, _, ok := line2x(body, &tok)
		// 2.x kept an item's bytes as they were.
		if !ok || star2x(body) {
			return body
		}
		return body[:region[0]] + fffd2x(body[region[0]:region[1]]) + body[region[1]:]
	})
}

// respell2x is text with the body of each line, less its indent and any '\r' at the end, put through spell. A body spelled as nothing takes its indent along.
func respell2x(text string, spell func(n int, body string) string) string {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		body := strings.TrimLeft(line, " \t")
		spelled := spell(i+1, body)
		if spelled == body {
			continue
		}
		if spelled != "" {
			spelled = line[:len(line)-len(body)] + spelled
		}
		lines[i] = spelled + raw[len(line):]
	}
	return strings.Join(lines, "\n")
}

// fffd2x is s with each byte that isn't UTF-8 as U+FFFD, one per byte, as 2.x read them. strings.ToValidUTF8 makes one per run.
func fffd2x(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
	}
	return b.String()
}

// trim2xEdges spells each Unicode space at the edges of a value piece as a plain space, since 2.x trimmed them all and the module trims only space and tab once a backslash takes the byte after it, so `\` and a form feed read as both. bad is the first line with a list piece ending in a lone backslash before a gap, which the module reads with the gap and no spelling keeps apart from the comma; 0 when none does.
func trim2xEdges(text string) (string, int) {
	bad := 0
	var tok shcl.Tokens
	trimmed := respell2x(text, func(n int, body string) string {
		// 2.x read a line of only spaces, a no-break one or a form feed too, as blank, where the new format reads text and ends the block.
		if strings.TrimSpace(body) == "" {
			return ""
		}
		value, region, _, ok := line2x(body, &tok)
		if !ok {
			return bareTail2x(body)
		}
		// An item with a bare comma read as nothing in 2.x.
		if star2x(body) && scan2x(value, ',') >= 0 {
			return body
		}
		// 2.x trimmed each piece of a list on its own.
		pieces := splitCommas2x(body[region[0]:region[1]])
		for i, piece := range pieces {
			if core := strings.TrimRightFunc(piece, unicode.IsSpace); bad == 0 && i < len(pieces)-1 && len(core) < len(piece) && (len(core)-len(strings.TrimRight(core, "\\")))%2 == 1 {
				bad = n
			}
			pieces[i] = edges2x(piece)
		}
		return body[:region[0]] + strings.Join(pieces, ",") + body[region[1]:]
	})
	return trimmed, bad
}

// bareTail2x is a line with no value, such as a name with no colon, less the Unicode spaces after it, which 2.x trimmed and the new format keeps in the name. Before a '#' they become plain ones, so the gap stays; space and tab alone are left as they were.
func bareTail2x(body string) string {
	if body == "" || body[0] == '#' {
		return body
	}
	end := scan2x(body, '#')
	if end < 0 {
		end = len(body)
	}
	name := strings.TrimRightFunc(body[:end], unicode.IsSpace)
	tail := body[len(name):end]
	if strings.Trim(tail, " \t") == "" {
		return body
	}
	if end == len(body) {
		return name
	}
	return name + edges2x(tail) + body[end:]
}

// edges2x is piece with each space 2.x trimmed from its edges made a plain one; a space keeps the gap before a '#' or the value.
func edges2x(piece string) string {
	plain := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == '\t' {
				return r
			}
			return ' '
		}, s)
	}
	core := strings.TrimLeftFunc(piece, unicode.IsSpace)
	lead := piece[:len(piece)-len(core)]
	trimmed := strings.TrimRightFunc(core, unicode.IsSpace)
	return plain(lead) + trimmed + plain(core[len(trimmed):])
}

// quote2xRuns puts in quotes each value the module would end at a '#', or split at a ',', that 2.x read as text, since a quote before it opened a run. Upstream, shcl's 2.x reading doesn't run a quote mid-value to its end. Quotes holding no backslash read the same in 2.x, and the module carries them over. A '* item' is held to the same, and so is a list under a key gitsby reads as one value, which goes in quotes as the one string 2.x read. bad is the first such line no quote fits: a list, or text holding a backslash or both quotes.
func quote2xRuns(text string) (string, int) {
	bad := 0
	var tok shcl.Tokens
	quoted := respell2x(text, func(n int, body string) string {
		value, region, hash, ok := line2x(body, &tok)
		pieces := len(splitCommas2x(value))
		// An empty item, or one with a bare comma, read as nothing in 2.x.
		if !ok || (star2x(body) && (value == "" || pieces > 1)) {
			return body
		}
		// 2.x read a list under a key gitsby takes as one value as one string, in the list's own spelling, so that string goes in quotes whole.
		whole := false
		if name := key2x(body, &tok); pieces > 1 && name != "" && oneValued(name) {
			if s, fine := string2x(cell2x(value)); fine {
				value, whole = s, true
			}
		}
		// The module reads it as 2.x did. A list it splits at a comma 2.x read inside a quoted run, as in x, O"Brien, c, falls through to be refused.
		if !whole && hash == tok.Comment && (len(tok.Elements) <= 1 || pieces == len(tok.Elements)) {
			return body
		}
		q := ""
		switch {
		case !whole && (value == "" || pieces > 1), strings.Contains(value, "\\"):
		case !strings.Contains(value, "'"):
			q = "'"
		case !strings.Contains(value, `"`):
			q = `"`
		}
		if q == "" {
			if bad == 0 {
				bad = n
			}
			return body
		}
		was := body[region[0]:region[1]]
		lead := was[:len(was)-len(strings.TrimLeft(was, " \t"))]
		gap := was[len(strings.TrimRight(was, " \t")):]
		return body[:region[0]] + lead + q + value + q + gap + body[region[1]:]
	})
	return quoted, bad
}

// readings2xDiffer is the first line v3 reads apart from how 2.x read the line
// before: its comment starts elsewhere, or one is a list and the other isn't. 0
// when none is. The module keeps one line for one line, so after is its text
// before any banner is swapped in.
func readings2xDiffer(before, after string) int {
	was, now := splitLines(before), splitLines(after)
	var old, cur shcl.Tokens
	for i := range was {
		if i >= len(now) {
			break
		}
		body := strings.TrimLeft(now[i], " \t")
		if body == "" || body[0] == '#' {
			continue
		}
		oldBody := strings.TrimLeft(was[i], " \t")
		value, _, hash, ok := line2x(oldBody, &old)
		list := scan2x(value, ',') >= 0
		switch {
		case star2x(oldBody):
			// An empty item, or one with a bare comma, read as nothing in 2.x, and the whole reading has the last word on it.
			if list || value == "" || len(body) < 2 || body[0] != '-' {
				continue
			}
			shcl.TokenizeValue(body, 1, shcl.RulesCurrent, &cur)
		default:
			shcl.Tokenize(body, ':', false, shcl.RulesCurrent, &cur)
			if cur.Sep < 0 {
				continue
			}
			// One string in 2.x, so its new spelling is held to it by the whole reading, not by being a list.
			if name := key2x(oldBody, &old); ok && name != "" && oneValued(name) {
				list = cur.Array >= 0
			}
		}
		oldNote, curNote := "", ""
		if hash >= 0 {
			oldNote = oldBody[hash:]
		}
		if cur.Comment >= 0 {
			curNote = body[cur.Comment:]
		}
		if !ok || oldNote != curNote || list != (cur.Array >= 0) {
			return i + 1
		}
	}
	return 0
}

// oldBannerAt finds the 2.x banner block: a lone '#', the banner line, '# ' lines,
// and a closing lone '#'. Anything else around the line, and it is left alone.
func oldBannerAt(lines []string) (start, end int) {
	for i, line := range lines {
		if strings.TrimRight(line, " \t") != shcl2Banner || i == 0 || lines[i-1] != "#" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if lines[j] == "#" {
				return i - 1, j
			}
			if !strings.HasPrefix(lines[j], "# ") {
				break
			}
		}
	}
	return -1, -1
}

// changedLines counts the lines a migration re-spelled. MigrateUnstamped keeps
// one line for one line; the stamped form only adds lines at the end.
func changedLines(before, after string) int {
	was, now := splitLines(before), splitLines(after)
	n := 0
	for i := range was {
		if i < len(now) && was[i] != now[i] {
			n++
		}
	}
	return n
}

// oldPinRespelled re-spells the double-quoted values the earlier module wrote with
// escapes. The count is the lines changed. Arrays aren't looked for: it wrote none.
func oldPinRespelled(text string) (string, int) {
	lines := strings.Split(text, "\n")
	changed := 0
	var tok shcl.Tokens
	for i, line := range lines {
		body := strings.TrimLeft(line, " \t")
		if body == "" || body[0] == '#' {
			continue
		}
		shcl.Tokenize(body, ':', false, shcl.RulesCurrent, &tok)
		if tok.Sep < 0 {
			continue
		}
		start := tok.Sep + 1
		for start < len(body) && (body[start] == ' ' || body[start] == '\t') {
			start++
		}
		if start >= len(body) || body[start] != '"' {
			continue
		}
		value, end, ok := oldPinUnquote(body, start)
		if !ok {
			continue
		}
		spelled, ok := shcl.FormatValue(value)
		if !ok {
			continue
		}
		lines[i] = line[:len(line)-len(body)] + body[:start] + spelled + body[end:]
		changed++
	}
	return strings.Join(lines, "\n"), changed
}

// oldPinUnquote reads the double-quoted value at s[at] by the earlier module's
// rules: a backslash escapes t, n, \, ", ', uXXXX and UXXXXXXXX. end is just past
// the closing quote. ok is false where there is no escape to re-spell, or where
// the value isn't one that module read.
func oldPinUnquote(s string, at int) (value string, end int, ok bool) {
	var b strings.Builder
	escaped := false
	for i := at + 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			return b.String(), i + 1, escaped
		case c != '\\':
			b.WriteByte(c)
			continue
		}
		escaped = true
		i++
		if i >= len(s) {
			return "", 0, false
		}
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case '\\', '"', '\'':
			b.WriteByte(s[i])
		case 'u', 'U':
			n := 4
			if s[i] == 'U' {
				n = 8
			}
			if i+n >= len(s) {
				return "", 0, false
			}
			r, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
			if err != nil || r > utf8.MaxRune || !utf8.ValidRune(rune(r)) {
				return "", 0, false
			}
			b.WriteRune(rune(r))
			i += n
		default:
			return "", 0, false
		}
	}
	return "", 0, false
}

// backupName is where the old file goes: beside it, named for when and which
// format, e.g. config_backup_20261003-142233_format-v2.shcl, _format-flat for
// v2.1.0's layout, or _format-v3old for the earlier module's spelling.
func backupName(file string, mig *formatMigration, now time.Time) string {
	base := filepath.Base(file)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	format := "v" + strconv.Itoa(mig.from)
	switch mig.kind {
	case oldFlat:
		format = "flat"
	case oldPinned:
		format = "v3old"
	}
	return filepath.Join(filepath.Dir(file), base+"_backup_"+now.Format("20060102-150405")+"_format-"+format+".shcl")
}

// formatName names the old format for a notice.
func (mig *formatMigration) formatName() string {
	switch mig.kind {
	case oldFlat:
		return "flat 'key = value' layout of v2.1.0"
	case oldPinned:
		return "earlier SHCL 3 spelling"
	}
	return "SHCL " + strconv.Itoa(mig.from) + ".x format"
}

// folderWriteFix is the Fix where a conversion couldn't write in the file's folder.
const folderWriteFix = "Make the folder it is in writable, then run this again."

// readOnlyFix is the Fix where the file's folder is on a filesystem mounted read-only.
const readOnlyFix = "Make the filesystem it is on writable, then run this again."

// conversionFix is the Fix for a conversion step refused beside the file. A read-only filesystem and a permissions error refuse the same way every run, so each gets its own Fix; any other reason gets none, and account set says to run it again.
func conversionFix(err error, permFix string) string {
	switch {
	case errors.Is(err, syscall.EROFS):
		return readOnlyFix
	case errors.Is(err, fs.ErrPermission):
		return permFix
	}
	return ""
}

// convertFlat converts a v2.1.0 file the way a 2.x one is, and says whether it did. It's read as it is where that can't be done, or where a line is not one v2.1.0 could read.
func (c *config) convertFlat(text string) bool {
	if !wholeFlat(text) {
		return false
	}
	converted := flatToSHCL(text)
	c.migration = &formatMigration{kind: oldFlat}
	// Kept flat where any setting would read differently converted, such as a byte that isn't UTF-8.
	if bad := flatReadingDiffers(text, converted); bad > 0 {
		c.migration.why = fmt.Sprintf("line %d reads one way in the old format and another in the new", bad)
		c.migration.fix = fmt.Sprintf("Retype the value on line %d, then run this again.", bad)
		return false
	}
	c.replaceWith(converted)
	return c.migration.done
}

// convertOld converts a file in an older SHCL format where it can. It gives back the converted text either way, so the values are the ones the file meant.
func (c *config) convertOld() string {
	bare := strings.TrimPrefix(c.raw, utf8BOM)
	if v, ok := shcl.FormatVersion(bare); ok && v > shcl.FormatMajor {
		// Read by this build's rules, which is all it has, and never rewritten: the module refuses the save, and nothing here may write it some other way.
		c.newer = v
		return c.raw
	}
	if from := oldFormat(bare); from > 0 {
		converted, m, kept := convert2x(c.raw)
		c.migration = &formatMigration{kind: oldMajor, from: from, changed: changedLines(c.raw, m.Text), lost: m.Lost}
		if kept.line > 0 {
			c.migration.why, c.migration.fix = kept.notes()
			c.migration.readNew = true
		} else {
			c.replaceWith(converted)
		}
		return converted
	}
	// A Format 3 file last written while the earlier module was in use is from it, and its double-quoted escapes v3 reads as text. The time is read before anything writes the file, since a write moves it.
	fi, err := os.Stat(c.file)
	if err != nil || !fromOldPin(fi.ModTime()) {
		return c.raw
	}
	converted, n := oldPinRespelled(c.raw)
	if n > 0 {
		c.migration = &formatMigration{kind: oldPinned, changed: n}
		c.replaceWith(converted)
	}
	return converted
}

// replaceWith puts converted in the file's place, and an edit then checks the file against it.
func (c *config) replaceWith(converted string) {
	replaceOldFormat(c.file, c.raw, converted, c.migration)
	if c.migration.done {
		c.raw = converted
	}
}

// replaceOldFormat keeps the file as read under its backup name, then writes the converted text over it. Under the same lock 'account set' takes, and only while the file still has what was read: another run may have converted it already.
func replaceOldFormat(file, read, converted string, mig *formatMigration) {
	// Only a link as the file itself moves the work to its target. A folder reached through a link keeps the name it was given, which the notice shows.
	target := file
	if fi, err := os.Lstat(file); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(file); err == nil {
			target = resolved
		}
	}
	unlock, err := lockAccountsFile(target, accountLockWait)
	if err != nil {
		switch cause := errors.Unwrap(err); {
		case errors.Is(err, fs.ErrPermission):
			// A new file of ours, so not the held-file Fix the rename gets; without one, account set says to run it again, which fails the same way.
			mig.why, mig.fix = "the folder it is in can't be written", folderWriteFix
		case cause != nil:
			mig.why, mig.fix = "the lock beside it couldn't be made: "+causeText(cause), conversionFix(cause, folderWriteFix)
		default:
			mig.why = "another run held the lock beside it"
		}
		return
	}
	defer unlock()
	now, err := os.ReadFile(target)
	switch {
	case err != nil:
		mig.why = "it couldn't be read again: " + causeText(err)
		return
	case string(now) == converted:
		mig.done, mig.reported = true, true // the run that converted it said so
		return
	case string(now) != read:
		mig.why = "it changed while this ran"
		return
	}
	fi, err := os.Stat(target)
	if err != nil {
		mig.why = causeText(err)
		return
	}
	backup := backupName(target, mig, time.Now())
	if _, err := createNew(backup, read, fi.Mode().Perm()); err != nil {
		mig.why, mig.fix = "the old copy couldn't be written: "+causeText(err), conversionFix(err, folderWriteFix)
		return
	}
	// The file's own time, so a copy moved back reads as the file did: the time is
	// what tells the earlier module's file from a v3 one.
	if err := os.Chtimes(backup, time.Time{}, fi.ModTime()); err != nil {
		_ = os.Remove(backup) // ours, and the file is untouched
		mig.why = "the old copy couldn't keep the file's time: " + causeText(err)
		return
	}
	if err := shcl.WriteFileAtomic(target, converted); err != nil {
		// The copy is ours and the file is untouched, so the next run starts clean.
		_ = os.Remove(backup)
		mig.why = causeText(err)
		// A rename over the file, as the save in 'account set' is, so the same Fix:
		// on Windows a program holding the file refuses it as a permissions error.
		mig.fix = conversionFix(err, replaceFix(runtime.GOOS, folderWriteFix))
		return
	}
	mig.backup, mig.done = backup, true
}

// reportMigration says once what the load did to an old file. On stderr, so a
// pipeline reading stdout sees none of it, and not silenced by '-q': a config
// rewritten without a word is worse than a line nobody asked for.
func (a *app) reportMigration() {
	if a.cfg.newer > 0 && !a.cfg.newerSaid {
		a.cfg.newerSaid = true
		a.out.errorf("The accounts file is in SHCL format %d, newer than this build reads. This run read it by format %d's rules, so some values may read differently. 'account set' and 'account unset' refuse until %s is updated.", a.cfg.newer, shcl.FormatMajor, meName)
		a.out.notes(noteLines("File", nativePath(a.cfg.file)))
	}
	mig := a.cfg.migration
	if mig == nil || mig.reported {
		return
	}
	mig.reported = true
	file := nativePath(a.cfg.file)
	notes := noteLines("File", file)
	if !mig.done {
		// How the run read the file is said here only, never in why, which the
		// refusal in 'account set' repeats and which once said the opposite.
		read := "in that format"
		if mig.readNew {
			read = "in the new format"
		}
		a.out.errorf("The accounts file is in the %s and couldn't be converted. This run read it %s. 'account set' and 'account unset' refuse until it is converted.", mig.formatName(), read)
		notes = append(notes, noteLines("Why", mig.why+".")...)
		if mig.fix != "" {
			notes = append(notes, noteLines("Fix", mig.fix)...)
		}
		a.out.notes(notes)
		return
	}
	notes = append(notes, noteLines("From", nativePath(mig.backup))...)
	var msg string
	switch mig.kind {
	case oldFlat:
		msg = "Converted the accounts file from the " + mig.formatName() + " to SHCL. The old file is kept."
	case oldPinned:
		msg = "Converted the accounts file from the " + mig.formatName() + ", which read a backslash in double quotes as an escape. The old file is kept."
	default:
		msg = "Converted the accounts file from the " + mig.formatName() + ", which reads some values differently. The old file is kept."
	}
	if mig.changed > 0 {
		msg += " " + strconv.Itoa(mig.changed) + " line(s) were re-spelled to keep their values."
	}
	if mig.lost > 0 {
		msg += " " + strconv.Itoa(mig.lost) + " line(s) set something the new format can't, and now set nothing."
	}
	a.out.errorf("%s", msg)
	a.out.notes(notes)
}
