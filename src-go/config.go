// The accounts config: discovery, folder matching, and the reader for the old
// flat 'key = value' layout. The current layout is SHCL, read and written through
// the shcl module in shcl.go; the flat reader stays so a file written for the
// scripted builds keeps working until something rewrites it.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"

	shcl "github.com/yottacore/shcl/source/go/v3"
)

type acctRule struct {
	match   string // canonical folder, or a canonical run of folder names
	acct    string
	written string // the value as the file has it, for display
}

// config is one parsed accounts file. Zero accounts and no file are the ordinary
// single-account case, not an error.
type config struct {
	loaded   bool
	values   map[string]string
	paths    []acctRule      // 'path' rules: absolute folder claims only; anything else is in unknown
	segments []acctRule      // 'pathContains' rules: machine-free folder-name runs
	unknown  []string        // named but not understood - reported, never silent
	badHost  map[string]bool // accounts whose 'host' was ignored, which then bank nowhere
	order    []string        // accounts in declaration order, for ones with keys but no folder rule
	file     string          // named by the identity block when the file held keys nothing reads
	doc      *shcl.Document  // the file as parsed, for 'account set' to edit; nil for a flat file or none
	flat     bool            // the old 'key = value' layout: read as it always was, rewritten by the first edit
	raw      string          // the file as read, so an edit can tell it changed since

	migration *formatMigration // set when the file was in an older SHCL format
	newer     int              // the SHCL format the file names, when newer than this build's; 0 otherwise
	newerSaid bool
}

func isWindows() bool { return runtime.GOOS == "windows" }

// homeDir is where '~' points. HOME first, so a shell that sets one wins - on
// Windows that is the MSYS spelling, and the drive-letter fold below only knows
// what to do with the path it is handed. Nothing sets HOME on native Windows,
// where every '~' in a config file was expanding to nothing at all.
func homeDir() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// The ways a config value can start at the home folder. All three mean the same
// folder on every platform, so one file synced between Windows and Linux applies
// on both. A closed set, expanded here and never by a shell: these values end up
// in commands git hands to one.
var homePrefixes = []string{"~", "${HOME}", "%USERPROFILE%"}

// homeRest splits a home prefix off p, giving what follows it. Only a whole prefix
// counts: '~work' is another user's home to git, and '${HOME}x' is a typo.
func homeRest(p string) (string, bool) {
	for _, prefix := range homePrefixes {
		if len(p) < len(prefix) {
			continue
		}
		// Windows reads variable names in any case, and that is where this one is typed.
		head := p[:len(prefix)]
		if head != prefix && (prefix[0] != '%' || !strings.EqualFold(head, prefix)) {
			continue
		}
		if rest := p[len(prefix):]; rest == "" || rest[0] == '/' || rest[0] == '\\' {
			return rest, true
		}
	}
	return "", false
}

// expandHome resolves a leading home prefix in a path from the config file.
// Unresolvable is left as typed: a path starting with a literal '~' matches nothing
// and reads as the typo it is, where an empty expansion would name somewhere real -
// '${HOME}/dev' as '/dev'.
func expandHome(p string) string {
	rest, ok := homeRest(p)
	if !ok {
		return p
	}
	home := homeDir()
	if home == "" {
		return p
	}
	return home + rest
}

// sshKeyArg is a config 'sshkey' as it goes into the ssh command git runs. A home
// prefix goes in as '~', which the shell expands without splitting a home that has
// a space in it, and a backslash as '/', which the shell would otherwise eat.
func sshKeyArg(value string) string {
	if rest, ok := homeRest(value); ok {
		value = "~" + rest
	}
	return strings.ReplaceAll(value, `\`, "/")
}

// sshKeyCommand is the ssh command for an account's key, for GIT_SSH_COMMAND and
// for core.sshCommand alike. IdentitiesOnly, or ssh offers every key the agent
// has and the server picks the first that authenticates - on a two-account
// machine a coin toss.
func sshKeyCommand(value string) string {
	return "ssh -i " + sshKeyArg(value) + " -o IdentitiesOnly=yes"
}

var (
	msysDriveRE = regexp.MustCompile(`^/([A-Za-z])(/.*)?$`)
	driveRootRE = regexp.MustCompile(`^[A-Za-z]:/$`)
	slashRunRE  = regexp.MustCompile(`/{2,}`)
	// A drive root or a share. 'C:work' and '/work' are left out on purpose: both
	// mean something different depending on the current drive or directory.
	winAbsFolderRE = regexp.MustCompile(`^(?:[A-Za-z]:/|//[^/]+/[^/]+)`)
)

// pathSpelling is the part of canonPath that touches no disk: forward slashes, '~'
// expanded, and the MSYS drive folded. The absolute test reads this form too, so
// the test and the matcher cannot disagree about how a path is spelled.
func pathSpelling(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = expandHome(p)
	if isWindows() {
		// Fold the drive letter BEFORE asking the filesystem: '/c/x' means nothing
		// to a native build, and asking first is the bug the PowerShell port had.
		if m := msysDriveRE.FindStringSubmatch(p); m != nil {
			tail := m[2]
			if tail == "" {
				tail = "/"
			}
			p = m[1] + ":" + tail
		}
	}
	return p
}

// isAbsFolderFor says whether p, already in pathSpelling form, names one folder
// wherever a command runs. Takes the platform, so both answers are testable
// from either.
func isAbsFolderFor(goos, p string) bool {
	if goos == "windows" {
		return winAbsFolderRE.MatchString(p)
	}
	return strings.HasPrefix(p, "/")
}

// folderRuleProblem says why a 'path' value can't be a folder rule, or "". A relative
// one has nothing to be relative to in a file. String work only, since resolveLinks
// reads the disk.
func folderRuleProblem(value string) string {
	// Slashes folded again after the '~': a native Windows home comes back as
	// 'C:\Users\x', which the drive test would otherwise read as no drive at all.
	if value == "" || isAbsFolderFor(runtime.GOOS, strings.ReplaceAll(pathSpelling(value), `\`, "/")) {
		return ""
	}
	if _, ok := homeRest(value); ok {
		return ruleNoHome
	}
	switch {
	case strings.HasPrefix(value, "~"):
		// git expands '~name' to that user's home, and gitsby does not, so the two
		// would read the rule differently.
		return ruleOtherHome
	case strings.HasPrefix(value, "$") || strings.HasPrefix(value, "%"):
		// Said by name: "not an absolute folder" about '$HOME/dev' reads as a bug.
		return ruleOtherVar
	}
	return ruleNotAbsolute
}

// Why a 'path' value is not a folder rule, as the ignored list says it. A
// 'tokenfile' or 'sshkey' is held to the same test, and fileNotAbsolute names it.
const (
	ruleNotAbsolute = "not an absolute folder"
	fileNotAbsolute = "not an absolute path"
	ruleNoHome      = "no home folder on this machine"
	ruleOtherHome   = "only a bare '~' is expanded"
	ruleOtherVar    = "only '~', '${HOME}' and '%USERPROFILE%' are expanded"
)

// canonPath gives a directory one spelling, so a config written on one machine
// matches the same tree on another, and so a rule and the folder it claims are
// compared on the same terms.
func canonPath(p string) string {
	if p == "" {
		return ""
	}
	p = pathSpelling(p)
	// resolveLinks folds a doubled slash only when part of the path exists. A
	// leading pair stays, since it names a UNC share.
	lead := ""
	if strings.HasPrefix(p, "//") {
		lead = "/"
	}
	p = lead + slashRunRE.ReplaceAllString(p, "/")
	p = resolveLinks(p)
	if isWindows() {
		p = strings.ToLower(p)
	}
	for strings.HasSuffix(p, "/") && p != "/" && !driveRootRE.MatchString(p) {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// resolveLinks settles symlink and junction spellings through the nearest ancestor that
// exists, since a clone target need not exist. Every platform, since rev-parse answers
// with the real path and a rule typed through a link never matched. Junctions only
// resolve because of the godebug pair in go.mod.
func resolveLinks(p string) string {
	head, tail := p, ""
	for head != "" && strings.Contains(head, "/") {
		if fi, err := os.Stat(head); err == nil && fi.IsDir() {
			break
		}
		if tail == "" {
			tail = head[strings.LastIndex(head, "/")+1:]
		} else {
			tail = head[strings.LastIndex(head, "/")+1:] + "/" + tail
		}
		head = head[:strings.LastIndex(head, "/")]
	}
	// A walk that climbs to the drive stops at its root. A bare 'C:' is the current
	// directory on that drive, which EvalSymlinks answers as 'C:.', so a rule for a
	// folder not made yet came out as 'c:./work' - and git reads that as relative.
	if isWindows() && tail != "" && len(head) == 2 && head[1] == ':' {
		head += "/"
	}
	if fi, err := os.Stat(head); err != nil || !fi.IsDir() {
		return p
	}
	resolved, err := filepath.EvalSymlinks(head)
	if err != nil || resolved == "" {
		return p
	}
	resolved = strings.ReplaceAll(resolved, "\\", "/")
	if tail == "" {
		return resolved
	}
	return strings.TrimRight(resolved, "/") + "/" + tail
}

// absDir is a typed folder in full as a folder rule sees it, from the same typedAbs the clone's File line uses, so the account and the clone agree on where it goes.
func absDir(p string) string {
	if p == "" {
		return ""
	}
	full, err := typedAbs(p)
	if err != nil {
		return canonPath(p)
	}
	// '..' has to go before a rule sees it, or a destination reached by climbing out of one tree still reads as a folder inside it. Abs cleans it.
	return canonPath(filepath.ToSlash(full))
}

// typedAbs is where git puts a folder typed on its command line: filepath.Abs of the path as typed, so on Windows \foo is on the current drive's root and C:foo in that drive's current folder. Nothing is folded first, since git folds neither '~' nor an MSYS '/j/x', which is the current drive's \j\x and not drive J (2026120313540293).
func typedAbs(p string) (string, error) {
	// Native separators, since wine reads a /-led path as a Unix one, on Z:.
	return filepath.Abs(filepath.FromSlash(p))
}

// canonSegment folds a 'pathContains' run of folder names the same way canonPath
// folds a path, so the two are compared on the same terms. No filesystem involved:
// the whole point is that this rule names no machine.
func canonSegment(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.Trim(s, "/")
	if isWindows() {
		s = strings.ToLower(s)
	}
	return s
}

// resolveConfigFile picks the first candidate that exists, or nothing. A typed --config
// must exist, even empty; an empty GITSBY_CONFIG counts as unset.
func (o options) resolveConfigFile() (string, error) {
	if o.configGiven {
		switch {
		case o.configFile == "":
			return "", usageSubf("--config was given an empty file name.")
		case !pathExists(o.configFile):
			return "", configFileRefusal("No readable config file.", o.configFile)
		case !isRegularFile(o.configFile):
			return "", configFileRefusal("--config names something that isn't a file.", o.configFile)
		case readsThrough(o.configFile) != nil:
			return "", configFileRefusal("No readable config file.", o.configFile)
		}
		return o.configFile, nil
	}
	if env := os.Getenv("GITSBY_CONFIG"); env != "" {
		switch {
		case !pathExists(env):
			return "", configFileRefusal("GITSBY_CONFIG names a file that can't be read.", env)
		case !isRegularFile(env):
			return "", configFileRefusal("GITSBY_CONFIG names something that isn't a file.", env)
		case readsThrough(env) != nil:
			return "", configFileRefusal("GITSBY_CONFIG names a file that can't be read.", env)
		}
		return env, nil
	}
	for _, c := range configCandidates() {
		// A discovered candidate is skipped rather than refused - unlike one named
		// explicitly, nobody asserted it was there. One that is there and can't be
		// used is skipped for reads too; only 'account set' refuses on it, since its
		// create would replace or hide it.
		if state, _, _ := probeConfigCandidate(c); state == candidateUsable {
			return c, nil
		}
	}
	return "", nil
}

// configCandidates lists where an accounts file can live, best first, for both reading
// and creating. XDG_CONFIG_HOME isn't read on Windows. '~/.config' comes last, where
// v2.1.0 kept it.
func configCandidates() []string {
	return configCandidatesFor(runtime.GOOS, os.Getenv("XDG_CONFIG_HOME"), os.Getenv("APPDATA"), homeDir())
}

// configCandidatesFor takes its inputs rather than reading them, so the two orders
// this machine can never produce are still testable from it.
func configCandidatesFor(goos, xdgConfigHome, appData, home string) []string {
	// The platform's own separator, since the OS quotes the path back in its errors.
	// A Windows one built with '/' read 'AppData\Roaming/gitsby/config.shcl' there.
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	under := func(base string, parts ...string) string {
		return base + sep + strings.Join(parts, sep)
	}
	var out []string
	switch goos {
	case "windows":
		if appData != "" {
			out = append(out, under(appData, "gitsby", "config.shcl"))
		}
	case "darwin":
		if home != "" {
			out = append(out, under(home, "Library", "Application Support", "gitsby", "config.shcl"))
		}
	default:
		if xdgConfigHome != "" {
			out = append(out, under(xdgConfigHome, "gitsby", "config.shcl"))
		}
	}
	if home != "" {
		out = append(out, under(home, ".config", "gitsby", "config.shcl"))
	}
	return out
}

// defaultConfigFile is where an accounts file goes when there isn't one yet: the
// first place 'load' would look, so the file this writes is the file the next run
// finds. Empty where the machine offers nowhere at all.
func defaultConfigFile() string {
	if c := configCandidates(); len(c) > 0 {
		return c[0]
	}
	return ""
}

// nativePath spells a path gitsby worked out the way the platform does. Display only,
// and a no-op off Windows. Paths from the config file print as written.
func nativePath(p string) string {
	if !isWindows() {
		return p
	}
	return windowsPath(p)
}

// windowsPath is nativePath's conversion on its own, so it can be exercised
// anywhere. The drive letter is folded up as well as the separators: 'c:' beside
// 'C:' reads as a different disk, which is the whole complaint.
func windowsPath(p string) string {
	if p == "" {
		return p
	}
	p = strings.ReplaceAll(p, "/", `\`)
	if len(p) >= 2 && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + p[1:]
	}
	return p
}

func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// dirEmpty errs toward "empty": an unreadable directory lists nothing, same as
// the scripts' 'ls -A', and whatever comes next fails on its own terms.
func dirEmpty(p string) bool {
	entries, err := os.ReadDir(p)
	return err != nil || len(entries) == 0
}

func isRegularFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func isReadableFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	// Opened only to probe readability; nothing was written, so Close has nothing to say.
	_ = f.Close()
	return true
}

// candidateState is what is at one place an accounts file can live. Kept apart
// because "nothing there" and "something there that can't be read" call for
// opposite answers from a command that would create the file.
type candidateState int

const (
	candidateAbsent     candidateState = iota // no such file, or a path through a file
	candidateUsable                           // a regular file that reads to the end
	candidateUnreadable                       // a regular file that does not
	candidateBrokenLink                       // a link to nothing
	candidateNotFile                          // a folder, pipe, socket or device
	candidateUnknown                          // the lookup failed, so a file may be there
)

// probeConfigCandidate says what is at p. The FileInfo is there for a caller that
// needs to say what kind of thing is in the way; the error is the one that decided.
func probeConfigCandidate(p string) (candidateState, os.FileInfo, error) {
	if _, err := os.Lstat(p); err != nil {
		if nothingThere(err) {
			return candidateAbsent, nil, err
		}
		return candidateUnknown, nil, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		if nothingThere(err) {
			return candidateBrokenLink, nil, err
		}
		return candidateUnknown, nil, err
	}
	if !fi.Mode().IsRegular() {
		return candidateNotFile, fi, nil
	}
	if err := readsThrough(p); err != nil {
		return candidateUnreadable, fi, err
	}
	return candidateUsable, fi, nil
}

// nothingThere is a lookup failure that proves the absence. Anything else, a folder
// that can't be searched most often, leaves a file there as likely as not.
func nothingThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// readsThrough reads a file to the end and drops the bytes. An open proves less than
// it looks: some files open and then fail on the first read.
func readsThrough(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, f)
	// Only read from, so Close has nothing to add.
	_ = f.Close()
	return err
}

// The byte-order mark a Windows editor writes at the top of a file it saves.
const utf8BOM = "\ufeff"

var acctNameOK = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// What a hostname or a git host login may contain. Deliberately narrower than either
// spec allows: these two reach a shell through the credential helper, and nothing
// legitimate is being excluded.
var hostWordOK = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Characters a shell would act on rather than pass through as part of a path.
// '~' is deliberately absent: the shell expands it, and '~/.ssh/id_ed25519' is
// how everyone writes a key path.
const sshKeyShellChars = " \t\n\r\"'\\$;&|<>()*?![]{}" + "`"

// load reads the config once. A discovered file that cannot be read is the same as
// no file: nobody asserted it was there, and every account path degrades to gh's
// own. A named one is refused, as one that won't open is.
func (c *config) load(o options) error {
	if c.loaded {
		return nil
	}
	c.loaded = true
	file, err := o.resolveConfigFile()
	if err != nil {
		return err
	}
	if file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		switch {
		case o.configGiven:
			return configFileRefusal("No readable config file.", file)
		case os.Getenv("GITSBY_CONFIG") != "":
			return configFileRefusal("GITSBY_CONFIG names a file that can't be read.", file)
		}
		return nil
	}
	// Only once read: a file recorded with no document behind it crashed the edit.
	c.file, c.raw = file, string(data)
	// A Windows editor's byte-order mark, or the first key reads as unknown under a name
	// that looks valid.
	text := strings.TrimPrefix(string(data), utf8BOM)
	if isFlatConfig(text) {
		// A v2.1.0 file is converted the way a 2.x one is. Read as it is where
		// that can't be done, or where a line is not one v2.1.0 could read.
		if wholeFlat(text) {
			converted := flatToSHCL(text)
			c.migration = &formatMigration{kind: oldFlat}
			// Kept flat where any setting would read differently converted, such as a byte that isn't UTF-8.
			if bad := flatReadingDiffers(text, converted); bad > 0 {
				c.migration.why = fmt.Sprintf("line %d reads one way in the old format and another in the new", bad)
				c.migration.fix = fmt.Sprintf("Retype the value on line %d, then run this again.", bad)
			} else {
				replaceOldFormat(file, string(data), converted, c.migration)
			}
			if c.migration.done {
				c.raw = converted
				// Only Strict can fail: Standard skips and diagnoses a bad line, keeping the rest.
				doc, _ := shcl.ParseKeepLines(converted, shcl.Standard)
				c.loadDoc(converted, doc)
				return nil
			}
		}
		c.flat = true
		c.loadFlat(text)
		return nil
	}
	if v, ok := shcl.FormatVersion(text); ok && v > shcl.FormatMajor {
		// Read by this build's rules, which is all it has, and never rewritten: the
		// module refuses the save, and nothing here may write it some other way.
		c.newer = v
	} else if from := oldFormat(text); from > 0 {
		converted, m, bad := convert2x(string(data))
		c.migration = &formatMigration{kind: oldMajor, from: from, changed: changedLines(string(data), m.Text), lost: m.Lost}
		if bad > 0 {
			c.migration.why = fmt.Sprintf("line %d reads one way in the old format and another in the new", bad)
			c.migration.readNew = true
			c.migration.fix = fmt.Sprintf("Put the value on line %d in quotes, then run this again.", bad)
		} else {
			replaceOldFormat(file, string(data), converted, c.migration)
		}
		if c.migration.done {
			c.raw = converted
		}
		// Read as converted either way, so the values are the ones the file meant.
		data = []byte(converted)
	} else if fi, err := os.Stat(file); err == nil && fromOldPin(fi.ModTime()) {
		// A Format 3 file last written while the earlier module was in use is
		// from it, and its double-quoted escapes v3 reads as text. The time is
		// read before anything writes the file, since a write moves it.
		if converted, n := oldPinRespelled(string(data)); n > 0 {
			c.migration = &formatMigration{kind: oldPinned, changed: n}
			replaceOldFormat(file, string(data), converted, c.migration)
			if c.migration.done {
				c.raw = converted
			}
			data = []byte(converted)
		}
	}
	// The whole file, mark and all: the module takes the mark off for the read and
	// keeps the text, so 'account set' writes back every line it didn't edit.
	// Only Strict can fail: Standard skips and diagnoses a bad line, keeping the rest.
	doc, _ := shcl.ParseKeepLines(string(data), shcl.Standard)
	c.loadDoc(string(data), doc)
	return nil
}

// flatLine is one line of the old layout, read the one way all three of its
// readers need: the load, the conversion, and the conversion's look ahead.
type flatLine struct {
	text    string // the line without its indent
	note    bool   // blank, or a comment
	setting bool   // has an '='; key and raw are set only then
	key     string // lower case, as every lookup spells it
	raw     string // the value as typed, comment and quotes included
}

// flatSpace is the ASCII spaces both v2.1.0 builds trimmed, less the line ends: bash's [[:space:]] in the C locale, and PowerShell's Trim and \s. PowerShell also trimmed Unicode spaces, where bash kept them.
const flatSpace = " \t\v\f"

// flatLines splits the old layout into lines. A file written on Windows reads
// the same on Linux.
func flatLines(text string) []flatLine {
	lines := splitLines(text)
	out := make([]flatLine, 0, len(lines))
	for _, line := range lines {
		text := strings.TrimLeft(line, flatSpace)
		if text == "" || strings.HasPrefix(text, "#") {
			out = append(out, flatLine{text: text, note: true})
			continue
		}
		key, raw, found := strings.Cut(text, "=")
		if !found {
			out = append(out, flatLine{text: text})
			continue
		}
		out = append(out, flatLine{
			text:    text,
			setting: true,
			key:     strings.ToLower(strings.TrimRight(key, flatSpace)),
			raw:     strings.TrimLeft(raw, flatSpace),
		})
	}
	return out
}

// wholeFlat is true for a file v2.1.0 could read whole: every line blank, a
// comment, or 'key = value' with a key it took, and no Format line or 2.x footer.
// Any other line keeps the file as it is, where the ignored list names that line.
func wholeFlat(text string) bool {
	if _, ok := shcl.FormatVersion(text); ok || oldFormat(text) > 0 {
		return false
	}
	for _, line := range flatLines(text) {
		if line.note {
			continue
		}
		if _, _, ok := splitAccountKey(line.key); !line.setting || (!ok && line.key != "protocol") {
			return false
		}
	}
	return true
}

// acctKey is one single-valued setting of one account, which either layout may
// give more than once.
type acctKey struct{ acct, field string }

// loadFlat reads the old layout: flat 'key = value' lines, '#' comments, blank
// lines ignored. The reader the scripted builds had, kept as it was.
func (c *config) loadFlat(text string) {
	// A key given twice is read from its last line, and the earlier lines that said
	// something else are listed, the same as in the current layout.
	var protocols []binding
	given := map[acctKey][]binding{}
	var keys []acctKey
	for n, line := range flatLines(text) {
		if line.note {
			continue
		}
		if !line.setting {
			c.unknown = append(c.unknown, line.text)
			continue
		}
		key, value := line.key, parseConfigValue(line.raw)
		if key == "" {
			continue
		}
		// An account name becomes a file name under the include directory, so hold
		// it to characters that cannot climb out of there. A stray slash is an
		// ordinary typo, and 'account apply' wrote the fragment wherever it pointed.
		acct, field, ok := splitAccountKey(key)
		if !ok {
			if key == "protocol" {
				protocols = append(protocols, binding{value: value, disp: key, line: n + 1})
				continue
			}
			c.unknown = append(c.unknown, key)
			continue
		}
		if field == "path" || field == "pathcontains" || !slices.Contains(accountSetFields, field) {
			c.absorb(acct, field, value, key)
			continue
		}
		k := acctKey{acct, field}
		if _, seen := given[k]; !seen {
			keys = append(keys, k)
		}
		given[k] = append(given[k], binding{value: value, disp: key, line: n + 1})
	}
	if len(protocols) > 0 {
		c.values["protocol"] = c.protocolValue("protocol", c.lastBinding(protocols).value)
	}
	for _, k := range keys {
		last := c.lastBinding(given[k])
		c.absorb(k.acct, k.field, last.value, last.disp)
	}
}

// absorb takes one per-account setting into the model, from either layout. field
// is lower case; key is the setting as the file spelled it, for the ignored list.
func (c *config) absorb(acct, field, value, key string) {
	switch field {
	case "path":
		if value == "" {
			break
		}
		// Listed, not guessed at: the file has no record of where a relative value
		// was typed. The account stays defined, so its key and author still apply
		// when it is named.
		if problem := folderRuleProblem(value); problem != "" {
			c.unknown = append(c.unknown, key+" ("+problem+": "+value+")")
			if !slices.Contains(c.order, acct) {
				c.order = append(c.order, acct)
			}
			break
		}
		c.paths = append(c.paths, acctRule{canonPath(value), acct, value})
	case "pathcontains":
		if value != "" {
			c.segments = append(c.segments, acctRule{canonSegment(value), acct, value})
		}
	case "ghaccount", "tokenfile", "sshkey", "name", "email", "protocol", "host", "user":
		// git hands the ssh command to a shell, so a key path with a space or shell
		// character is dropped, with a note, not left to whatever key ssh picks.
		if field == "sshkey" && strings.ContainsAny(sshKeyArg(value), sshKeyShellChars) {
			c.unknown = append(c.unknown, key+" (shell characters in the path)")
			value = ""
		}
		// A relative file is read from wherever a command runs - by gitsby for a
		// token, by ssh for a key - so a file inside a cloned repo would decide which
		// token or key a push used.
		if (field == "tokenfile" || field == "sshkey") && value != "" {
			if problem := folderRuleProblem(value); problem != "" {
				if problem == ruleNotAbsolute {
					problem = fileNotAbsolute
				}
				c.unknown = append(c.unknown, key+" ("+problem+": "+value+")")
				value = ""
			}
		}
		// 'host' and 'user' go into the credential helper, which git hands to a shell,
		// so they're held to what a hostname and a login can hold.
		if (field == "host" || field == "user") && value != "" && !hostWordOK.MatchString(value) {
			c.unknown = append(c.unknown, key+" (not a plain "+field+" name)")
			value = ""
			if field == "host" {
				if c.badHost == nil {
					c.badHost = map[string]bool{}
				}
				c.badHost[strings.ToLower(acct)] = true
			}
		}
		if field == "protocol" {
			value = c.protocolValue(key, value)
		}
		c.values["account."+acct+"."+field] = value
		if !slices.Contains(c.order, acct) {
			c.order = append(c.order, acct)
		}
	default:
		// Named but not understood. Not fatal - a config from a newer gitsby
		// still has to work - but never silent either: a mistyped key nothing
		// reads is how you act as the wrong account believing you configured it.
		c.unknown = append(c.unknown, key)
	}
}

func protocolOK(value string) bool {
	return strings.EqualFold(value, "https") || strings.EqualFold(value, "ssh")
}

// protocolValue lists a protocol nothing acts on instead of keeping it. Kept, it
// showed in the listing as set and new remotes quietly followed gh instead.
func (c *config) protocolValue(key, value string) string {
	if value != "" && !protocolOK(value) {
		c.unknown = append(c.unknown, key+" (not https or ssh)")
		return ""
	}
	return value
}

// splitAccountKey takes 'account.<name>.<field>' apart, validating the name.
// Anything malformed comes back not-ok, and the caller lists the key as unknown.
func splitAccountKey(key string) (acct, field string, ok bool) {
	rest, found := strings.CutPrefix(key, "account.")
	if !found {
		return "", "", false
	}
	dot := strings.LastIndex(rest, ".")
	if dot < 0 {
		return "", "", false
	}
	acct, field = rest[:dot], rest[dot+1:]
	// An empty field ('account.work.') is not an account key either; the whole line
	// goes with the other ignored ones instead of half-parsing.
	if field == "" || !acctNameOK.MatchString(acct) {
		return "", "", false
	}
	return acct, field, true
}

// parseConfigValue trims a flat-layout value: one layer of quotes keeps a literal '#' or
// trailing space; otherwise a '#' after whitespace starts a comment.
func parseConfigValue(value string) string {
	value, _ = splitFlatValue(value)
	return value
}

// splitFlatValue is parseConfigValue with the trailing comment handed back too,
// so a conversion to the current layout can keep it.
func splitFlatValue(raw string) (value, comment string) {
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') {
		if end := strings.IndexByte(raw[1:], raw[0]); end >= 0 {
			if rest := strings.TrimSpace(raw[2+end:]); strings.HasPrefix(rest, "#") {
				comment = "  " + rest
			}
			return raw[1 : 1+end], comment
		}
	}
	// v2.1.0 cut the comment first and then emptied a value still starting with '#', so '# #' is empty, not '#'.
	value = raw
	for i := 0; i+1 < len(raw); i++ {
		if strings.IndexByte(flatSpace, raw[i]) >= 0 && raw[i+1] == '#' {
			value, comment = raw[:i], "  "+raw[i+1:]
			break
		}
	}
	if strings.HasPrefix(value, "#") {
		return "", "  " + raw
	}
	return strings.TrimRight(value, flatSpace), comment
}

// accountForDir names the configured account whose folder holds this one. 'path' beats
// 'pathContains', then the longest path or most folder names, then the first defined.
func (c *config) accountForDir(dir string) string {
	target := canonPath(dir)
	if target == "" {
		return ""
	}
	best, bestLen := "", 0
	for _, r := range c.paths {
		if r.match == "" {
			continue
		}
		if !pathUnder(target, r.match) {
			continue
		}
		if len(r.match) > bestLen {
			best, bestLen = r.acct, len(r.match)
		}
	}
	if best != "" {
		return best
	}
	// Whole folder names only, which is what the slashes on both sides buy:
	// 'jim-collier' must not match a directory called 'jim-collier-old'. Wrapping
	// the target in slashes lets the run match at either end as well as the middle.
	bestSegs := 0
	for _, r := range c.segments {
		if r.match == "" {
			continue
		}
		if !strings.Contains("/"+target+"/", "/"+r.match+"/") {
			continue
		}
		segs := strings.Count(r.match, "/") + 1
		if segs > bestSegs {
			best, bestSegs = r.acct, segs
		}
	}
	return best
}

// knowsAccount: whether the file defines this account by any key or folder rule. Not
// whether it names a GitHub login, since an identity and ssh key alone are an account.
func (c *config) knowsAccount(name string) bool {
	return name != "" && slices.Contains(c.accountNames(), strings.ToLower(name))
}

// value reads one key of one configured account. Both halves lowercased, because
// the loader lowercases the whole key on the way in - leaving the name as typed
// made 'GITSBY_ACCOUNT=Work' miss an account stored as 'work', silently.
func (c *config) value(name, key string) string {
	if name == "" || key == "" {
		return ""
	}
	return c.values["account."+strings.ToLower(name)+"."+strings.ToLower(key)]
}

// pathUnder: whether target is the folder root or sits inside it. A root that
// already ends in a slash - '/' or a drive root - takes no second one, or it
// matches nothing at all.
func pathUnder(target, root string) bool {
	if target == root {
		return true
	}
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return strings.HasPrefix(target, root)
}

// hostOf is the git host an account banks with: github.com unless it names another.
// Nothing for one whose host was ignored, which names no host its token is for, so
// it gets no token anywhere. Taken as github.com, its Gitea token went there
// (2026112017135838).
func (c *config) hostOf(name string) string {
	if host := c.value(name, "host"); host != "" {
		return host
	}
	if c.hostIgnored(name) {
		return ""
	}
	return "github.com"
}

// hostIgnored: the account named a host that wasn't a plain host name.
func (c *config) hostIgnored(name string) bool {
	return name != "" && c.badHost[strings.ToLower(name)]
}

// loginOf is the login an account's own file entries give for its host. 'user' is
// host-neutral and wins; 'ghAccount' only means anything on GitHub.
func (c *config) loginOf(name string) string {
	if user := c.value(name, "user"); user != "" {
		return user
	}
	if isGitHubHost(c.hostOf(name)) {
		return c.value(name, "ghAccount")
	}
	return ""
}

// contextDir is what "here" means for folder matching: the repo's top level when
// in one, so every subdirectory resolves to the same account, and the working
// directory when not - which is what a fresh 'repo clone' has to go on.
func (a *app) contextDir() string {
	return a.git.contextDir.get(func() string {
		return contextOf(runOut("git", "rev-parse", "--show-toplevel"))
	})
}

// contextOf is contextDir for the top git gave. enterRepo sets the cache from its
// own rev-parse, so both go through here or GIT_DIR counts for raw only.
func contextOf(top string) string {
	// With GIT_DIR set, git takes the working directory for the top unless told
	// a work tree. The repo is where the git dir is, which is also what the
	// includeIf rules 'account apply' writes go by. A git dir not named .git, as
	// in a linked worktree, keeps the top.
	if os.Getenv("GIT_DIR") != "" {
		if gitDir := runOut("git", "rev-parse", "--absolute-git-dir"); gitDir != "" {
			if filepath.Base(gitDir) == ".git" {
				return filepath.Dir(gitDir)
			}
			if top == "" { // bare
				return gitDir
			}
		}
	}
	return topOrWorkingDir(top)
}

func topOrWorkingDir(top string) string {
	if top != "" {
		return top
	}
	// A cwd nothing can name leaves the context empty, which reads as "nowhere"
	// to every rule that matches against it.
	wd, _ := os.Getwd()
	return wd
}

// configFileRefusal: a --config or GITSBY_CONFIG file that can't be used, with
// the path as typed on its own line. sub, like the other errors raised here.
func configFileRefusal(head, file string) error {
	return &usageError{msg: refusalText(head, [][]string{noteLines("File", file)}), sub: true}
}
