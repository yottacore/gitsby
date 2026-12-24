// The accounts file in its current layout: SHCL, read and written through the
// shcl module. One block per account, addressed as account[<name>].<key>; the
// dotted spelling 'account.<name>.<key>: value' - the old flat lines with the '='
// swapped for ':' - is read too, since that is how a file gets converted by hand.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	shcl "github.com/yottacore/shcl/source/go/v3"
)

// configHeader opens a file 'account set' creates. The keys are listed here
// because the one person who reads a generated config is the one about to edit
// it, and a list in the docs is a list they have to go and find.
const configHeader = "# " + meName + ` accounts: which login, key and author to use under which folder.
# One block per account. Every key is optional:
#   path          an absolute folder this account owns; more than one: [a, b]
#   pathcontains  a run of folder names found anywhere in a path
#   ghaccount     the GitHub login to act as
#   tokenfile     a file holding that login's token, absolute
#   sshkey        a key to use instead of a token, absolute
#   A path may start at home as ~, ${HOME} or %USERPROFILE%, with either slash.
#   name, email   commit author
#   protocol      https or ssh, for this account's new remotes
#   host, user    the git host and the login there, when not github.com
# Full detail: ` + homeURL + `/blob/main/accounts.md
#
# protocol: https   # for every account that doesn't say
#
# To be told when a new release is out, which is off unless you say so:
# updates:
#   check: on
`

// isFlatConfig tells the old layout from the current one: 'key = value' lines
// against 'key: value'. A line with '=' ahead of any ':' is an old-layout line,
// and one line in the current layout means the file is in it.
func isFlatConfig(text string) bool {
	flat, current := 0, 0
	for _, line := range splitLines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq, colon := strings.IndexByte(line, '='), strings.IndexByte(line, ':')
		switch {
		case eq >= 0 && (colon < 0 || eq < colon):
			flat++
		case colon >= 0:
			current++
		}
	}
	return flat > 0 && current == 0
}

// acctBlock is where one account lives in the document.
type acctBlock struct {
	name string // lower case, the way every lookup spells it
	path string // the block's lookup path: account(1), or account(0).work for the dotted form
	disp string // how the ignored list and the plan name it: account[work], account.work
}

// acctBlocks finds every account block, in file order, plus the things under
// 'account' that are not one. By index rather than by name: a selector on a name
// misreads a numeric one as an index, and case-folds nothing, where the model
// folds every name.
func acctBlocks(doc *shcl.Document) (blocks []acctBlock, stray []string) {
	for i := range doc.Count("account") {
		base := fmt.Sprintf("account(%d)", i)
		if name, status := doc.GetString(base); status == shcl.Good && name != "" {
			blocks = append(blocks, acctBlock{strings.ToLower(name), base, "account[" + name + "]"})
			continue
		}
		// A bare 'account:' with the names nested under it - what the dotted
		// spelling produces.
		for _, child := range dedupe(doc.Children(base)) {
			path := base + "." + shcl.QuoteSegment(child)
			if len(doc.Children(path)) == 0 {
				stray = append(stray, "account."+child)
				continue
			}
			blocks = append(blocks, acctBlock{strings.ToLower(child), path, "account." + child})
		}
	}
	return blocks, stray
}

// loadDoc reads the current layout into the model. Anything the reader cannot
// place - a malformed line, a key nothing reads, a key indented under another
// key, an account named in a way that could climb out of the include directory -
// goes on the ignored list, never quietly by.
func (c *config) loadDoc(text string, doc *shcl.Document) {
	c.doc = doc
	for _, d := range doc.Diagnostics() {
		if d.Severity == shcl.SeverityError {
			c.unknown = append(c.unknown, fmt.Sprintf("line %d (%s)", d.Line, d.Message))
		}
	}
	for _, name := range dedupe(doc.Children("")) {
		switch name {
		case "protocol":
			top := func(d *shcl.Document) []binding { return bindings(d, name, name) }
			c.values[name] = c.protocolValue(name, c.lastBinding(everyBinding(text, top(doc), top)).value)
			c.listNested(doc, name, name, name)
		case "updates":
			c.loadUpdates(text, doc)
		case "account":
		default:
			c.unknown = append(c.unknown, name)
			c.listNested(doc, shcl.QuoteSegment(name), name, name)
		}
	}
	blocks, stray := acctBlocks(doc)
	c.unknown = append(c.unknown, stray...)
	// A single-valued key given more than once for an account: the last is read, and the
	// earlier ones listed, since 2 hosts or emails is 2 accounts written as one.
	given := map[acctKey][]binding{}
	var keys []acctKey
	for _, b := range blocks {
		if !acctNameOK.MatchString(b.name) {
			c.unknown = append(c.unknown, b.disp)
			continue
		}
		if !slices.Contains(c.order, b.name) {
			c.order = append(c.order, b.name)
		}
		for _, field := range dedupe(doc.Children(b.path)) {
			path := b.path + "." + shcl.QuoteSegment(field)
			switch field {
			case "path", "pathcontains":
				// Repeatable: as an array, or as the key given again.
				for _, value := range allStrings(doc, path) {
					c.absorb(b.name, field, value, b.disp+"."+field)
				}
			default:
				// A key nothing reads is only listed, and listed here, ahead of
				// anything indented under it.
				if !slices.Contains(accountSetFields, field) {
					c.absorb(b.name, field, "", b.disp+"."+field)
					break
				}
				key := acctKey{b.name, field}
				if _, seen := given[key]; !seen {
					keys = append(keys, key)
				}
				given[key] = append(given[key], bindings(doc, path, b.disp+"."+field)...)
			}
			c.listNested(doc, path, b.disp+"."+field, field)
		}
	}
	for _, key := range keys {
		last := c.lastBinding(everyBinding(text, given[key], key.bindings))
		c.absorb(key.acct, key.field, last.value, last.disp)
	}
}

// bindings finds the key in every block of the account, the way loadDoc does.
func (k acctKey) bindings(doc *shcl.Document) []binding {
	var out []binding
	blocks, _ := acctBlocks(doc)
	for _, b := range blocks {
		if b.name == k.acct {
			out = append(out, bindings(doc, b.path+"."+shcl.QuoteSegment(k.field), b.disp+"."+k.field)...)
		}
	}
	return out
}

// everyBinding adds the lines the module folded into found: a line with the same value as an earlier one is merged into it and only the earlier line is kept, so A, B, A came back as A then B. Swapping out each line found and reading the text again brings out the next, until none are left. Only done where values differ, since with one value it doesn't matter which line is read.
func everyBinding(text string, found []binding, find func(*shcl.Document) []binding) []binding {
	if !slices.ContainsFunc(found, func(b binding) bool { return b.value != found[0].value }) {
		return found
	}
	return allBindings(text, found, find)
}

// allBindings is everyBinding's search, made whatever the values, for a caller that needs the folded lines themselves, such as a save that drops them.
func allBindings(text string, found []binding, find func(*shcl.Document) []binding) []binding {
	out := slices.Clone(found)
	lines := strings.Split(text, "\n")
	for len(found) > 0 {
		for _, b := range found {
			// A swapped line can't give the key, so a parse that says it does is off the rails.
			if b.line < 1 || b.line > len(lines) || strings.HasSuffix(lines[b.line-1], foldProbe) {
				return out
			}
			// A fenced value's body goes with its line, since with the fence gone a body line at the key's indent reads as a key (2026120718074521).
			if b.raw {
				for n, end := b.line+1, valueEnd(lines, b.line); n <= end; n++ {
					lines[n-1] = ""
				}
			}
			// The indent stays, so what sat under the line still does.
			lines[b.line-1] = foldProbeLine(lines[b.line-1])
		}
		probe, _ := shcl.ParseKeepLines(strings.Join(lines, "\n"), shcl.Standard) // only Strict can fail
		found = find(probe)
		out = append(out, found...)
	}
	return out
}

// foldProbe goes in place of a line everyBinding has counted. No account key or top-level setting has its name.
const foldProbe = "gitsby-counted:"

// foldProbeLine is line as foldProbe, at its indent.
func foldProbeLine(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, "\ufeff \t"))] + foldProbe
}

// valueEnd is the last line of the fenced value whose key is on line n. Asked of the module rather than worked out from the fence: each line after n is swapped for a key in turn, and one inside the fence still reads as its text, the closing fence included, since the swap leaves the fence open.
func valueEnd(lines []string, n int) int {
	end := n
	for ; end < len(lines); end++ {
		probe := slices.Clone(lines)
		// Given a value, or the module folds it into a line swapped before with none.
		probe[end] = foldProbeLine(probe[end]) + " end"
		doc, _ := shcl.ParseKeepLines(strings.Join(probe, "\n"), shcl.Standard) // only Strict can fail
		// By line, since the lines swapped before this one read as keys too.
		if slices.ContainsFunc(doc.Paths(), func(p string) bool { return isProbePath(p) && slices.Contains(doc.Lines(p), end+1) }) {
			break
		}
	}
	return end
}

func isProbePath(p string) bool { return strings.Contains(p, strings.TrimSuffix(foldProbe, ":")) }

// binding is one line giving a single-valued key. raw is a fenced value, whose body runs on past the line.
type binding struct {
	value, disp string
	line        int
	raw         bool
}

func bindings(doc *shcl.Document, path, disp string) []binding {
	lines := doc.Lines(path)
	out := make([]binding, 0, len(lines))
	for j := range doc.Count(path) {
		at := fmt.Sprintf("%s(%d)", path, j)
		out = append(out, binding{doc.GetStringOr(at, ""), disp, lines[j], doc.ReadRaw(at).Status == shcl.Good})
	}
	return out
}

// leafBindings is every line giving a value, in any block, for finding the lines the module folded. A key with keys under it is left alone, so what sat under it still reads as before. Values aren't read, since a fold is found by its line.
func leafBindings(doc *shcl.Document) []binding {
	var out []binding
	for _, p := range doc.Paths() {
		if isProbePath(p) || len(doc.Children(p)) > 0 {
			continue
		}
		for j, n := range doc.Lines(p) {
			if n > 0 {
				out = append(out, binding{line: n, raw: doc.ReadRaw(fmt.Sprintf("%s(%d)", p, j)).Status == shcl.Good})
			}
		}
	}
	return out
}

// lastBinding picks the line that is read, and lists every earlier one that said
// something else. By line, since the pieces of one account come back in the order
// their names first appear, not the order their keys do.
func (c *config) lastBinding(list []binding) binding {
	if len(list) == 0 {
		return binding{}
	}
	slices.SortStableFunc(list, func(x, y binding) int { return cmp.Compare(x.line, y.line) })
	last := list[len(list)-1]
	for _, earlier := range list[:len(list)-1] {
		if earlier.value != last.value {
			c.unknown = append(c.unknown, fmt.Sprintf("%s: %s (line %d; line %d gives it again, and that one is read)", earlier.disp, earlier.value, earlier.line, last.line))
		}
	}
	return last
}

// listNested puts every key below a path on the ignored list, since nothing reads one
// there. at is the lookup path, disp its display name, parent the key above.
func (c *config) listNested(doc *shcl.Document, at, disp, parent string) {
	for _, name := range dedupe(doc.Children(at)) {
		// Once per path: a repeated key with a child under each is one line to fix.
		if entry := disp + "." + name + " (indented under " + parent + ")"; !slices.Contains(c.unknown, entry) {
			c.unknown = append(c.unknown, entry)
		}
		c.listNested(doc, at+"."+shcl.QuoteSegment(name), disp+"."+name, name)
	}
}

// allStrings reads every value a key was given, across repeats and arrays.
func allStrings(doc *shcl.Document, path string) []string {
	var out []string
	for j := range doc.Count(path) {
		out = append(out, doc.GetStringArrayOr(fmt.Sprintf("%s(%d)", path, j), nil)...)
	}
	return out
}

// dedupe keeps the first of each name, in order. The module lists a key once per
// line it was given on.
func dedupe(names []string) []string {
	var out []string
	for _, name := range names {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// shclValue spells a value the way the file will hold it - quoted and escaped
// where the format needs it - by asking the module, so the plan on screen and the
// line on disk cannot disagree. Only for a new line: an edited one keeps its own
// quotes, so account set's plan reads that one back from the save's text.
func shclValue(value string) string {
	doc := shcl.New()
	doc.SetString("v", value)
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(doc.ToCanonical()), "v:"))
}

// flatToSHCL respells the old layout in the current one, as real blocks, so a comment
// above an account's first line stays above its block. Other lines stay as they were.
func flatToSHCL(text string) string {
	lines := flatLines(text)
	var out []string
	open := "" // the account whose block the last line went into
	for i, line := range lines {
		if line.note {
			// Indented only while the block goes on past it, so a comment above the
			// next account - or the end - is not the last field's.
			text := line.text
			if open != "" && flatAccountAfter(lines, i) == open {
				text = "\t" + text
			}
			out = append(out, text)
			continue
		}
		if !line.setting {
			out, open = append(out, line.text), ""
			continue
		}
		value, comment := splitFlatValue(line.raw)
		acct, field, ok := splitAccountKey(line.key)
		if !ok {
			out, open = append(out, line.key+": "+shclValue(value)+comment), ""
			continue
		}
		if acct != open {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			out, open = append(out, "account: "+acct), acct
		}
		out = append(out, "\t"+field+": "+shclValue(value)+comment)
	}
	text = strings.Join(out, "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + "\n" + shcl.GenBanner
}

// flatAccountAfter names the account the next setting past line i belongs to, or
// nothing where the next line is not an account's.
func flatAccountAfter(lines []flatLine, i int) string {
	for _, line := range lines[i+1:] {
		if line.note {
			continue
		}
		if !line.setting {
			return ""
		}
		acct, _, ok := splitAccountKey(line.key)
		if !ok {
			return ""
		}
		return acct
	}
	return ""
}
