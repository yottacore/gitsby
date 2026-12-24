// gitsby upgrade, against a release host of our own. A copy of this test binary stands in for the program, so the replace is a real one on every OS, a running program included.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// standIn has this binary act as an installed gitsby: '--version' prints what the test set, and 'hold' runs until its stdin closes.
func standIn(args []string) bool {
	said, set := os.LookupEnv("GITSBY_TEST_SAYS")
	if !set || len(args) != 1 {
		return false
	}
	switch args[0] {
	case "--version":
		fmt.Println(said)
	case "hold":
		fmt.Println("up")
		_, _ = io.Copy(io.Discard, os.Stdin) // ends when the test closes it
	default:
		return false
	}
	return true
}

// relHost is a release host with one asset per release, and a log of what it was asked.
type relHost struct {
	src   releaseSource
	asset string

	mu    sync.Mutex        // curl is another process, so nothing else orders the test and the server
	files map[string][]byte // by path
	hop   map[string]string // path to redirect target
	log   []relAsk
}

// put has path answer with body, or with a 404 for nil.
func (h *relHost) put(path string, body []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[path] = body
}

func (h *relHost) sendOn(path, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hop[path] = to
}

func (h *relHost) answer(r *http.Request) (body []byte, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.log = append(h.log, relAsk{r.URL.Path, r.Header.Clone()})
	return h.files[r.URL.Path], h.hop[r.URL.Path]
}

type relAsk struct {
	path string
	head http.Header
}

// asked is every request since the last call.
func (h *relHost) asked() []relAsk {
	h.mu.Lock()
	defer h.mu.Unlock()
	log := h.log
	h.log = nil
	return log
}

func newRelHost(t *testing.T, list string) *relHost {
	t.Helper()
	h := &relHost{asset: assetName(runtime.GOOS, runtime.GOARCH), files: map[string][]byte{}, hop: map[string]string{}}
	h.put("/list", []byte(strings.ReplaceAll(list, "ASSET", h.asset)))
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, to := h.answer(r)
		switch {
		case to != "":
			http.Redirect(w, r, to, http.StatusFound)
			return
		case body == nil:
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body) // the client says if it got short
	}))
	t.Cleanup(srv.Close)
	h.src = releaseSource{list: srv.URL + "/list", files: srv.URL + "/dl", extra: trustServer(t, srv)}
	return h
}

// trustServer has curl take a test server's certificate, and go to it past any proxy set.
func trustServer(t *testing.T, srv *httptest.Server) []string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	extra := []string{"--cacert", file, "--noproxy", "*"}
	if isWindows() {
		extra = append(extra, "--ssl-no-revoke") // nobody can say whether this one was revoked
	}
	return extra
}

// publish puts body up as tag's program, with a SHA256SUMS that matches it.
func (h *relHost) publish(tag string, body []byte) {
	h.put("/dl/"+tag+"/"+h.asset, body)
	h.put("/dl/"+tag+"/"+sumsName, fmt.Appendf(nil, "%064d  other-file\n%x  %s\n", 0, sha256.Sum256(body), h.asset))
}

func relJSON(tag string, pre bool) string {
	quoted, _ := json.Marshal(tag) // a string always can be
	return fmt.Sprintf(`{"tag_name":%s,"draft":false,"prerelease":%v,"assets":[{"name":"ASSET","browser_download_url":"https://evil.test/x"},{"name":"SHA256SUMS"}]}`, quoted, pre)
}

// installed is a copy of this binary under a made-up install folder, as version 3.0.0.
func installed(t *testing.T) (exe string, body []byte) {
	t.Helper()
	keepStamp(t)
	buildEpoch, version = "", "3.0.0"
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if body, err = os.ReadFile(self); err != nil {
		t.Fatal(err)
	}
	exe = filepath.Join(t.TempDir(), "gitsby")
	if isWindows() {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, body, 0o750); err != nil { // #nosec G306 -- a program has to run
		t.Fatal(err)
	}
	return exe, body
}

func upgradeApp(in string, quiet bool, arg string) (*app, *bytes.Buffer) {
	var out bytes.Buffer
	a := newApp(&printer{out: &out, err: &out, in: strings.NewReader(in)})
	a.opt.quiet, a.cmd = quiet, command{name: "upgrade", arg: arg, mutating: true}
	return a, &out
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The old program is running while it's replaced, as it is in a real upgrade.
func TestUpgradeReplacesARunningProgram(t *testing.T) { // [dh28k]
	exe, old := installed(t)
	t.Setenv("GITSBY_TEST_SAYS", "gitsby v3.0.1 build dh28k")
	t.Setenv("GH_TOKEN", "sekrit-gh")
	t.Setenv("GITSBY_TOKEN", "sekrit-own")
	h := newRelHost(t, "["+relJSON("v3.0.1", false)+","+relJSON("v3.0.0", false)+"]")
	fresh := append(slices.Clone(old), "newer"...)
	h.publish("v3.0.1", fresh)

	running := toolCmd(exe, "hold")
	stdin, err := running.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := running.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = running.Wait() }) // ends the held copy
	if _, err := io.ReadFull(stdout, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}

	a, out := upgradeApp("", true, "")
	if err := a.upgradeProgram(h.src, exe, runtime.GOOS, runtime.GOARCH); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, err := os.ReadFile(exe); err != nil || !bytes.Equal(got, fresh) {
		t.Errorf("the program wasn't replaced (%v), %d bytes", err, len(got))
	}
	if !strings.Contains(out.String(), "[ Upgraded to v3.0.1. ]") {
		t.Errorf("got %s", out)
	}
	left := filesIn(t, filepath.Dir(exe))
	if isWindows() {
		// The one still running can't go yet, and it's the only thing left.
		if len(left) != 2 || !strings.HasPrefix(left[1], "gitsby.exe.replaced-") {
			t.Errorf("left behind: %q", left)
		}
	} else {
		if len(left) != 1 {
			t.Errorf("left behind: %q", left)
		}
		if fi, err := os.Stat(exe); err != nil || fi.Mode().Perm() != 0o750 {
			t.Errorf("mode %v, %v, want the old one's 750", fi.Mode(), err)
		}
	}
	asked := h.asked()
	if len(asked) != 3 {
		t.Errorf("asked for %v, want the list, the sums and the program", asked)
	}
	for _, ask := range asked {
		if got := fmt.Sprint(ask.head); strings.Contains(got, "sekrit") || ask.head.Get("Authorization") != "" {
			t.Errorf("%s was sent %s", ask.path, got)
		}
	}
}

// The plan comes before the program is downloaded, and anything but yes leaves it all alone.
func TestUpgradeAsksFirst(t *testing.T) { // [dh28m]
	exe, old := installed(t)
	h := newRelHost(t, "["+relJSON("v3.1.0", false)+"]")
	h.publish("v3.1.0", old)
	for _, answer := range []string{"n\n", "\n", ""} {
		a, out := upgradeApp(answer, false, "")
		err := a.upgradeProgram(h.src, exe, runtime.GOOS, runtime.GOARCH)
		if !errors.Is(err, silentExit(1)) {
			t.Errorf("answer %q: %v", answer, err)
		}
		if slices.ContainsFunc(h.asked(), func(ask relAsk) bool { return ask.path == "/dl/v3.1.0/"+h.asset }) {
			t.Errorf("answer %q: downloaded it anyway", answer)
		}
		for _, want := range []string{"Program ......: " + exe, "Installed ....: v3.0.0", "New version ..: v3.1.0", "Going to do:", "Continue? (y|n): [ User aborted. ]"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("answer %q: no %q in %s", answer, want, out)
			}
		}
	}
	if left := filesIn(t, filepath.Dir(exe)); len(left) != 1 {
		t.Errorf("left behind: %q", left)
	}
}

// Whatever is wrong with a download, the old program stays and nothing is left beside it.
func TestUpgradeKeepsTheOldOne(t *testing.T) { // [dh28n]
	const tag, says = "v3.0.1", "gitsby v3.0.1"
	bin, sums := "/dl/"+tag+"/"+assetName(runtime.GOOS, runtime.GOARCH), "/dl/"+tag+"/"+sumsName
	for name, c := range map[string]struct {
		says, want string
		spoil      func(h *relHost, body []byte)
	}{
		"changed after the sums":  {says, "doesn't match", func(h *relHost, body []byte) { h.put(bin, append(slices.Clone(body), 'x')) }},
		"cut short":               {says, "doesn't match", func(h *relHost, body []byte) { h.put(bin, body[:1000]) }},
		"no sums file":            {says, "Couldn't get v3.0.1's SHA256SUMS", func(h *relHost, _ []byte) { h.put(sums, nil) }},
		"no line for it":          {says, "has no line for", func(h *relHost, _ []byte) { h.put(sums, []byte(strings.Repeat("a", 64)+"  gitsby-plan9-amd64\n")) }},
		"no program":              {says, "error: 404", func(h *relHost, _ []byte) { h.put(bin, nil) }},
		"names another version":   {"gitsby v2.9.0", "says it's 'gitsby v2.9.0'", func(*relHost, []byte) {}},
		"names another program":   {"other v3.0.1", "says it's 'other v3.0.1'", func(*relHost, []byte) {}},
		"not a program":           {says, "doesn't run here", func(h *relHost, _ []byte) { h.publish(tag, []byte("<html>sign in</html>")) }},
		"sent on to an http link": {says, "disabled", func(h *relHost, _ []byte) { h.sendOn(bin, "http://127.0.0.1:9/x") }},
	} {
		t.Run(name, func(t *testing.T) {
			exe, old := installed(t)
			t.Setenv("GITSBY_TEST_SAYS", c.says)
			h := newRelHost(t, "["+relJSON(tag, false)+"]")
			h.publish(tag, old)
			c.spoil(h, old)
			a, out := upgradeApp("", true, "")
			err := a.upgradeProgram(h.src, exe, runtime.GOOS, runtime.GOARCH)
			if err == nil || !strings.Contains(strings.Join(strings.Fields(err.Error()), " "), c.want) {
				t.Errorf("got %v, want %q\n%s", err, c.want, out)
			}
			if got, err := os.ReadFile(exe); err != nil || !bytes.Equal(got, old) {
				t.Errorf("the old program changed (%v)", err)
			}
			if left := filesIn(t, filepath.Dir(exe)); len(left) != 1 {
				t.Errorf("left behind: %q", left)
			}
		})
	}
}

// Only a plain version tag, on a published release with this platform's program and its sums, is worth offering.
func TestReleasesDropsTheUnusable(t *testing.T) { // [dh28p]
	list := []string{
		relJSON("v3.0.1", false),
		relJSON("v3.0.2/../../../../evil/repo/releases/download/v1", false),
		relJSON("v3.0.3\x1b[2J", false),
		relJSON("v3.0.4;reboot", false),
		relJSON("nightly", false),
		strings.Replace(relJSON("v3.0.5", false), `"draft":false`, `"draft":true`, 1),
		strings.Replace(relJSON("v3.0.6", false), "ASSET", "gitsby-plan9-amd64", 1),
		strings.Replace(relJSON("v3.0.7", false), sumsName, "notes.txt", 1),
	}
	h := newRelHost(t, "["+strings.Join(list, ",")+"]")
	got, err := h.src.releases(t.Context(), h.asset)
	if err != nil || len(got) != 1 || got[0].Tag != "v3.0.1" {
		t.Errorf("got %+v, %v", got, err)
	}
	h.put("/list", []byte("<html>sign in</html>"))
	if _, err := h.src.releases(t.Context(), h.asset); err == nil {
		t.Error("a page read as a release list")
	}
}

func TestPickRelease(t *testing.T) { // [dh28q]
	list := []ghRelease{{Tag: "v3.0.1"}, {Tag: "v3.0.10"}, {Tag: "v3.0.9"}, {Tag: "v3.2.0"}, {Tag: "v3.3.0-rc.2"}, {Tag: "v3.3.0-rc.10"}, {Tag: "v3.1.5", Prerelease: true}, {Tag: "v4.0.0"}, {Tag: "v2.9.9"}}
	all := releaseRules{true, true, true, true}
	for _, c := range []struct {
		from       string
		rules      releaseRules
		pick, held string
	}{
		{"v3.0.0", defaultRules, "v3.2.0", "v4.0.0"},
		{"v3.0.0", releaseRules{patch: true}, "v3.0.10", "v4.0.0"},
		{"v3.0.0", releaseRules{minor: true}, "v3.2.0", "v4.0.0"},
		{"v3.0.0", releaseRules{minor: true, patch: true, pre: true}, "v3.3.0-rc.10", "v4.0.0"},
		{"v3.0.0", all, "v4.0.0", ""},
		{"v3.2.0", defaultRules, "", "v4.0.0"},
		{"v3.2.0-rc.1", defaultRules, "v3.2.0", "v4.0.0"}, // a candidate goes to its own release
		{"v3.3.0-rc.2", releaseRules{patch: true, pre: true}, "v3.3.0-rc.10", "v4.0.0"},
		{"v4.0.0", all, "", ""},
		{"v5.0.0", all, "", ""},
		{"v3.0.0", releaseRules{}, "", "v4.0.0"},
	} {
		if pick, held := pickRelease(list, c.from, c.rules); pick != c.pick || held != c.held {
			t.Errorf("from %s, %+v: got %q and %q, want %q and %q", c.from, c.rules, pick, held, c.pick, c.held)
		}
	}
	// In semver's own order.
	order := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "v1.0.1"}
	for i, a := range order {
		for j, b := range order {
			if got, want := compareReleases(a, b), min(1, max(-1, i-j)); got != want {
				t.Errorf("compareReleases(%s, %s) = %d, want %d", a, b, got, want)
			}
		}
	}
}

// What a typed version does, and what the run says when it has nothing to do.
func TestUpgradeTarget(t *testing.T) { // [dh28r]
	keepStamp(t)
	list := []ghRelease{{Tag: "v4.0.0"}, {Tag: "v3.0.1-rc.1", Prerelease: true}, {Tag: "v3.0.0"}}
	for _, c := range []struct{ typed, want, says string }{
		{"4.0.0", "v4.0.0", ""},
		{"v3.0.1-rc.1", "v3.0.1-rc.1", ""},
		{"3.0.0", "", "This is v3.0.0 already"},
		{"v2.1.0", "", "older than this one"},
		{"v3.5.0", "", "No release v3.5.0"},
		{"../../evil", "", "is not a version"},
		{"", "", "asked for: gitsby upgrade v4.0.0"},
	} {
		a, out := upgradeApp("", true, c.typed)
		got, err := a.upgradeTarget(list, "v3.0.0")
		if said := out.String() + fmt.Sprint(err); got != c.want || !strings.Contains(said, c.says) {
			t.Errorf("upgrade %q: got %q, said %s", c.typed, got, said)
		}
	}
	a, out := upgradeApp("", true, "")
	if got, err := a.upgradeTarget(list[2:], "v3.0.0"); got != "" || err != nil || !strings.Contains(out.String(), "v3.0.0 is the newest release") {
		t.Errorf("up to date: got %q, %v, %s", got, err, out)
	}
}

// A build from between releases, or from a bare 'go build', has no release to compare to, and asks nobody.
func TestUpgradeRefusesADevBuild(t *testing.T) { // [dh28s]
	keepStamp(t)
	for _, v := range []string{"0.0.0-dev", "3.0.0-rc.1-14-gabc1234", "3.0.0-dirty", "abc1234"} {
		version = v
		a, _ := upgradeApp("", true, "")
		if err := a.cmdUpgrade(); err == nil || !strings.Contains(err.Error(), "development build") {
			t.Errorf("%s: %v", v, err)
		}
	}
}

// Windows' swap, which works anywhere: old leftovers go, and a swap that fails puts the old program back.
func TestSwapAside(t *testing.T) { // [dh28t]
	dir := t.TempDir()
	put := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) } // a missing one reads as ""
	exe := put("gitsby.exe", "old")
	put("gitsby.exe.replaced-abc", "older")
	put("gitsby.exe.bak", "someone's")
	if err := swapAside(put("staged", "new"), exe); err != nil || read(exe) != "new" {
		t.Errorf("%v, program is %q", err, read(exe))
	}
	if got := filesIn(t, dir); !slices.Equal(got, []string{"gitsby.exe", "gitsby.exe.bak"}) {
		t.Errorf("left: %q", got)
	}
	if err := swapAside(filepath.Join(dir, "gone"), exe); err == nil || read(exe) != "new" {
		t.Errorf("a failed swap gave %v and left %q", err, read(exe))
	}
	err := upgradeFailed(t.Context(), &strandedError{errors.New("denied"), "/x/gitsby.exe.replaced-1"}, "v3.0.1", exe).Error()
	if !strings.Contains(err, "gitsby.exe.replaced-1") || strings.Contains(err, "as it was") {
		t.Errorf("stranded: %s", err)
	}
}

// Nothing is staged where it can't be written, and the way round it is named.
func TestUpgradeNeedsAWritableFolder(t *testing.T) { // [dh28v]
	for _, c := range []struct {
		goos      string
		writable  bool
		tag, want string
	}{
		{"linux", true, "", "gitsby upgrade"},
		{"linux", false, "", "sudo gitsby upgrade"},
		{"darwin", false, "v4.0.0", "sudo gitsby upgrade v4.0.0"},
		{"windows", false, "", "gitsby upgrade"},
	} {
		if got := upgradeCommand(c.goos, c.writable, c.tag); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
	if isWindows() || os.Geteuid() == 0 {
		t.Skip("a folder can't be closed to this account by its mode")
	}
	exe, old := installed(t)
	h := newRelHost(t, "["+relJSON("v3.0.1", false)+"]")
	h.publish("v3.0.1", old)
	dir := filepath.Dir(exe)
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- or TempDir can't remove it
	a, _ := upgradeApp("", true, "")
	err := a.upgradeProgram(h.src, exe, runtime.GOOS, runtime.GOARCH)
	if asked := h.asked(); err == nil || !strings.Contains(err.Error(), "sudo gitsby upgrade") || len(asked) != 1 {
		t.Errorf("got %v after asking %v", err, asked)
	}
}

func TestReleaseSourceLimits(t *testing.T) { // [dh28w]
	h := newRelHost(t, "0123456789")
	var b bytes.Buffer
	if err := h.src.copyTo(t.Context(), &b, h.src.list, 9); err == nil || !strings.Contains(err.Error(), "more than 9") {
		t.Errorf("10 bytes over a limit of 9: %v", err)
	}
	if err := h.src.copyTo(t.Context(), &b, h.src.list, 10); err != nil {
		t.Errorf("10 bytes at a limit of 10: %v", err)
	}
	limited := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(limited.Close)
	h.src.extra = trustServer(t, limited)
	if err := h.src.copyTo(t.Context(), &b, limited.URL, 10); err == nil || !strings.Contains(err.Error(), "rate-limiting") {
		t.Errorf("rate limited: %v", err)
	}
	stuck := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(stuck.Close)
	h.src.extra = trustServer(t, stuck)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := h.src.copyTo(ctx, &b, stuck.URL, 10); err == nil || !strings.Contains(err.Error(), "no answer in time") {
		t.Errorf("a server that never answers: %v", err)
	}
	// Someone's own curl settings have no say.
	home := t.TempDir()
	for _, name := range []string{".curlrc", "_curlrc"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("include\nuser-agent = mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CURL_HOME", home)
	fresh := newRelHost(t, "0123456789")
	b.Reset()
	if err := fresh.src.copyTo(t.Context(), &b, fresh.src.list, 10); err != nil || b.String() != "0123456789" || fresh.asked()[0].head.Get("User-Agent") != meName {
		t.Errorf("a .curlrc got in: %v, %q", err, b.String())
	}
	// The real one goes to our repo, over https, and nowhere a setting names.
	src := newReleaseSource()
	if src.list != "https://api.github.com/repos/yottacore/gitsby/releases?per_page=100" || src.fileURL("v3.0.1", "f") != "https://github.com/yottacore/gitsby/releases/download/v3.0.1/f" {
		t.Errorf("list %s, file %s", src.list, src.fileURL("v3.0.1", "f"))
	}
	for platform, want := range map[string]string{"linux/arm64": "gitsby-linux-arm64", "darwin/arm64": "gitsby-darwin-universal", "windows/amd64": "gitsby-windows-amd64.exe", "freebsd/amd64": "gitsby-freebsd-amd64"} {
		goos, goarch, _ := strings.Cut(platform, "/")
		if got := assetName(goos, goarch); got != want {
			t.Errorf("%s: %s", platform, got)
		}
	}
}

// Our SHA-256 against Go's, over every length round a block's edge, written in pieces of any size.
func TestFileSumMatchesGo(t *testing.T) { // [dh29a]
	rng := rand.New(rand.NewPCG(1, 2))
	for n := range 400 {
		if n > 260 {
			n = rng.IntN(1 << 17)
		}
		body := make([]byte, n)
		for i := range body {
			body[i] = byte(rng.Uint32())
		}
		sum := newFileSum()
		for rest := body; len(rest) > 0; {
			k := 1 + rng.IntN(min(len(rest), 5000))
			if wrote, err := sum.Write(rest[:k]); wrote != k || err != nil {
				t.Fatalf("wrote %d of %d, %v", wrote, k, err)
			}
			rest = rest[k:]
		}
		if got, want := sum.hex(), fmt.Sprintf("%x", sha256.Sum256(body)); got != want {
			t.Fatalf("%d bytes: %s, want %s", n, got, want)
		}
	}
}

// The list reader against encoding/json, whole and cut short.
func TestReadReleasesMatchesJSON(t *testing.T) { // [dh298]
	list := `[{"url":"x","author":{"name":"tag_name","draft":true},"tag_name":"v3.0.1","draft":false,"prerelease":true,"body":"a \"tag_name\": \"v9\", b\r\n","assets":[{"name":"a","uploader":{"name":"no"},"size":12},{"size":1,"name":"b\u002dc"}],"x":null},{"assets":[],"tag_name":"v3.0.0","draft":true,"prerelease":false}]`
	type want struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
		Assets     []struct{ Name string }
	}
	for _, text := range []string{list, "[]", " [ ] ", list + "x", "{}", "", `[{"tag_name":7}]`, `[{"draft":"no"}]`} {
		var by []want
		err := json.Unmarshal([]byte(text), &by)
		got, ok := readReleases(text)
		if ok != (err == nil) || (ok && len(got) != len(by)) {
			t.Errorf("%q: read %v, encoding/json says %v", text, ok, err)
			continue
		}
		for i := range by {
			var names []string
			for _, a := range by[i].Assets {
				names = append(names, a.Name)
			}
			if ok && (got[i].Tag != by[i].Tag || got[i].Draft != by[i].Draft || got[i].Prerelease != by[i].Prerelease || !slices.Equal(got[i].assets, names)) {
				t.Errorf("%+v, want %+v", got[i], by[i])
			}
		}
	}
	for n := range len(list) {
		if got, ok := readReleases(list[:n]); ok {
			t.Fatalf("cut at %d, it still read as %+v", n, got)
		}
	}
}
