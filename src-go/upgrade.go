// 'gitsby upgrade': swaps the installed program for a newer release. It takes the same files as the installers and checks them against the same SHA256SUMS. Nothing here runs unasked, and none of it goes near an account's token.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/yottacore/gitsby/internal/kit/buildinfo"
)

const (
	sumsName = "SHA256SUMS"
	// Far bigger than any real reply, so a bad one can't fill memory or the disk.
	maxListBytes   = 16 << 20
	maxSumsBytes   = 1 << 20
	maxBinaryBytes = 200 << 20

	askTimeout      = 30 * time.Second
	downloadTimeout = 15 * time.Minute
)

// releaseSource is where releases come from. Fields, so a test can point it at its own server. There's no setting for it, since whatever it names ends up running as us.
type releaseSource struct {
	list  string   // the release list, as JSON
	files string   // each file is under here, as <tag>/<name>
	extra []string // more curl options, for a test's server
}

func newReleaseSource() releaseSource {
	return releaseSource{
		list:  strings.Replace(homeURL, "https://github.com/", "https://api.github.com/repos/", 1) + "/releases?per_page=100",
		files: homeURL + "/releases/download",
	}
}

// curlArgs: -q goes first, or curl reads ~/.curlrc, where 'insecure' or 'output' would apply here too. Both proto options, so neither a link nor a redirect can drop to http.
var curlArgs = []string{"-q", "--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--proto-redir", "=https", "--max-redirs", "5", "--connect-timeout", "10", "--globoff", "--user-agent", meName}

// copyTo writes what's at url to w, and refuses anything over limit bytes. Through curl, as the installers do it. Go's own client would add 4 MB to the program and 33 MB to the memory of every run (2026110708000101).
func (s releaseSource) copyTo(ctx context.Context, w io.Writer, url string, limit int64) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := toolCmdContext(ctx, "curl", slices.Concat(curlArgs, s.extra, []string{"--url", url})...)
	var said bytes.Buffer
	cmd.Stderr = &said
	body, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	n, copied := io.Copy(w, io.LimitReader(body, limit+1))
	if n > limit || copied != nil {
		cancel() // it may still be sending
	}
	err = cmd.Wait()
	switch {
	case copied != nil:
		return copied
	case n > limit:
		return fmt.Errorf("%s sent more than %d bytes", url, limit)
	case ctx.Err() != nil:
		return fmt.Errorf("timed out waiting for %s", url)
	case err != nil:
		why := cmp.Or(firstLine(said.String()), err.Error())
		// GitHub's own message is in the body, which --fail drops.
		if strings.HasSuffix(why, " 403") || strings.HasSuffix(why, " 429") {
			why += ". GitHub may be rate-limiting this address (60 requests an hour, unauthenticated)"
		}
		return errors.New(why)
	}
	return nil
}

func (s releaseSource) read(ctx context.Context, url string, limit int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	var b strings.Builder
	err := s.copyTo(ctx, &b, url, limit)
	return b.String(), err
}

func (s releaseSource) fileURL(tag, name string) string { return s.files + "/" + tag + "/" + name }

// ghRelease is the part of GitHub's release list this reads. The download links in it aren't read, since links are built from the tag.
type ghRelease struct {
	Tag        string
	Draft      bool
	Prerelease bool
	assets     []string
}

// readReleases reads the whole list or none of it, so one cut short isn't taken for all there is.
func readReleases(text string) ([]ghRelease, bool) {
	j := &jsonScan{s: text}
	var all []ghRelease
	read := j.eat('[') && j.items(']', func() bool {
		var r ghRelease
		ok := j.members(func(key string) (ok bool) {
			switch key {
			case "tag_name":
				r.Tag, ok = j.str()
			case "draft":
				r.Draft, ok = j.truth()
			case "prerelease":
				r.Prerelease, ok = j.truth()
			case "assets":
				return j.eat('[') && j.items(']', func() bool {
					return j.members(func(key string) bool {
						if key != "name" {
							return j.skip(0)
						}
						name, ok := j.str()
						r.assets = append(r.assets, name)
						return ok
					})
				})
			default:
				ok = j.skip(0)
			}
			return ok
		})
		all = append(all, r)
		return ok
	})
	j.ws()
	return all, read && j.i == len(j.s)
}

// members reads one object, a call of value for each key.
func (j *jsonScan) members(value func(key string) bool) bool {
	return j.eat('{') && j.items('}', func() bool {
		key, ok := j.str()
		return ok && j.eat(':') && value(key)
	})
}

func (j *jsonScan) truth() (value, ok bool) {
	said := j.lit()
	return said == "true", said == "true" || said == "false"
}

// releases asks for the releases that have asset and a SHA256SUMS. A tag goes in a URL, a command to paste and a line on screen, so one that isn't a plain version is dropped here.
func (s releaseSource) releases(ctx context.Context, asset string) ([]ghRelease, error) {
	text, err := s.read(ctx, s.list, maxListBytes)
	if err != nil {
		return nil, err
	}
	all, ok := readReleases(text)
	if !ok {
		return nil, errors.New("the reply isn't a list of releases")
	}
	var usable []ghRelease
	for _, r := range all {
		if !r.Draft && slices.Contains(r.assets, asset) && slices.Contains(r.assets, sumsName) && releaseVersionOK(strings.TrimPrefix(r.Tag, "v")) {
			usable = append(usable, r)
		}
	}
	return usable, nil
}

var sumLineRE = regexp.MustCompile(`^([0-9a-fA-F]{64})[ \t]+\*?(\S+)$`)

// sumFor is the hash a SHA256SUMS gives name, read the way the installers read it.
func sumFor(sums, name string) string {
	for _, line := range splitLines(sums) {
		if m := sumLineRE.FindStringSubmatch(line); m != nil && m[2] == name {
			return strings.ToLower(m[1])
		}
	}
	return ""
}

// assetName is the release file for a platform, as release.bash names them.
func assetName(goos, goarch string) string {
	switch goos {
	case "darwin":
		goarch = "universal"
	case "windows":
		goarch += ".exe"
	}
	return meName + "-" + goos + "-" + goarch
}

// releaseRules are the kinds of release taken without being named.
type releaseRules struct{ major, minor, patch, pre bool }

var defaultRules = releaseRules{minor: true, patch: true}

// takes says whether the rules allow going from version 'from' to r. A candidate's own full release counts as a patch.
func (rules releaseRules) takes(from string, r ghRelease) bool {
	m, n := releaseTagRE.FindStringSubmatch(from), releaseTagRE.FindStringSubmatch(r.Tag)
	if m == nil || n == nil || (r.isPre() && !rules.pre) {
		return false
	}
	switch {
	case m[1] != n[1]:
		return rules.major
	case m[3] != n[3]:
		return rules.minor
	}
	return rules.patch
}

func (r ghRelease) isPre() bool {
	m := releaseTagRE.FindStringSubmatch(r.Tag)
	return r.Prerelease || (m != nil && m[6] != "")
}

// compareReleases is tagNewer, and then semver's order for 2 candidates of one version, which tagNewer leaves to git.
func compareReleases(a, b string) int {
	switch {
	case tagNewer(a, b):
		return 1
	case tagNewer(b, a):
		return -1
	}
	parts := func(tag string) []string {
		m := releaseTagRE.FindStringSubmatch(tag)
		if m == nil || m[6] == "" {
			return nil
		}
		return strings.Split(m[6][1:], ".")
	}
	pa, pb := parts(a), parts(b)
	for i := range min(len(pa), len(pb)) {
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		c := strings.Compare(pa[i], pb[i])
		switch {
		case errA == nil && errB == nil:
			c = cmp.Compare(na, nb)
		case errA == nil:
			c = -1
		case errB == nil:
			c = 1
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(pa), len(pb))
}

// pickRelease is the newest release past 'from' that the rules take. held is an even newer one that they don't take, so a run can name it.
func pickRelease(list []ghRelease, from string, rules releaseRules) (pick, held string) {
	for _, r := range list {
		if compareReleases(r.Tag, from) <= 0 {
			continue
		}
		best := &held
		if rules.takes(from, r) {
			best = &pick
		}
		if *best == "" || compareReleases(r.Tag, *best) > 0 {
			*best = r.Tag
		}
	}
	if pick != "" && held != "" && compareReleases(held, pick) < 0 {
		held = ""
	}
	return pick, held
}

// installedProgram is the file this run came from, past any link to it.
func installedProgram() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if target, err := filepath.EvalSymlinks(exe); err == nil {
		exe = target
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s isn't a plain file", exe)
	}
	return exe, nil
}

// folderWritable tries it, since neither Windows nor a read-only mount shows in the mode bits.
func folderWritable(dir string) bool {
	f, err := os.CreateTemp(dir, stagedPrefix+"*")
	if err != nil {
		return false
	}
	_ = f.Close()           // nothing was written
	_ = os.Remove(f.Name()) // #nosec G703 -- made a moment ago, by us
	return true
}

const stagedPrefix = "." + meName + ".upgrade-"

// upgradeCommand is what someone types to upgrade a program they may or may not be able to write. tag may be empty.
func upgradeCommand(goos string, writable bool, tag string) string {
	var words []string
	if tag != "" {
		words = []string{tag}
	}
	if writable || goos == "windows" {
		return pasteLine(goos, meName+" upgrade", words...)
	}
	return pasteLine(goos, "sudo "+meName+" upgrade", words...)
}

func (a *app) cmdUpgrade() error {
	if !buildinfo.IsRelease(version) {
		return refusalBlock("This is a development build, so there's no telling which releases are newer.", [][]string{
			noteLines("Fix", "To go to a release, run the installer:", "  "+homeURL+"#install"),
		}, nil)
	}
	// For its 'updates' settings, so this goes to the release the startup check named.
	if err := a.cfg.load(a.opt); err != nil {
		return err
	}
	a.reportMigration()
	exe, err := installedProgram()
	if err != nil {
		return usageWrapf(err, "Can't tell which file to replace")
	}
	return a.upgradeProgram(newReleaseSource(), exe, runtime.GOOS, runtime.GOARCH)
}

// upgradeProgram is cmdUpgrade with everything a test has to choose passed in.
func (a *app) upgradeProgram(src releaseSource, exe, goos, goarch string) error {
	// So Ctrl+C part way through a download still takes the staged file with it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	asset, from := assetName(goos, goarch), "v"+strings.TrimPrefix(version, "v")
	list, err := src.releases(ctx, asset)
	if err != nil {
		return usageWrapf(err, "Couldn't get the list of releases")
	}
	tag, err := a.upgradeTarget(list, from)
	if err != nil || tag == "" {
		return err
	}
	if !folderWritable(filepath.Dir(exe)) {
		fix := noteLines("Fix", "Run it as an administrator:", "  "+upgradeCommand(goos, false, a.cmd.arg))
		if goos == "windows" {
			fix = noteLines("Fix", "In a terminal opened as administrator:", "  "+upgradeCommand(goos, false, a.cmd.arg))
		}
		return refusalBlock("Can't write to the folder "+meName+" is installed in. Nothing was done.", [][]string{noteLines("File", exe), fix}, nil)
	}
	sums, err := src.read(ctx, src.fileURL(tag, sumsName), maxSumsBytes)
	if err != nil {
		return usageWrapf(err, "Couldn't get %s's %s, so the download can't be checked", tag, sumsName)
	}
	want := sumFor(sums, asset)
	if want == "" {
		return usagef("%s's %s doesn't list %s, so the download can't be checked. Nothing was done.", tag, sumsName, asset)
	}

	a.out.clean("Program ......: " + exe)
	a.out.clean("Installed ....: " + from)
	a.out.clean("New version ..: " + tag)
	a.out.clean("Notes ........: " + homeURL + "/releases/tag/" + tag)
	a.out.clean("")
	a.out.clean("Going to do:")
	a.out.clean(planPad + "Download " + asset + " from " + strings.TrimPrefix(homeURL, "https://"))
	a.out.clean(planPad + "Check it against the release's " + sumsName + ", and make sure it runs")
	a.out.clean(planPad + "Replace the program with it")
	if !a.opt.quiet {
		a.out.clean("")
		if !a.out.confirm("Continue? (y|n): ") {
			a.out.status("User aborted.")
			a.out.clean("")
			return silentExit(1)
		}
	}
	a.out.clean("")
	a.out.status("Downloading " + asset + " ...")
	if err := src.install(ctx, tag, asset, want, exe); err != nil {
		return upgradeFailed(ctx, err, tag, exe)
	}
	a.out.statusNotes("Upgraded to "+tag+".", noteLines("File", exe))
	a.out.status("")
	a.out.status("Done.")
	a.out.clean("")
	return nil
}

// strandedError is a swap that failed halfway, with the old program left under another name.
type strandedError struct {
	cause error
	aside string
}

func (e *strandedError) Error() string { return e.cause.Error() }

func (e *strandedError) Unwrap() error { return e.cause }

func upgradeFailed(ctx context.Context, err error, tag, exe string) error {
	why := err.Error()
	if ctx.Err() != nil {
		why = "It was interrupted."
	}
	notes := [][]string{noteLines("File", exe), noteLines("Why", why), noteLines("Kept", "The installed program wasn't changed.")}
	var stranded *strandedError
	if errors.As(err, &stranded) {
		notes[2] = noteLines("Fix", "The old program is still here. Rename it to "+filepath.Base(exe)+":", "  "+stranded.aside)
	}
	return refusalBlock("Couldn't upgrade to "+tag+".", notes, err)
}

// upgradeTarget is the release to go to, the typed one or the newest the rules take. Empty with no error means there's nothing to do, and it said so.
func (a *app) upgradeTarget(list []ghRelease, from string) (string, error) {
	if typed := a.cmd.arg; typed != "" {
		ver := strings.TrimPrefix(typed, "v")
		if !releaseVersionOK(ver) {
			return "", usageOf("upgrade").refuse("'" + typed + "' is not a version.")
		}
		switch c := compareReleases(ver, from); {
		case c == 0:
			a.nothingToUpgrade("This is " + from + " already; nothing to do.")
			return "", nil
		case c < 0:
			return "", usagef("%s is older than %s, which is installed, and 'upgrade' never goes back. To install an older release, give its tag to the installer: %s#install", typed, from, homeURL)
		}
		for _, r := range list {
			if strings.TrimPrefix(r.Tag, "v") == ver {
				return r.Tag, nil
			}
		}
		return "", usagef("There's no release %s with a program for this platform.", typed)
	}
	pick, held := pickRelease(list, from, a.cfg.releaseRules())
	if held != "" {
		a.out.clean("Also out .....: " + held + ". To install it: " + pasteLine(runtime.GOOS, meName+" upgrade", held))
	}
	if pick == "" {
		said := from + " is the newest release; nothing to do."
		if held != "" {
			said = "Nothing else is newer than " + from + "; nothing to do."
		}
		a.nothingToUpgrade(said)
	}
	return pick, nil
}

func (a *app) nothingToUpgrade(said string) {
	a.out.status(said)
	a.out.clean("")
}

// install downloads the release's file beside exe, and swaps it in only once its hash matches and it runs. It's put there because a rename is atomic only on one filesystem.
func (s releaseSource) install(ctx context.Context, tag, asset, want, exe string) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	old, err := os.Stat(exe)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(exe), stagedPrefix+"*"+filepath.Ext(asset))
	if err != nil {
		return err
	}
	staged := f.Name()
	defer func() { _ = os.Remove(staged) }() // gone already when the swap worked
	hash := newFileSum()
	err = s.copyTo(ctx, io.MultiWriter(f, hash), s.fileURL(tag, asset), maxBinaryBytes)
	if err == nil {
		err = f.Sync() // or a crash after the rename can leave an empty program
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	if got := hash.hex(); got != want {
		return fmt.Errorf("%s doesn't match the release's %s, so the download is corrupted or was tampered with", asset, sumsName)
	}
	if err := likeOld(staged, old); err != nil {
		return err
	}
	if err := runsAs(ctx, staged, tag); err != nil {
		return err
	}
	if isWindows() {
		return swapAside(staged, exe)
	}
	return os.Rename(staged, exe)
}

// runsAs has the new program name its version, so one that can't run here never replaces one that can.
func runsAs(ctx context.Context, file, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	out, err := toolCmdContext(ctx, file, "--version").Output()
	if err != nil {
		return fmt.Errorf("the download matches its checksum, but doesn't run here: %w", err)
	}
	if words := strings.Fields(string(out)); len(words) < 2 || words[0] != meName || strings.TrimPrefix(words[1], "v") != strings.TrimPrefix(tag, "v") {
		return fmt.Errorf("the download says it's '%s', not %s", firstLine(string(out)), tag)
	}
	return nil
}

// swapAside is the rename for Windows, which won't replace a running program but will rename one. The old one can't be deleted while it runs, so it gets the name install.ps1 uses, and the next upgrade or install deletes it.
func swapAside(staged, exe string) error {
	const mark = ".replaced-"
	dir, base := filepath.Split(exe)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), base+mark) && e.Type().IsRegular() {
				_ = os.Remove(filepath.Join(dir, e.Name())) // one still running stays for next time
			}
		}
	}
	aside := exe + mark + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.Rename(exe, aside); err != nil {
		return err
	}
	if err := os.Rename(staged, exe); err != nil {
		if os.Rename(aside, exe) != nil {
			return &strandedError{err, aside}
		}
		return err
	}
	_ = os.Remove(aside) // fails while it's running, as it usually is
	return nil
}
