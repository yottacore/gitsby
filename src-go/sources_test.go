// The sources the binary is built from, for the checks that read them.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// binarySources lists the non-test .go files of every package in this module the binary imports, under any GOOS, as paths from src-go, so a check that reads the source also reads the shared kit. A package only tests import, such as gittest, isn't built in and isn't listed.
func binarySources(t *testing.T) []string {
	t.Helper()
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	module := ""
	for line := range strings.Lines(string(mod)) {
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			module = strings.TrimSpace(rest)
			break
		}
	}
	if module == "" {
		t.Fatal("go.mod names no module")
	}
	var files []string
	seen := map[string]bool{".": true}
	queue := []string{"."}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file := filepath.Join(dir, name)
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
			for _, imp := range f.Imports {
				rel, ok := strings.CutPrefix(strings.Trim(imp.Path.Value, "`\""), module+"/")
				if ok && !seen[path.Clean(rel)] {
					seen[path.Clean(rel)] = true
					queue = append(queue, filepath.FromSlash(path.Clean(rel)))
				}
			}
		}
	}
	if len(files) < 10 {
		t.Fatalf("found %d sources", len(files))
	}
	slices.Sort(files)
	return files
}

// The kit packages built into the binary are read, under every GOOS, and the
// ones only tests import are not. The source checks globbed *.go in src-go
// alone, so a spawn in the kit's tty would have passed [de8a0] (2026112820235326).
func TestBinarySourcesFollowImports(t *testing.T) { // [dg0n5]
	files := binarySources(t)
	for _, want := range []string{"main.go", "exec.go", filepath.Join("internal", "kit", "tty", "tty_windows.go"), filepath.Join("internal", "kit", "tty", "tty_linux.go"), filepath.Join("internal", "kit", "buildinfo", "buildinfo.go")} {
		if !slices.Contains(files, want) {
			t.Errorf("%s isn't listed", want)
		}
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.Contains(filepath.ToSlash(f), "/gittest/") || strings.Contains(filepath.ToSlash(f), "/leakcheck/") {
			t.Errorf("%s is listed, but the binary isn't built from it", f)
		}
	}
}
