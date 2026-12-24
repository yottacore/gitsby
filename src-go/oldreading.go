// What an old accounts file reads, whole, so a conversion is held to it value by value rather than line by line. design.md -> "Old accounts file lines" has the line kinds and what each one gets.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	shcl "github.com/yottacore/shcl/source/go/v3"
)

// heldValue is one value a reader took from a file: the node it sits at, by name and instance, the line that first bound it, and what it reads.
type heldValue struct {
	path  string // account(0).name(0): lower-case names, each with its instance
	line  int
	value string
}

// heldText is what a node reads: the pieces for a key gitsby takes as a list, the one string for any other. 2.x read a list as one string for a single-valued key, so a name of Doe, Jane is that string and not 2 pieces.
func heldText(name string, pieces []string, str string) string {
	if !oneValued(name) {
		return "L" + strings.Join(pieces, "\x00")
	}
	return "S" + str
}

// oneValued is a key gitsby reads as one string rather than a list of folders.
func oneValued(name string) bool {
	return name != "path" && name != "pathcontains"
}

// readingNow is every value the current format reads from text, as the load reads it.
func readingNow(text string) []heldValue {
	doc, _ := shcl.ParseKeepLines(text, shcl.Standard) // only Strict can fail
	fields := doc.Fields()
	out := make([]heldValue, 0, len(fields))
	for _, f := range fields {
		path, name := instancePath(f.Path)
		out = append(out, heldValue{path, f.Line, heldText(name, doc.GetStringArrayOr(f.Path, nil), doc.GetStringOr(f.Path, ""))})
	}
	return out
}

// instancePath writes a module path with every instance named, as account(0).name(0). A quoted segment is kept as it was, which no 2.x reading here matches.
func instancePath(p string) (path, name string) {
	if strings.ContainsAny(p, `"'[`) {
		return "?" + p, ""
	}
	segs := strings.Split(p, ".")
	for i, seg := range segs {
		if !strings.HasSuffix(seg, ")") {
			seg += "(0)"
		}
		name = strings.ToLower(seg[:strings.IndexByte(seg, '(')])
		segs[i] = name + seg[len(name):]
	}
	return strings.Join(segs, "."), name
}

// readingsDiffer is the first line where 2 readings part: a value one has and the other doesn't, or reads differently. 0 when they agree.
func readingsDiffer(was, now []heldValue) int {
	first := 0
	note := func(line int) {
		if line > 0 && (first == 0 || line < first) {
			first = line
		}
	}
	byPath := make(map[string]heldValue, len(now))
	for _, h := range now {
		byPath[h.path] = h
	}
	seen := make(map[string]bool, len(was))
	for _, h := range was {
		seen[h.path] = true
		if got, ok := byPath[h.path]; !ok || got.value != h.value {
			note(h.line)
		}
	}
	for _, h := range now {
		if !seen[h.path] {
			note(h.line)
		}
	}
	return first
}

// node2x is one node of a 2.x file as its reader built it.
type node2x struct {
	name   string
	els    []elem2x // nil for an empty value
	star   bool     // a list built from '* ' lines
	line   int
	parent int
	kids   []int
}

type elem2x struct {
	text   string
	quoted bool
}

// keep2x is why a 2.x file was kept, so the Fix is one that helps.
type keep2x int

const (
	keepQuote     keep2x = iota // a value the new format cuts, splits or reads apart, which quotes keep whole
	keepName                    // a quoted name, which the copy doesn't follow
	keepSelector                // name[x]
	keepBrackets                // key: [a, b]
	keepFence                   // a fenced value
	keepMerged                  // 2 blocks 2.x merged, made equal by their items
	keepItems                   // '* items' under a key read as one value, so the line itself has none
	keepSkipped                 // a line 2.x skipped and the new format reads
	keepNameStart               // a name starting with a digit, '-' or '_', which the new format writes in quotes
	keepIndent                  // a line whose name and value read the same, under another block
)

// kept2x is the first line that keeps a 2.x file, and why. A zero line converts.
type kept2x struct {
	line  int
	why   keep2x
	moves int // for keepSkipped, the first later line a # would read differently, since 2.x ended a block there
}

// notes is the Why and Fix the load gives a kept file.
func (k kept2x) notes() (why, fix string) {
	n := k.line
	why = fmt.Sprintf("line %d reads one way in the old format and another in the new", n)
	switch k.why {
	case keepName, keepSelector, keepBrackets, keepFence, keepMerged:
		why = fmt.Sprintf("line %d is written in a way the conversion can't check", n)
	case keepSkipped:
		why = fmt.Sprintf("line %d was skipped by the old format, and the new one reads it differently", n)
	}
	switch k.why {
	case keepName:
		fix = "Take the quotes off the name on line %d, then run this again."
	case keepSelector:
		fix = "Take the [ ] selector off the name on line %d, then run this again."
	case keepBrackets:
		fix = "Take the brackets off the list on line %d, then run this again."
	case keepFence:
		fix = "Put the fenced value at line %d on one line, then run this again."
	case keepMerged:
		fix = "Merge the block on line %d into the earlier one with the same name and items, then run this again."
	case keepItems:
		fix = "Replace the * items under line %d with one value on that line, then run this again."
	case keepSkipped:
		fix = "Put a # at the start of line %d, then run this again."
	case keepNameStart:
		fix = "Start each name on line %d with a letter, then run this again."
	case keepIndent:
		fix = "Check the indent of line %d and of the lines above it, then run this again."
	default:
		fix = "Put the value on line %d in quotes, then run this again."
	}
	fix = fmt.Sprintf(fix, n)
	if k.why == keepSkipped && k.moves > 0 {
		fix += fmt.Sprintf(" Line %d then reads differently, since the old format ended a block at line %d.", k.moves, n)
	}
	return why, fix
}

// reading2x is every value shcl 2.x read from text, or the first line this copy of its reader can't follow, such as a fence, a selector or a quoted name, which keeps the file as it is. 2.x is frozen, so the copy can't drift, and FuzzOld2xWholeFile checks it against the real module.
func reading2x(text string) ([]heldValue, int) {
	out, cant, _ := read2x(text)
	return out, cant.line
}

// read2x is reading2x with why the copy can't follow a line, and the lines 2.x bound a name or an item from.
func read2x(text string) ([]heldValue, kept2x, map[int]bool) {
	nodes, bound, cant := parse2x(text)
	if cant.line > 0 {
		return nil, cant, bound
	}
	out, cant := values2x(nodes)
	return out, cant, bound
}

// parse2x builds the nodes of a 2.x file, the root first. bound has the lines above one it can't follow, since keptLine reads them.
func parse2x(text string) ([]node2x, map[int]bool, kept2x) {
	text = strings.TrimPrefix(text, utf8BOM)
	bound := map[int]bool{}
	nodes := []node2x{{parent: -1}}
	type level struct {
		indent string
		node   int
	}
	stack := []level{{}}
	// A deeper indent that starts with the open one is a child; an equal one closes back to that level.
	resolve := func(indent string) (int, bool) {
		top := stack[len(stack)-1]
		if len(indent) > len(top.indent) && strings.HasPrefix(indent, top.indent) {
			return top.node, true
		}
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].indent == indent {
				parent := 0
				if i > 0 {
					parent = stack[i-1].node
				}
				stack = stack[:max(i, 1)]
				return parent, true
			}
		}
		return 0, false
	}
	// A child with the same name and value is the same node, as 2.x merged them.
	selectOrCreate := func(parent int, name string, els []elem2x, line int) int {
		for _, c := range nodes[parent].kids {
			if nodes[c].name == name && sameEls2x(nodes[c].els, els) {
				return c
			}
		}
		nodes = append(nodes, node2x{name: name, els: els, line: line, parent: parent})
		nodes[parent].kids = append(nodes[parent].kids, len(nodes)-1)
		return len(nodes) - 1
	}
	for i, raw := range strings.Split(text, "\n") {
		n := i + 1
		line := strings.TrimRightFunc(raw, unicode.IsSpace)
		rest := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(rest)]
		switch {
		case rest == "" || rest[0] == '#':
		case fence2x(rest):
			return nil, bound, kept2x{line: n, why: keepFence}
		case rest[0] == '*':
			// '*' with no space after it is a malformed line 2.x kept as a comment.
			if len(rest) < 2 || (rest[1] != ' ' && rest[1] != '\t') {
				continue
			}
			parent, ok := resolve(indent)
			if !ok || parent == 0 || len(nodes[parent].kids) > 0 {
				continue
			}
			body := splitComment2x(rest[1:])
			body = strings.TrimSpace(body)
			if body == "" || len(splitCommas2x(body)) > 1 {
				continue
			}
			el := element2x(body)
			switch p := &nodes[parent]; {
			case p.els == nil:
				p.els, p.star = []elem2x{el}, true
				bound[n] = true
			case p.star:
				p.els = append(p.els, el)
				bound[n] = true
			}
		default:
			before := splitComment2x(rest)
			content := strings.TrimRightFunc(before, unicode.IsSpace)
			if content == "" {
				continue
			}
			parent, ok := resolve(indent)
			if !ok {
				continue
			}
			names, value, state := scanKey2x(content)
			if state == keyMalformed {
				continue
			}
			if state != keyOK {
				return nil, bound, kept2x{line: n, why: keep2x(state)}
			}
			if fence2x(value) {
				return nil, bound, kept2x{line: n, why: keepFence}
			}
			bound[n] = true
			els := cell2x(value)
			node := parent
			for j, name := range names {
				if j < len(names)-1 {
					node = selectOrCreate(node, name, nil, n)
				} else {
					node = selectOrCreate(node, name, els, n)
				}
			}
			stack = append(stack, level{indent, node})
		}
	}
	return nodes, bound, kept2x{}
}

// values2x is what each node reads, or the first one that keeps the file.
func values2x(nodes []node2x) ([]heldValue, kept2x) {
	out := make([]heldValue, 0, len(nodes))
	var walk func(node int, prefix string) kept2x
	walk = func(node int, prefix string) kept2x {
		count := map[string]int{}
		for k, c := range nodes[node].kids {
			kid := nodes[c]
			// 2.x merged 2 nodes a list made equal only at the end; not followed here.
			for _, other := range nodes[node].kids[:k] {
				if nodes[other].name == kid.name && sameEls2x(nodes[other].els, kid.els) {
					return kept2x{line: kid.line, why: keepMerged}
				}
			}
			path := prefix + kid.name + "(" + strconv.Itoa(count[kid.name]) + ")"
			count[kid.name]++
			pieces := make([]string, 0, len(kid.els))
			for _, e := range kid.els {
				pieces = append(pieces, escapes2x(e.text))
			}
			str, ok := string2x(kid.els)
			// One string in quotes reads the same in both.
			if !ok && oneValued(kid.name) {
				// Items under the line leave it nothing to quote.
				if kid.star {
					return kept2x{line: kid.line, why: keepItems}
				}
				return kept2x{line: kid.line, why: keepQuote}
			}
			out = append(out, heldValue{path, kid.line, heldText(kid.name, pieces, str)})
			if bad := walk(c, path+"."); bad.line > 0 {
				return bad
			}
		}
		return kept2x{}
	}
	if bad := walk(0, ""); bad.line > 0 {
		return nil, bad
	}
	return out, kept2x{}
}

// scanKey2x's states. The ones the copy can't follow are keep2x's own values, so the reason goes straight to the Fix.
const (
	keyOK        = -1
	keyMalformed = -2 // 2.x skipped the line
)

// scanKey2x takes 'a.b: value' apart the way 2.x's path scan did, for bare names only. A line with no colon was an empty value.
func scanKey2x(s string) (names []string, value string, state int) {
	pos := 0
	skip := func() {
		for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
			pos++
		}
	}
	for {
		skip()
		if pos >= len(s) {
			return nil, "", keyMalformed
		}
		if s[pos] == '"' || s[pos] == '\'' {
			return nil, "", int(keepName)
		}
		start := pos
		for pos < len(s) && bareName2x(s[pos]) {
			pos++
		}
		if pos == start {
			return nil, "", keyMalformed
		}
		names = append(names, asciiLower(s[start:pos]))
		skip()
		if pos >= len(s) {
			return names, "", keyOK
		}
		switch s[pos] {
		case '[':
			return nil, "", int(keepSelector)
		case '.':
			pos++
		case ':':
			rest := s[pos+1:]
			if strings.HasPrefix(strings.TrimLeft(rest, " \t"), "[") {
				return nil, "", int(keepBrackets)
			}
			// 2.x read each byte that isn't UTF-8 here as U+FFFD, one per byte.
			if !utf8.ValidString(rest) {
				var b strings.Builder
				for _, r := range rest {
					b.WriteRune(r)
				}
				rest = b.String()
			}
			return names, strings.TrimSpace(rest), keyOK
		default:
			return nil, "", keyMalformed
		}
	}
}

func bareName2x(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func fence2x(s string) bool {
	return strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~")
}

// splitComment2x is s up to its first '#' outside a quoted run and not after a backslash.
func splitComment2x(s string) string {
	if at := scan2x(s, '#'); at >= 0 {
		return s[:at]
	}
	return s
}

// splitCommas2x is s split at each ',' outside a quoted run and not after a backslash.
func splitCommas2x(s string) []string {
	var parts []string
	for at := scan2x(s, ','); at >= 0; at = scan2x(s, ',') {
		parts = append(parts, s[:at])
		s = s[at+1:]
	}
	return append(parts, s)
}

// cell2x is a value's pieces as 2.x kept them, an empty piece left out; nil for none.
func cell2x(value string) []elem2x {
	var els []elem2x
	if value == "" {
		return nil
	}
	for _, piece := range splitCommas2x(value) {
		if t := strings.TrimSpace(piece); t != "" {
			els = append(els, element2x(t))
		}
	}
	return els
}

// element2x takes one quote pair off t, unless the closing quote is escaped. A lone backslash at the end is doubled, which reads the same.
func element2x(t string) elem2x {
	if first := t[0]; (first == '"' || first == '\'') && len(t) >= 2 && t[len(t)-1] == first {
		esc := false
		for i := 1; i+1 < len(t); i++ {
			esc = t[i] == '\\' && !esc
		}
		if !esc {
			return elem2x{t[1 : len(t)-1], true}
		}
	}
	if run := len(t) - len(strings.TrimRight(t, "\\")); run%2 == 1 {
		t += "\\"
	}
	return elem2x{text: t}
}

func sameEls2x(a, b []elem2x) bool {
	return (a == nil) == (b == nil) && slices.EqualFunc(a, b, func(x, y elem2x) bool { return x.text == y.text })
}

// escapes2x is a piece as 2.x's string read gave it: \t \n \\ \" \' resolved, any other backslash kept.
func escapes2x(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			b.WriteByte('\\')
			break
		}
		i++
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case '\\', '"', '\'':
			b.WriteByte(s[i])
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// string2x is a value as 2.x's string read gave it. Several pieces came back in the list's own spelling, each quoted where it needed it. ok is false for a quoted piece that didn't, which 2.x left bare only where it read as a number, a date or a bool, a test not copied here.
func string2x(els []elem2x) (string, bool) {
	switch len(els) {
	case 0:
		return "", true
	case 1:
		return escapes2x(els[0].text), true
	}
	texts := make([]string, 0, len(els))
	for _, e := range els {
		t := e.text
		first, _ := utf8.DecodeRuneInString(t)
		last, _ := utf8.DecodeLastRuneInString(t)
		switch {
		case t == "" || strings.ContainsAny(t, " \t,:#\"'[]") || unicode.IsSpace(first) || unicode.IsSpace(last) || fence2x(t):
			t = quote2x(t)
		case e.quoted:
			return "", false
		}
		texts = append(texts, t)
	}
	return strings.Join(texts, ", "), true
}

// quote2x is t in the quotes 2.x wrote it in: double, else single, else double with each bare double quote escaped.
func quote2x(t string) string {
	if run := len(t) - len(strings.TrimRight(t, "\\")); run%2 == 1 {
		t += "\\"
	}
	dq, sq := 0, 0
	for i := 0; i < len(t); i++ {
		switch t[i] {
		case '\\':
			i++
		case '"':
			dq++
		case '\'':
			sq++
		}
	}
	switch {
	case dq == 0:
		return `"` + t + `"`
	case sq == 0:
		return "'" + t + "'"
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(t); i++ {
		switch t[i] {
		case '\\':
			b.WriteByte(t[i])
			if i+1 < len(t) {
				i++
				b.WriteByte(t[i])
			}
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteByte(t[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// wholeReading2xDiffers is the first line of a 2.x file that converted reads differently, or that this copy of 2.x's reader can't follow. 0 when every value reads as 2.x read it.
func wholeReading2xDiffers(text, converted string) int {
	was, cant := reading2x(text)
	if cant > 0 {
		return cant
	}
	return readingsDiffer(was, readingNow(converted))
}

// keptAt is why line n keeps a 2.x file converted to migrated, whichever check named it. An earlier line is named in its place where that is the one to fix: a line the copy can't follow, one 2.x skipped where the module found an error, or for a line with no value of its own, one in its block 2.x skipped or can't follow. migrated keeps the old line numbers.
func keptAt(text, migrated string, n int) kept2x {
	k := keptLine(text, migrated, n)
	if k.why == keepSkipped {
		k.moves = moved2x(text, k.line)
	}
	return k
}

func keptLine(text, migrated string, n int) kept2x {
	was, cant, bound := read2x(text)
	if cant.line > 0 && cant.line <= n {
		return cant
	}
	lines := strings.Split(strings.TrimPrefix(text, utf8BOM), "\n")
	// A later line the copy can't follow leaves it no values, so line n is read as it would be with the file ending above that line.
	if cant.line > n {
		var above kept2x
		if was, above, _, _ = readAbove2x(lines[:cant.line-1], n); above.line > 0 {
			return above
		}
	}
	skipped := func(l int) bool {
		if l < 1 || l > len(lines) || bound[l] {
			return false
		}
		body := strings.TrimSpace(lines[l-1])
		return body != "" && body[0] != '#'
	}
	// Such a line can still close a block, so a later line reads under another one, or the module drops what is under it.
	doc, _ := shcl.ParseKeepLines(migrated, shcl.Standard) // only Strict can fail
	for _, d := range doc.Diagnostics() {
		if d.Line < n && skipped(d.Line) && strings.HasPrefix(d.Code, "E") {
			n = d.Line
		}
	}
	k := kept2x{line: n}
	line, names, own := onLine2x(text, n)
	// A dotted line binds a node per name, and the last one has the items.
	fromItems := slices.ContainsFunc(was, func(h heldValue) bool { return h.line == n && strings.HasPrefix(h.value, "S") && len(h.value) > 1 })
	switch {
	case !bound[n]:
		k.why = keepSkipped
	// The new format starts a bare name with a letter, where 2.x took any of them.
	case slices.ContainsFunc(names, func(name string) bool { return name[0] < 'a' || name[0] > 'z' }):
		k.why = keepNameStart
	case own == "" && fromItems:
		k.why = keepItems
	case own == "":
		// What reads differently is under it, up to the next line 2.x bound that is indented no deeper.
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		for l := n + 1; l <= len(lines); l++ {
			next := strings.TrimRight(lines[l-1], " \t\r")
			deeper := len(next)-len(strings.TrimLeft(next, " \t")) > indent
			// Nothing past a line the copy can't follow is known, and under line n it is the one to fix.
			if l == cant.line {
				if deeper {
					return cant
				}
				break
			}
			if skipped(l) {
				return kept2x{line: l, why: keepSkipped}
			}
			if bound[l] && !deeper {
				break
			}
		}
		k.why = keepIndent
	case !slices.Equal(pathsAt(was, n), pathsAt(readingNow(migrated), n)):
		k.why = keepIndent
	}
	return k
}

// readAbove2x is read2x of lines, or of the lines above the first one past line n the copy can't follow, so the lines up to n have their values. end is how many lines were read. A line up to n it can't follow comes back as kept, with no values. lines have had the mark taken off, and read2x takes off one, so a second one stays on line 1.
func readAbove2x(lines []string, n int) (was []heldValue, kept kept2x, bound map[int]bool, end int) {
	for {
		was, kept, bound = read2x(utf8BOM + strings.Join(lines, "\n"))
		if kept.line <= n {
			return was, kept, bound, len(lines)
		}
		lines = lines[:kept.line-1]
	}
}

// moved2x is the first line after line s, one 2.x skipped, that 2.x would read differently with a # before line s, since s ended a block. 0 when none would, or when the copy can't tell.
func moved2x(text string, s int) int {
	lines := strings.Split(strings.TrimPrefix(text, utf8BOM), "\n")
	if s < 1 || s > len(lines) {
		return 0
	}
	hashed := slices.Clone(lines)
	hashed[s-1] = "#" + hashed[s-1]
	// Both are read over the same lines, up to where the copy can follow both.
	var was, now []heldValue
	var wasBound, nowBound map[int]bool
	for e := len(lines); ; {
		var cant, cantNow kept2x
		var end, endNow int
		was, cant, wasBound, end = readAbove2x(lines[:e], s)
		now, cantNow, nowBound, endNow = readAbove2x(hashed[:e], s)
		if cant.line > 0 || cantNow.line > 0 {
			return 0
		}
		if end == endNow {
			break
		}
		e = min(end, endNow)
	}
	// A line can bind to a block 2.x merged it into either way, so only a reading that changes counts. A key line that moves names itself; items name the first line bound differently.
	first := readingsDiffer(was, now)
	if first == 0 || first > s {
		return first
	}
	for l := s + 1; l <= len(lines); l++ {
		if wasBound[l] != nowBound[l] || !slices.Equal(pathsAt(was, l), pathsAt(now, l)) {
			return l
		}
	}
	return 0
}

// pathsAt is where a reading puts what line n binds.
func pathsAt(h []heldValue, n int) []string {
	var out []string
	for _, v := range h {
		if v.line == n {
			out = append(out, v.path)
		}
	}
	slices.Sort(out)
	return out
}

// onLine2x is line n less its ASCII spaces at the end, the names on it, lower case, and the value written on the line itself, a '* item' included, not one read from the items under it.
func onLine2x(text string, n int) (line string, names []string, value string) {
	lines := strings.Split(strings.TrimPrefix(text, utf8BOM), "\n")
	if n < 1 || n > len(lines) {
		return "", nil, ""
	}
	line = strings.TrimRight(lines[n-1], " \t\r")
	before := splitComment2x(strings.TrimSpace(line))
	if star2x(before) {
		return line, nil, strings.TrimSpace(before[1:])
	}
	names, value, _ = scanKey2x(before)
	return line, names, value
}

// flatReadingDiffers is the first line of a v2.1.0 file whose setting the converted text reads differently, by what the load makes of each; 0 when none does.
func flatReadingDiffers(text, converted string) int {
	was, now := &config{values: map[string]string{}}, &config{values: map[string]string{}}
	was.loadFlat(text)
	doc, _ := shcl.ParseKeepLines(converted, shcl.Standard) // only Strict can fail
	now.loadDoc(converted, doc)
	rules := func(c *config, acct string) []string {
		var out []string
		for _, r := range append(slices.Clone(c.paths), c.segments...) {
			if r.acct == acct {
				out = append(out, r.match+"\x00"+r.written)
			}
		}
		return out
	}
	first := 0
	for n, line := range flatLines(text) {
		if !line.setting {
			continue
		}
		if first == 0 {
			first = n + 1
		}
		key := line.key
		if acct, field, ok := splitAccountKey(key); ok && (field == "path" || field == "pathcontains") {
			if !slices.Equal(rules(was, acct), rules(now, acct)) {
				return n + 1
			}
			continue
		}
		if was.values[key] != now.values[key] {
			return n + 1
		}
	}
	// Not the order: a block puts its account there even with only folder rules, where a flat file never did, and nothing reads a value from it.
	if !maps.Equal(was.values, now.values) || !slices.Equal(was.paths, now.paths) || !slices.Equal(was.segments, now.segments) {
		return max(first, 1)
	}
	return 0
}
