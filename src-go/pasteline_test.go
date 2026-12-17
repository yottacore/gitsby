// Every paste line comes from pasteLine, read off the syntax tree.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// shellQuoteOK names the functions that may still call shellQuote, and why.
var shellQuoteOK = map[string]string{
	"shellWord":       "the plan's spelling of a step",
	"typedArg":        "its form off Windows",
	"unreadableFix":   "returns before the command on Windows",
	"lookupFix":       "returns before the command on Windows",
	"lockFixFor":      "returns before the command on Windows",
	"showAccountLine": "worldReadable never sets looseTokenFile on Windows",
	"preview":         "a plan line, not a paste line (2026111910223104)",
}

// stepNames names the functions whose command text names a step as it runs or would run, which isn't a paste line (2026111910223104), and why. So does every *Disp function, which spells a step as the plan and the step show it.
var stepNames = map[string]string{
	"preview":         "the plan",
	"atomicMergePush": "stepAs's announce",
	"stagedPullCheck": "names the pull it refused to run",
	"cmdAccountApply": "says which rules it added",
}

// A paste line built by hand is how a path or branch went out quoted for sh, or bare, 4 times, and each sweep by grep missed a form (2026120313540462). So every command with a word in it goes through pasteLine, and this walks the syntax tree for one that doesn't: a typedArg or shellQuote call anywhere else, a pasteLine whose command isn't constant, and command text joined to a value by + or a format verb.
func TestPasteLinesOneBuilder(t *testing.T) { // [dg678]
	for _, problem := range pasteLineProblems(t, binarySources(t)) {
		t.Error(problem)
	}
}

// The walk finds each form a hand-built line has taken, so a pass above isn't one by default. Most snippets are lines the repo has had.
func TestPasteLinesOneBuilderFinds(t *testing.T) { // [dg679]
	cases := map[string]string{
		"indented sh quote": `func refuse() []string { return []string{"  git worktree unlock " + shellQuote(where)} }`,
		"built up":          `func behind() string { add := "  git add"; add += " " + shellQuote(path); return add }`,
		"typedArg by hand":  `func f() string { return "git merge " + typedArg(ref, runtime.GOOS) }`,
		"bare":              `func f() string { return "  git checkout " + branch }`,
		"bare in prose":     `func f() string { return "run 'git switch " + target + "'" }`,
		"after meName":      `func f() string { return meName + " br switch " + target }`,
		"format":            `func f() error { return usagef("use: %s br switch %s", meName, name) }`,
		"format git":        `func f() error { return usagef("run 'git config %s origin' first", key) }`,
		"format indented":   `func f() error { return usagef("Merge it:\n  git checkout %s", dev) }`,
		"command not const": `func f() string { return pasteLine("linux", "git "+verb, word) }`,
		"other indented":    `func f() string { return "  rm " + file }`,
	}
	for name, src := range cases {
		file := t.TempDir() + "/f.go"
		if err := os.WriteFile(file, []byte("package main\n"+src+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := pasteLineProblems(t, []string{file}); len(got) == 0 {
			t.Errorf("%s: not found in %s", name, src)
		}
	}
	for name, src := range map[string]string{
		"builder":   `func f() string { return "  " + pasteLine(runtime.GOOS, "git worktree unlock", where) }`,
		"prose":     `func f() string { return "  Current branch '" + branch + "' is merged" }`,
		"plan line": `func f() string { return planPad + "git branch -D " + strings.Join(local, " ") }`,
		"format":    `func f() error { return usagef("'%s' is merged; use: %s", name, pasteLine(runtime.GOOS, meName+" br switch", name)) }`,
	} {
		file := t.TempDir() + "/f.go"
		if err := os.WriteFile(file, []byte("package main\n"+src+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := pasteLineProblems(t, []string{file}); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func pasteLineProblems(t *testing.T, files []string) []string {
	t.Helper()
	// Command text runs from the last quote or line break to the value: git or gitsby and one of its commands, then only words, or a literal line, which the printer takes as 2 or more spaces ahead of a word.
	var mine []string
	for _, u := range usages {
		mine = append(mine, regexp.QuoteMeta(strings.Fields(u.cmd)[0]))
	}
	const gitVerbs = `add|bisect|branch|checkout|cherry-pick|clone|commit|config|fetch|init|merge|pull|push|rebase|remote|reset|restore|revert|stash|submodule|switch|tag|worktree`
	words := `(?: [-\w.+=<>|@{}/]+)* $`
	command := regexp.MustCompile(`(?:^|[\s(])git(?: (?:` + gitVerbs + `)` + words + `| $)|(?:^|[\s(])` + meName + ` (?:` + strings.Join(mine, "|") + `)` + words + `|^ {2,}[a-z][\w.-]*(?: [-\w.+=]+)* ?$`)
	afterMe := regexp.MustCompile(`^ (?:` + strings.Join(mine, "|") + `)` + words)
	callee := func(c *ast.CallExpr) string {
		switch fn := c.Fun.(type) {
		case *ast.Ident:
			return fn.Name
		case *ast.SelectorExpr:
			return fn.Sel.Name
		}
		return ""
	}
	text := func(e ast.Expr) (string, bool) {
		if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, err := strconv.Unquote(lit.Value)
			return s, err == nil
		}
		return "", false
	}
	isIdent := func(e ast.Expr, name string) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == name
	}
	var constant func(e ast.Expr) bool
	constant = func(e ast.Expr) bool {
		if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
			return constant(b.X) && constant(b.Y)
		}
		// typedName spells a command from gitsby's own table.
		if c, ok := e.(*ast.CallExpr); ok && callee(c) == "typedName" {
			return true
		}
		_, ok := text(e)
		return ok || isIdent(e, "meName")
	}
	tail := func(s string) string {
		return s[strings.LastIndexAny(s, "'\n")+1:]
	}
	// The text ahead of a value is command text when it reads as one, or when it follows meName with a command of its own, as in meName + " br switch ".
	commandAhead := func(before string, me bool) bool {
		return command.MatchString(tail(before)) || (me && afterMe.MatchString(before))
	}
	verbs := regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z%]`)
	fset := token.NewFileSet()
	var problems []string
	for _, file := range files {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			in := fn.Name.Name
			report := func(n ast.Node, what string) {
				problems = append(problems, fset.Position(n.Pos()).String()+" in "+in+": "+what)
			}
			seen := map[ast.Node]bool{}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					switch callee(n) {
					case "shellQuote":
						if _, ok := shellQuoteOK[in]; !ok {
							report(n, "shellQuote quotes for sh, and this line can print on Windows; use pasteLine")
						}
					case "typedArg":
						if in != "pasteLine" && in != "typedArg" {
							report(n, "typedArg outside pasteLine; build the line with pasteLine")
						}
					case "pasteLine":
						if len(n.Args) < 2 || !constant(n.Args[1]) {
							report(n, "pasteLine's command isn't constant, so a word in it skips typedArg")
						}
					}
					for k, arg := range n.Args {
						format, ok := text(arg)
						if !ok || !strings.Contains(format, "%") {
							continue
						}
						args := n.Args[k+1:]
						at, j := 0, 0
						for _, loc := range verbs.FindAllStringIndex(format, -1) {
							if format[loc[1]-1] == '%' {
								continue
							}
							me := j > 0 && j-1 < len(args) && isIdent(args[j-1], "meName")
							if j < len(args) && !isIdent(args[j], "meName") && commandAhead(format[at:loc[0]], me) {
								report(n, "a command with a format verb in it; pass pasteLine's line instead")
							}
							at, j = loc[1], j+1
						}
						break
					}
				case *ast.BinaryExpr:
					if n.Op != token.ADD || seen[n] {
						return true
					}
					ops := addChain(n, seen)
					// A plan line, or a step announced as it starts.
					if last, _ := text(ops[len(ops)-1]); isIdent(ops[0], "planPad") || strings.HasSuffix(last, "...") {
						return true
					}
					if _, ok := stepNames[in]; ok || strings.HasSuffix(in, "Disp") {
						return true
					}
					for i := 1; i < len(ops); i++ {
						before, ok := text(ops[i-1])
						if !ok || constant(ops[i]) || quotedOK(ops[i], in, callee) {
							continue
						}
						if commandAhead(before, i >= 2 && isIdent(ops[i-2], "meName")) {
							report(ops[i], "command text joined to a value; use pasteLine")
						}
					}
				}
				return true
			})
		}
	}
	return problems
}

// addChain flattens a + b + c, and marks the inner sums so the walk takes each chain once.
func addChain(e ast.Expr, seen map[ast.Node]bool) []ast.Expr {
	b, ok := e.(*ast.BinaryExpr)
	if !ok || b.Op != token.ADD {
		return []ast.Expr{e}
	}
	seen[b] = true
	return append(addChain(b.X, seen), addChain(b.Y, seen)...)
}

// quotedOK is a value already spelled for pasting: pasteLine's line, or shellQuote where it may be.
func quotedOK(e ast.Expr, in string, callee func(*ast.CallExpr) string) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	_, sq := shellQuoteOK[in]
	return callee(c) == "pasteLine" || (callee(c) == "shellQuote" && sq)
}

// merge.ff=only refuses a plain git merge of branches that have split, and every merge printed for pasting is one, so each names --no-ff as the merges gitsby runs do (2026120718074464). Read off every string in the source, so a new hint can't miss it the way 8 did.
func TestPastedMergesMakeOne(t *testing.T) { // [dgb1b]
	for _, problem := range plainMerges(t, binarySources(t)) {
		t.Error(problem)
	}
	file := t.TempDir() + "/f.go"
	src := "package main\nvar a = pasteLine(runtime.GOOS, \"git merge\", ref)\nvar b = \"raw-git territory: git merge --allow-unrelated-histories\"\nvar c = pasteLine(runtime.GOOS, \"git merge --no-ff\", ref) + \"'git merge --abort' failed\" + \"git merge --ff-only \" + \"git merge-base\"\n"
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := plainMerges(t, []string{file}); len(got) != 2 {
		t.Errorf("want the 2 plain merges, got %q", got)
	}
}

func plainMerges(t *testing.T, files []string) []string {
	t.Helper()
	// --ff-only is a pull, --abort drops a merge, and merge-base is its own command.
	fine := regexp.MustCompile(`^(?:-base| --no-ff| --ff-only| --abort| --continue|')`)
	fset := token.NewFileSet()
	var problems []string
	for _, file := range files {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, after := range strings.Split(s, "git merge")[1:] {
				if !fine.MatchString(after) {
					problems = append(problems, fset.Position(lit.Pos()).String()+": "+s)
				}
			}
			return true
		})
	}
	return problems
}
