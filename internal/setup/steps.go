// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/git"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The owner's texts (decisions/0027-setup-commands.md, The owner's texts), quoted as they stand.
const (
	textKeyPause = "Copy the key into your password manager, then press Enter."
	textRepo     = "Repository URL of the project (its canonical):"
	textNext     = "the bot is running. In Discord: /register, then /credential add kind:subscription; then here: broodforge setup login <credential id>"
	// Under --discord dry-run (2026-10-30, interim wording, the owner's review pending).
	textNextDryRun = "the dry-run instance is ready: broodforge serve --discord dry-run starts it; a rerun with --discord live adds Discord"
)

// gitCredentialPrompt is the git credential's question, naming the repository the token pushes
// to (the owner's answer 2026-10-31); with no URL known yet, it says so.
func gitCredentialPrompt(url string) string {
	to := "Token for pushes to " + url
	if url == "" {
		to = "Token for pushes (no repository URL yet)"
	}
	return to + " (not shown; Enter to add later with setup git-credential):"
}

// nextText is the live form's closing line (the owner's answer 2026-10-31): with the bot
// started the bot is running; otherwise (--start no) nothing is, and the line names the host
// command (HostCommand) that starts it.
func nextText(running bool, host string) string {
	if running {
		return textNext
	}
	return "Setup done. Nothing is running yet: start the bot with " + host + " serve, then in Discord run /register and /credential add."
}

// HostCommand is the prefix of every host command a text prints, setup's and the bot's alike:
// the running binary's own path (never a bare broodforge, which is on no PATH; "broodforge"
// only when the system cannot say), then `--root <root>`, both with forward slashes and
// double-quoted when they hold a space. The root is always given: no command but setup has a
// default root (without --root or BROODFORGE_ROOT every other command refuses `no instance
// root`). Forward slashes run as written in Git Bash, PowerShell and cmd alike, where a
// backslash is eaten by bash; a line opening with a quoted path runs in PowerShell only after
// `& `, which 04's S11.space says where such a line is printed on its own.
func HostCommand(root string) string {
	exe, err := executable()
	if err != nil {
		exe = "broodforge"
	}
	cmd := quoteSpace(filepath.ToSlash(exe))
	if root != "" {
		cmd += " --root " + quoteSpace(filepath.ToSlash(root))
	}
	return cmd
}

// executable is os.Executable; a test replaces it to print a path holding a space.
var executable = os.Executable

func quoteSpace(s string) string {
	if strings.Contains(s, " ") {
		return `"` + s + `"`
	}
	return s
}

// Steps is the run in the companion's order; the Discord steps are in discord.go.
func Steps() []Step {
	return []Step{
		{"root", stepRoot},
		{"config", stepConfig},
		{"key", stepKey},
		{"engine", stepEngine},
		{"token", stepToken},
		{"application", stepApplication},
		{"guild", stepGuild},
		{"channels", stepChannels},
		{"role", stepRole},
		{"git-credential", stepGitCredential},
		{"project", stepProject},
		{"defaults", stepDefaults},
		{"check", stepCheck},
		{"boot", stepBoot},
		{"start", stepStart},
		{"next", stepNext},
	}
}

func ok(step, detail string) Line   { return Line{Result: ResultOK, Step: step, Detail: detail} }
func skip(step, detail string) Line { return Line{Result: ResultSkip, Step: step, Detail: detail} }
func fix(step, detail string) Line  { return Line{Result: ResultFix, Step: step, Detail: detail} }

// rootDirs are the directories 03 and ADR 0022 name under the root.
var rootDirs = []string{"config/projects", "data", "credentials", "projects", "sessions", "harness", "settings", "backup"}

// stepRoot makes the root's directories and data/store.sqlite with its migrations.
func stepRoot(_ context.Context, s *State) (Line, error) {
	if msg, _ := s.rootRefusal(); msg != "" {
		// Under --check; a run that writes is refused before the bind (Run).
		return fix("root", msg), refused("root", msg)
	}
	var missing []string
	for _, d := range rootDirs {
		if st, err := os.Stat(filepath.Join(s.root, d)); err != nil || !st.IsDir() {
			missing = append(missing, d+"/")
		}
	}
	if _, err := os.Stat(store.Path(s.root)); err != nil {
		missing = append(missing, "data/store.sqlite")
	}
	if len(missing) == 0 {
		return skip("root", s.root), nil
	}
	if s.check {
		return fix("root", s.root+" lacks "+strings.Join(missing, " ")+"; run setup"), nil
	}
	for _, d := range rootDirs {
		if err := os.MkdirAll(filepath.Join(s.root, d), 0o700); err != nil {
			return Line{}, err
		}
	}
	if _, err := s.openStore(); err != nil {
		return Line{}, toControl(err)
	}
	s.title(1)
	s.say(fmt.Sprintf(textRoot, s.root))
	s.sayWrapped(fmt.Sprintf(textRootLog, logPath(s.root)))
	return ok("root", s.root), nil
}

// stepConfig writes config/instance.json and config/projects/<id>.json from the templates
// when absent and, in a present file, every key the template has and the file lacks (the rerun
// rule per key); the repository is asked here, since its id names the project file.
// privacy.allow without the service accounts is a disagreement: mismatch-config, and `setup
// config` adds them to the owner's list.
func stepConfig(_ context.Context, s *State) (Line, error) {
	const step = "config"
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	var wrote, fixes []string
	tmpl := s.instanceTemplate()
	if inst != nil {
		changed := false
		if name := inst.String("instanceName"); inst.Has("instanceName") && name != s.instance {
			if !s.alone || s.check {
				return Line{}, mismatch(step, "instanceName "+name, s.instance)
			}
			yes, err := s.replace(step, name, s.instance)
			if err != nil {
				return Line{}, err
			}
			if !yes {
				return skip(step, "kept instanceName "+name), nil
			}
			if err := inst.Set("", config.RawValue(s.instance), "instanceName"); err != nil {
				return Line{}, err
			}
			changed = true
			wrote = append(wrote, "instanceName")
		}
		added, err := inst.AddAbsent(tmpl)
		if err != nil {
			return Line{}, control.NewError("bad-config", s.instancePath()+": "+err.Error())
		}
		if len(added) > 0 {
			if s.check {
				fixes = append(fixes, "config/instance.json lacks "+strings.Join(added, ", "))
			} else {
				changed = true
				wrote = append(wrote, "config/instance.json "+strings.Join(added, ", "))
				for _, k := range added {
					if k == "defaults" || strings.HasPrefix(k, "defaults.") {
						s.wroteDefaults = true
					}
				}
			}
		}
		// A host-bound key an import left empty is filled as an absent key is.
		filled, err := inst.FillEmpty(tmpl, config.HostBoundInstance)
		if err != nil {
			return Line{}, control.NewError("bad-config", s.instancePath()+": "+err.Error())
		}
		if len(filled) > 0 {
			if s.check {
				fixes = append(fixes, "config/instance.json has no "+strings.Join(filled, ", "))
			} else {
				changed = true
				wrote = append(wrote, "config/instance.json "+strings.Join(filled, ", "))
			}
		}
		if lacking := lacksAccounts(inst); len(lacking) > 0 && !slices.Contains(added, "privacy") && !slices.Contains(added, "privacy.allow") {
			have, _ := inst.Get("privacy", "allow")
			if !s.alone || s.check {
				return Line{}, mismatch(step, "privacy.allow "+string(have), "the service accounts "+strings.Join(lacking, ", ")+" missing from it")
			}
			var list []string
			_ = json.Unmarshal(have, &list)
			union := append(list, lacking...)
			yes, err := s.replace(step, "privacy.allow "+string(have), "privacy.allow "+string(config.RawValue(union)))
			if err != nil {
				return Line{}, err
			}
			if !yes {
				return skip(step, "kept privacy.allow "+string(have)), nil
			}
			if err := inst.Set("", config.RawValue(union), "privacy", "allow"); err != nil {
				return Line{}, control.NewError("bad-config", s.instancePath()+": "+err.Error())
			}
			changed = true
			wrote = append(wrote, "privacy.allow")
		}
		if changed {
			if err := config.WriteDoc(s.instancePath(), inst); err != nil {
				return Line{}, err
			}
		}
	}
	known, err := s.resolveProject()
	if err != nil {
		return Line{}, err
	}
	if inst == nil {
		if s.check {
			fixes = append(fixes, "config/instance.json is missing")
		} else {
			if err := config.WriteDoc(s.instancePath(), tmpl); err != nil {
				return Line{}, err
			}
			s.wroteDefaults = true
			wrote = append(wrote, "config/instance.json")
		}
	}
	pfile := "config/projects/" + s.project + ".json"
	if known {
		name := RepoName(s.repoURL)
		if name == "" || s.isPractice(s.repoURL) {
			name = s.project // the practice project's name is its id
		}
		forge, handoff := "", config.HandoffPush
		// The practice repository is a folder under the root, whatever the root's path holds.
		if !s.isPractice(s.repoURL) && strings.Contains(strings.ToLower(s.repoURL), "github.com") {
			forge, handoff = config.ForgeGitHub, config.HandoffPullRequest
		}
		ptmpl := config.SetupProject(config.SetupProjectOptions{ID: s.project, Name: name,
			Canonical: s.canonicalDefault(s.project), Forge: forge, Handoff: handoff,
			URL: s.repoURL})
		pdoc, _, err := config.ReadDoc(s.projectPath(s.project))
		if err != nil {
			return Line{}, toControl(err)
		}
		switch {
		case pdoc == nil && s.check:
			fixes = append(fixes, pfile+" is missing")
		case pdoc == nil:
			if err := config.WriteDoc(s.projectPath(s.project), ptmpl); err != nil {
				return Line{}, err
			}
			wrote = append(wrote, pfile)
		default:
			added, err := pdoc.AddAbsent(ptmpl)
			if err != nil {
				return Line{}, control.NewError("bad-config", s.projectPath(s.project)+": "+err.Error())
			}
			filled, err := pdoc.FillEmpty(ptmpl, config.HostBoundProject)
			if err != nil {
				return Line{}, control.NewError("bad-config", s.projectPath(s.project)+": "+err.Error())
			}
			added = append(added, filled...)
			switch {
			case len(added) == 0:
			case s.check:
				fixes = append(fixes, pfile+" lacks "+strings.Join(added, ", "))
			default:
				if err := config.WriteDoc(s.projectPath(s.project), pdoc); err != nil {
					return Line{}, err
				}
				wrote = append(wrote, pfile+" "+strings.Join(added, ", "))
			}
		}
		// Every other project file: a host-bound key left empty (an import's) is filled too.
		for _, id := range s.projects() {
			if id == s.project {
				continue
			}
			od, _, err := config.ReadDoc(s.projectPath(id))
			if err != nil {
				return Line{}, toControl(err)
			}
			if od == nil {
				continue
			}
			filled, err := od.FillEmpty(s.projectTemplate(id), config.HostBoundProject)
			if err != nil {
				return Line{}, control.NewError("bad-config", s.projectPath(id)+": "+err.Error())
			}
			switch {
			case len(filled) == 0:
			case s.check:
				fixes = append(fixes, "config/projects/"+id+".json has no "+strings.Join(filled, ", "))
			default:
				if err := config.WriteDoc(s.projectPath(id), od); err != nil {
					return Line{}, err
				}
				wrote = append(wrote, "config/projects/"+id+".json "+strings.Join(filled, ", "))
			}
		}
	} else {
		fixes = append(fixes, "no project file")
	}
	// --from: the keys config already held with another value than the export's were kept.
	kept := ""
	if len(s.ignored) > 0 {
		kept = "; kept " + strings.Join(s.ignored, ", ") + " over the export's (setup <step> replaces a key)"
	}
	switch {
	case len(fixes) > 0:
		return fix(step, strings.Join(fixes, "; ")+"; run setup --repo <url>"), nil
	case len(s.imported) > 0:
		detail := "imported " + strings.Join(s.imported, "; ") + " from " + filepath.ToSlash(s.opt.From)
		if len(wrote) > 0 {
			detail += "; wrote " + strings.Join(wrote, "; ")
		}
		return ok(step, detail+kept), nil
	case len(wrote) > 0:
		return ok(step, "wrote "+strings.Join(wrote, "; ")+kept), nil
	}
	return skip(step, "config/instance.json, "+pfile+kept), nil
}

// lacksAccounts is the service accounts privacy.allow lacks (any case), when it is present.
func lacksAccounts(inst *config.Doc) []string {
	raw, ok := inst.Get("privacy", "allow")
	if !ok {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []string
	for _, a := range config.SetupAllow {
		if !slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, a) }) {
			out = append(out, a)
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// stepKey is `credential init`: the one print as the ok line, then the pause; a valid key is
// skip; anything else at the path is mismatch-key; `setup key` replaces a key only while the
// credential store holds no entry (key-in-use otherwise).
func stepKey(_ context.Context, s *State) (Line, error) {
	const step = "key"
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	path, err := s.keyPath(inst)
	if err != nil {
		return Line{}, err
	}
	b, rerr := os.ReadFile(path)
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		return Line{}, control.NewError("key-unreadable", path+": "+rerr.Error())
	}
	present, valid := rerr == nil, rerr == nil && validKey(b)
	switch {
	case !present && s.check:
		return fix(step, "no key file at "+path+"; run setup"), nil
	case !present:
		// A new key would leave the store's sealed entries unreadable for good.
		if err := keyInUse(s.root); err != nil {
			return Line{}, err
		}
		return s.newKey(path)
	case valid && (!s.alone || s.check):
		return skip(step, "exists"), nil
	case !valid && (!s.alone || s.check):
		return Line{}, mismatch(step, "key file "+path, fmt.Sprintf("a file that is not a key (%d bytes)", len(b)))
	}
	if err := keyInUse(s.root); err != nil {
		return Line{}, err
	}
	yes, err := s.replace(step, path, path)
	if err != nil {
		return Line{}, err
	}
	if !yes {
		return skip(step, "kept "+path), nil
	}
	_ = os.Chmod(path, 0o600) // credential init leaves it read-only
	if err := os.Remove(path); err != nil {
		return Line{}, err
	}
	return s.newKey(path)
}

// keyInUse refuses a new key while credentials/store.json holds entries sealed under the old one.
func keyInUse(root string) error {
	n, err := credentials.Entries(credentials.StorePath(root))
	if err != nil {
		return toControl(err)
	}
	if n > 0 {
		return control.NewError(CodeKeyInUse, fmt.Sprintf(
			"credentials/store.json holds %d entries under the present key; restore it from your password manager or remove them first", n))
	}
	return nil
}

// validKey is a key file as credentials.ReadKey reads it: 64 hex digits, surrounding whitespace
// (a CRLF from an editor) ignored.
func validKey(b []byte) bool {
	t := bytes.TrimSpace(b)
	if len(t) != 2*credentials.KeySize {
		return false
	}
	_, err := hex.DecodeString(string(t))
	return err == nil
}

func (s *State) newKey(path string) (Line, error) {
	key, err := credentials.Init(path)
	if err != nil {
		return Line{}, toControl(err)
	}
	s.title(3)
	s.say(textKeyAbout)
	return Line{Result: ResultOK, Step: "key", Detail: "created", Key: key, Path: path,
		After: func() error { return s.prompt.Pause(textKeyPause) }}, nil
}

// stepEngine finds the engine (findEngine), reads its --version as spawn preflight does, and
// writes engine.path and engine.version when absent (decisions/0027-setup-guided.md, The
// engine); engine.gitBashPath is written when empty and Git's bash.exe is found (gitBash), a
// miss being no error. Guided, the step opens with S6.what when it prints anything: with no
// engine found it waits at S6.missing (guidedEngine); once it writes, S6.found, S6.version and
// S6.login. A configured engine whose version changed stays mismatch-engine, lifted by `setup
// engine`; a rerun that finds the configured pair prints skip and nothing else.
func stepEngine(_ context.Context, s *State) (Line, error) {
	const step = "engine"
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	if inst == nil {
		return s.noConfig(step)
	}
	cfgPath, cfgVer := inst.String("engine", "path"), inst.String("engine", "version")
	var found, ver string
	if s.proseOn() && s.asking() {
		if found, ver, err = s.guidedEngine(cfgPath); err != nil {
			return Line{}, err
		}
	} else {
		var waiting *Line
		if found, ver, waiting = s.searchEngine(cfgPath); waiting != nil {
			return *waiting, nil
		}
	}
	have := found + "  " + ver
	pathOff := cfgPath != "" && filepath.ToSlash(filepath.Clean(cfgPath)) != found
	verOff := cfgVer != "" && cfgVer != ver
	if pathOff || verOff {
		if !s.alone || s.check {
			if pathOff {
				return Line{}, mismatch(step, cfgPath, found)
			}
			return Line{}, mismatch(step, "version "+cfgVer, ver)
		}
		yes, err := s.replace(step, orDash(cfgPath)+"  "+orDash(cfgVer), have)
		if err != nil {
			return Line{}, err
		}
		if !yes {
			return skip(step, "kept "+cfgPath+"  "+cfgVer), nil
		}
		cfgPath, cfgVer = "", ""
	}
	bash := ""
	if !s.check && inst.String("engine", "gitBashPath") == "" {
		bash = s.gitBash()
	}
	if cfgPath != "" && cfgVer != "" {
		if bash == "" {
			return skip(step, have), nil
		}
		if err := s.writeEngine(inst, "", "", bash); err != nil {
			return Line{}, err
		}
		return ok(step, have), nil
	}
	if s.check {
		return fix(step, "engine.path and engine.version are not set; run setup"), nil
	}
	s.openEngine()
	s.sayWrapped(fmt.Sprintf(textEngineFound, ver, found))
	if err := s.writeEngine(inst, found, ver, bash); err != nil {
		return Line{}, err
	}
	s.sayWrapped(fmt.Sprintf(textEngineVersion, ver, HostCommand(s.root)))
	s.sayWrapped(textEngineLogin)
	return ok(step, have), nil
}

// writeEngine sets each non-empty value (engine.path, engine.version, engine.gitBashPath) and
// writes the instance file.
func (s *State) writeEngine(inst *config.Doc, path, version, bash string) error {
	for _, kv := range []struct{ key, v string }{{"path", path}, {"version", version}, {"gitBashPath", bash}} {
		if kv.v == "" {
			continue
		}
		if err := inst.Set("", config.RawValue(kv.v), "engine", kv.key); err != nil {
			return toControl(err)
		}
	}
	return config.WriteDoc(s.instancePath(), inst)
}

// openEngine opens the engine step's prose once: its title and S6.what (nothing unless proseOn).
func (s *State) openEngine() {
	if s.titled[4] {
		return
	}
	s.title(4)
	s.say(textEngineWhat)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// engineRefusal is a candidate spawn.EnginePath refused, or whose --version failed (reason "").
type engineRefusal struct {
	path   string // slash form
	reason string // a spawn.EnginePath* code
	detail string // the check's text, or the --version failure: the record line's
	phrase string // S6.refused's short reason
}

// refusal is path refused by the check's result r, with its S6.refused phrase.
func refusal(path string, r spawn.EnginePathResult) engineRefusal {
	phrase := textReasonUnreadable
	switch r.Reason {
	case spawn.EnginePathUnset:
		phrase = textReasonUnset
	case spawn.EnginePathNotAbsolute:
		phrase = textReasonNotAbsolute
	case spawn.EnginePathNotExe:
		phrase = textReasonNotExe
	case spawn.EnginePathNotFile:
		phrase = textReasonNotFile
	case spawn.EnginePathUnreadable:
		if absent(path) {
			phrase = textReasonAbsent
		}
	}
	return engineRefusal{path: path, reason: r.Reason, detail: r.Detail, phrase: phrase}
}

// absent reports whether nothing is at path: a candidate that is not there is passed over, one
// that is there but cannot be read is named.
func absent(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// searchEngine is the engine step's search off the guided run: the engine and its version, or
// the step's fix line. A refused --engine-path is a fix that does not wait (refused-engine); no
// engine found, or one whose --version fails, is a fix the run polls, naming each refused
// candidate with the check's text.
func (s *State) searchEngine(cfgPath string) (string, string, *Line) {
	const step = "engine"
	given := s.givenEngine()
	found, refusals := s.findEngine(cfgPath, given)
	if found == "" {
		if given != "" {
			l := fix(step, refusals[0].detail)
			return "", "", &l
		}
		detail := "install Claude Code"
		if len(refusals) > 0 {
			var ds []string
			for _, r := range refusals {
				ds = append(ds, r.detail)
			}
			detail += "; refused: " + strings.Join(ds, "; ")
		}
		return "", "", &Line{Result: ResultFix, Step: step, Detail: detail, Wait: true}
	}
	ver, err := engineVersion(found)
	if err != nil {
		return "", "", &Line{Result: ResultFix, Step: step, Detail: found + " --version: " + err.Error() + "; install Claude Code", Wait: true}
	}
	return found, ver, nil
}

// engineVersion is spawn.EngineVersion's version, its error the message alone.
func engineVersion(path string) (string, error) {
	_, ver, err := spawn.EngineVersion(path)
	if err != nil {
		var se *spawn.Error
		if errors.As(err, &se) {
			return "", errors.New(se.Message)
		}
		return "", err
	}
	return ver, nil
}

// guidedEngine is the engine step's search in a guided run: with no engine found, each refused
// candidate gets S6.refused with its short reason (and S6.shim for a launcher), then S6.missing
// waits (its given-path form when only a given path was judged): Enter looks again, judging a
// given path again; a typed line is taken as --engine-path. The end of stdin there is
// needs-input-engine.
func (s *State) guidedEngine(cfgPath string) (string, string, error) {
	const step = "engine"
	given := s.givenEngine()
	home := "~"
	if s.env.Home != nil {
		if h, err := s.env.Home(); err == nil && h != "" {
			home = filepath.ToSlash(h)
		}
	}
	for {
		found, refusals := s.findEngine(cfgPath, given)
		if found != "" {
			ver, err := engineVersion(found)
			if err == nil {
				return found, ver, nil
			}
			refusals = append(refusals, engineRefusal{path: found, detail: "--version: " + err.Error(), phrase: textReasonVersion})
		}
		s.openEngine()
		for _, r := range refusals {
			s.sayWrapped(fmt.Sprintf(textEngineRefused, r.path, r.phrase))
			if r.reason == spawn.EnginePathNotExe {
				s.sayWrapped(fmt.Sprintf(textEngineShim, home))
			}
		}
		missing := fmt.Sprintf(textEngineMissing, home, installPage)
		if given != "" {
			missing = fmt.Sprintf(textEngineMissingGiven, filepath.ToSlash(given), installPage)
		}
		s.prompt.print(missing + " ")
		line, err := s.prompt.read()
		if errors.Is(err, io.EOF) {
			return "", "", endOfInput(step)
		}
		if err != nil {
			return "", "", err
		}
		// Enter looks again: the given path judged again (an engine installed there since is
		// taken), else the search. A typed line replaces the given path and is judged alone; one
		// pasted with its quotes (Explorer's "Copy as path") is taken without them.
		if typed := s.enginePathArg(strings.Trim(strings.TrimSpace(line), `"'`)); typed != "" {
			given = typed
		}
	}
}

// givenEngine is --engine-path as the engine step takes it (enginePathArg).
func (s *State) givenEngine() string { return s.enginePathArg(s.opt.EnginePath) }

// enginePathArg is a given engine path, its spaces trimmed and a leading ~ made the home folder.
func (s *State) enginePathArg(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || s.env.Home == nil {
		return p
	}
	return expandHome(p, s.env.Home)
}

// findEngine is the engine step's search (decisions/0027-setup-guided.md, The engine): a given
// path (--engine-path, or a line typed at S6.missing) judged alone and never searched past;
// otherwise the pinned place setup host fills, the configured path and the engine on PATH (that
// order reversed under --discord dry-run, so a development root keeps the owner's own engine
// after setup host has pinned one), then claude.exe and claude in ~/.local/bin, where the native
// installer puts it. Each candidate is judged by spawn.EnginePath: the first it accepts is the
// engine, slash form; each refused one before it is returned with the check's text, but for a
// candidate that is not there (absent), which is passed over unnamed unless it was given.
func (s *State) findEngine(configured, given string) (string, []engineRefusal) {
	if given != "" {
		given = filepath.ToSlash(given)
		if r := spawn.EnginePath(given); !r.OK {
			return "", []engineRefusal{refusal(given, r)}
		}
		return filepath.ToSlash(filepath.Clean(given)), nil
	}
	var refused []engineRefusal
	seen := map[string]bool{}
	for _, c := range s.engineCandidates(configured) {
		if c == "" {
			continue
		}
		c = filepath.ToSlash(filepath.Clean(c))
		if seen[c] {
			continue
		}
		seen[c] = true
		r := spawn.EnginePath(c)
		if r.OK {
			return c, refused
		}
		// Passed over only when nothing is there (the launcher check comes before the file's, so
		// a launcher that is not there is refused not-exe); one there but unreadable is named.
		if absent(c) {
			continue
		}
		refused = append(refused, refusal(c, r))
	}
	return "", refused
}

// engineCandidates are findEngine's places in order; "" for a place that gives nothing.
func (s *State) engineCandidates(configured string) []string {
	var pinned string
	if s.env.PinnedEngine != nil {
		pinned = s.env.PinnedEngine()
	} else {
		pinned = pinnedEngine(s.env.LookupEnv)
	}
	onPath := ""
	if s.env.LookPath != nil {
		if p, err := s.env.LookPath(engineName); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			onPath = p
		}
	}
	order := []string{pinned, configured, onPath}
	if s.opt.DryRun {
		order = []string{onPath, configured, pinned}
	}
	if s.env.Home != nil {
		if h, err := s.env.Home(); err == nil && h != "" {
			order = append(order, filepath.Join(h, ".local", "bin", "claude.exe"), filepath.Join(h, ".local", "bin", "claude"))
		}
	}
	return order
}

// gitBash is Git's own bash.exe in the bin directory one or two directories above the git PATH
// gives, slash form, when that file exists; "" otherwise, and the engine finds Git Bash itself.
func (s *State) gitBash() string {
	if s.env.LookPath == nil {
		return ""
	}
	g, err := s.env.LookPath("git")
	if err != nil {
		return ""
	}
	if abs, err := filepath.Abs(g); err == nil {
		g = abs
	}
	dir := filepath.Dir(g)
	for _, up := range []string{filepath.Dir(dir), filepath.Dir(filepath.Dir(dir))} {
		if p := filepath.Join(up, "bin", "bash.exe"); isFile(p) {
			return filepath.ToSlash(p)
		}
	}
	return ""
}

// noConfig is a step that needs config/instance.json run without it.
func (s *State) noConfig(step string) (Line, error) {
	if s.check {
		return fix(step, "config/instance.json is missing; run setup"), nil
	}
	return Line{}, control.NewError(CodeNoConfig, s.instancePath()+" is missing; run setup")
}

// projectDoc is the settled project's file; with no project or no file, the step's fix under
// --check or its refusal.
func (s *State) projectDoc(step string) (*config.Doc, *Line, error) {
	known, err := s.resolveProject()
	if err != nil {
		return nil, nil, err
	}
	if !known {
		l := fix(step, "no project; run setup --repo <url>")
		return nil, &l, nil
	}
	d, _, err := config.ReadDoc(s.projectPath(s.project))
	if err != nil {
		return nil, nil, toControl(err)
	}
	if d == nil {
		if s.check {
			l := fix(step, "config/projects/"+s.project+".json is missing; run setup")
			return nil, &l, nil
		}
		return nil, nil, control.NewError(CodeNoConfig, s.projectPath(s.project)+" is missing; run setup")
	}
	return d, nil, nil
}

// service is the credential store over the store setup opened (ADR 0027 amends ADR 0022: setup
// writes the store while it holds the control address).
func (s *State) service() (*credentials.Service, error) {
	inst, err := s.instanceDoc()
	if err != nil {
		return nil, toControl(err)
	}
	key, err := s.keyPath(inst)
	if err != nil {
		return nil, err
	}
	st, err := s.openStore()
	if err != nil {
		return nil, toControl(err)
	}
	svc, err := credentials.NewService(st, audit.NewWriter(nil), credentials.Config{Root: s.root, KeyFile: key})
	if err != nil {
		return nil, toControl(err)
	}
	return svc, nil
}

// usable reports whether the credential id is in the store and not removed.
func usable(q store.Querier, id string) bool {
	r, err := credentials.Show(q, id)
	return err == nil && r.Status != credentials.StatusRemoved
}

// stepGitCredential stores the project's git credential, read hidden or deferred with Enter;
// `setup git-credential` reads it from stdin alone (hidden on a terminal), a new id each time,
// the old one removed.
func stepGitCredential(_ context.Context, s *State) (Line, error) {
	const step = "git-credential"
	pdoc, l, err := s.projectDoc(step)
	if err != nil || l != nil {
		return deref(l), err
	}
	if s.isPractice(s.pushURL(pdoc)) {
		return skip(step, practiceRepo), nil // a folder under the root: no token pushes there
	}
	cur := pdoc.String("repo", "gitCredentialId")
	deferred := skip(step, "deferred; add it later with setup git-credential")
	if s.check {
		if cur == "" {
			return deferred, nil
		}
		r, err := store.OpenReadOnly(s.root)
		if err != nil {
			return fix(step, "no store to hold "+cur+"; run setup"), nil
		}
		defer r.Close()
		if !usable(r, cur) {
			return Line{}, mismatch(step, cur, "no such credential")
		}
		return skip(step, cur), nil
	}
	svc, err := s.service()
	if err != nil {
		return Line{}, err
	}
	if !s.alone {
		if cur != "" {
			if !usable(s.st, cur) {
				return Line{}, mismatch(step, cur, "no such credential")
			}
			return skip(step, cur), nil
		}
		if s.opt.Yes {
			return deferred, nil // Enter, the shown default
		}
		if s.asking() {
			s.title(9)
			s.say(fmt.Sprintf(textPushToken, orDash(s.pushURL(pdoc))) + "\n")
		}
		value, err := s.prompt.Hidden(step, gitCredentialPrompt(s.pushURL(pdoc)))
		if err != nil {
			return Line{}, err
		}
		if value == "" {
			return deferred, nil
		}
		rec, err := svc.AddGit("git "+s.project, []byte(value))
		if err != nil {
			return Line{}, toControl(err)
		}
		if err := s.setGitCredential(pdoc, rec.ID); err != nil {
			_, _ = svc.Remove(rec.ID)
			return Line{}, err
		}
		return ok(step, rec.ID), nil
	}
	// `setup git-credential`: the one secret of this command, hidden on a terminal, else stdin.
	var value string
	if s.prompt.tty {
		value, err = s.prompt.Hidden(step, gitCredentialPrompt(s.pushURL(pdoc)))
	} else {
		value, err = s.prompt.All()
	}
	if err != nil {
		return Line{}, err
	}
	if value == "" {
		return Line{}, control.NewError("needs-input-"+step, "pass the token on stdin")
	}
	rec, err := svc.AddGit("git "+s.project, []byte(value))
	if err != nil {
		return Line{}, toControl(err)
	}
	if cur != "" {
		yes, err := s.replace(step, cur, rec.ID)
		if err != nil || !yes {
			_, _ = svc.Remove(rec.ID)
			if err != nil {
				return Line{}, err
			}
			return skip(step, "kept "+cur), nil
		}
	}
	if err := s.setGitCredential(pdoc, rec.ID); err != nil {
		_, _ = svc.Remove(rec.ID)
		return Line{}, err
	}
	if cur != "" && usable(s.st, cur) {
		if _, err := svc.Remove(cur); err != nil {
			return Line{}, toControl(err)
		}
		return ok(step, rec.ID+"; "+cur+" removed"), nil
	}
	return ok(step, rec.ID), nil
}

// pushURL is the repository the git credential pushes to, as the prompt names it: the URL given
// or asked in this run, else the one the project file keeps, else "" (none known yet).
func (s *State) pushURL(pdoc *config.Doc) string {
	if s.repoURL != "" {
		return s.repoURL
	}
	return pdoc.String("repo", config.SetupURLKey)
}

func deref(l *Line) Line {
	if l == nil {
		return Line{}
	}
	return *l
}

func (s *State) setGitCredential(pdoc *config.Doc, id string) error {
	if err := pdoc.Set("", config.RawValue(id), "repo", "gitCredentialId"); err != nil {
		return toControl(err)
	}
	return config.WriteDoc(s.projectPath(s.project), pdoc)
}

// stepProject clones the canonical into projects/<id>/ with the stored git credential through
// GIT_ASKPASS, the push's route; a present clone with the same remote is skip. Outside --check
// the push check follows the clone, made or found (afterClone).
func stepProject(ctx context.Context, s *State) (Line, error) {
	const step = "project"
	pdoc, l, err := s.projectDoc(step)
	if err != nil || l != nil {
		return deref(l), err
	}
	if l, err := s.otherProjects(ctx); err != nil {
		return l, err
	}
	canonical := pdoc.String("repo", "canonical")
	if canonical == "" {
		canonical = s.canonicalDefault(s.project)
	}
	remote := pdoc.String("repo", "remote")
	if remote == "" {
		remote = "origin"
	}
	if exists(canonical) {
		have, err := git.OriginURL(ctx, canonical, remote)
		if err != nil {
			return Line{}, mismatch(step, "repo.canonical "+canonical, "no remote "+remote)
		}
		if s.repoURL != "" && have != s.repoURL {
			if !s.alone || s.check {
				return Line{}, mismatch(step, have, s.repoURL)
			}
			yes, err := s.replace(step, have, s.repoURL)
			if err != nil {
				return Line{}, err
			}
			if !yes {
				return s.afterClone(ctx, pdoc, canonical, skip(step, "kept "+have), nil)
			}
			if err := git.SetOriginURL(ctx, canonical, remote, s.repoURL); err != nil {
				return Line{}, toControl(err)
			}
			return s.afterClone(ctx, pdoc, canonical, ok(step, canonical+"  "+s.repoURL), nil)
		}
		if msg, empty := emptyClone(ctx, have, canonical); empty {
			s.covered = true // S1.repo-empty is the record itself
			return fix(step, msg), refused(step, msg)
		}
		if pdoc.String("repo", "defaultBranch") == "" && !s.check {
			l, err := s.defaultBranch(ctx, s.project, pdoc, canonical)
			return s.afterClone(ctx, pdoc, canonical, l, err)
		}
		return s.afterClone(ctx, pdoc, canonical, skip(step, canonical), nil)
	}
	if s.check {
		return fix(step, "no clone at "+canonical+"; run setup"), nil
	}
	if s.repoURL == "" {
		url, err := s.prompt.Prompt("repo", "repo", textRepo, "")
		if err != nil {
			return Line{}, err
		}
		url = expandHome(url, s.env.Home)
		if tildeLeft(url) {
			return Line{}, control.NewError("bad-args", url+": "+fmt.Sprintf(recordTilde, "it"))
		}
		if err := checkRepoURL(url); err != nil {
			return Line{}, err
		}
		s.repoURL = absRepo(url)
	}
	if pdoc.String("repo", config.SetupURLKey) != s.repoURL {
		// Kept in the project file, so the rerun the refused clone's fix asks for finds it.
		if err := pdoc.Set("The repository setup clones the canonical from (a comment key: the bot ignores it).",
			config.RawValue(s.repoURL), "repo", config.SetupURLKey); err != nil {
			return Line{}, toControl(err)
		}
		if err := config.WriteDoc(s.projectPath(s.project), pdoc); err != nil {
			return Line{}, err
		}
	}
	if s.isPractice(s.repoURL) && !exists(s.repoURL) {
		return s.practice(ctx, pdoc, canonical)
	}
	return s.clone(ctx, s.project, pdoc, s.repoURL, canonical)
}

// practice makes the practice repository and its canonical (git.CreatePractice), then writes the
// default branch and runs the push check as after a clone. Nothing leaves the computer.
func (s *State) practice(ctx context.Context, pdoc *config.Doc, canonical string) (Line, error) {
	const step = "project"
	if _, err := git.CreatePractice(ctx, s.repoURL, canonical); err != nil {
		msg := control.OneLine(err.Error())
		var ge *git.Error
		if errors.As(err, &ge) {
			msg = ge.Message
		}
		msg = "the practice repository: " + msg
		return fix(step, msg), refused(step, msg)
	}
	l, err := s.defaultBranch(ctx, s.project, pdoc, canonical)
	return s.afterClone(ctx, pdoc, canonical, l, err)
}

// emptyClone is the project step's refusal of a clone with no commit on the branch its HEAD
// names: a session needs one to start from.
func emptyClone(ctx context.Context, url, canonical string) (string, bool) {
	branch, err := git.HeadBranch(ctx, canonical)
	if err == nil && git.LocalCommit(ctx, git.Session{Canonical: canonical, DefaultBranch: branch}) != "" {
		return "", false
	}
	return RepoName(url) + " has no commit on a branch yet; a session needs one to start from", true
}

// otherProjects clones every project but the settled one whose canonical is missing and whose
// file keeps its repository URL (config.SetupURLKey): the other projects of an import. One with
// no URL is left as it is. Each clone prints its own project line; a refused one ends the run.
func (s *State) otherProjects(ctx context.Context) (Line, error) {
	const step = "project"
	for _, id := range s.projects() {
		if id == s.project {
			continue
		}
		pdoc, _, err := config.ReadDoc(s.projectPath(id))
		if err != nil {
			return Line{}, toControl(err)
		}
		url := ""
		if pdoc != nil {
			url = pdoc.String("repo", config.SetupURLKey)
		}
		if url == "" {
			continue
		}
		canonical := pdoc.String("repo", "canonical")
		if canonical == "" {
			canonical = s.canonicalDefault(id)
		}
		var l Line
		switch {
		case exists(canonical):
			if pdoc.String("repo", "defaultBranch") != "" || s.check {
				continue
			}
			l, err = s.defaultBranch(ctx, id, pdoc, canonical)
		case s.check:
			l = fix(step, "no clone at "+canonical+" (project "+id+"); run setup")
		default:
			l, err = s.clone(ctx, id, pdoc, url, canonical)
		}
		if err != nil {
			return l, err
		}
		if err := s.emit(l); err != nil {
			return Line{}, err
		}
	}
	return Line{}, nil
}

// clone clones project id's canonical from url with its stored git credential through
// GIT_ASKPASS, then writes its default branch.
func (s *State) clone(ctx context.Context, id string, pdoc *config.Doc, url, canonical string) (Line, error) {
	const step = "project"
	inst, err := s.instanceDoc()
	if err != nil || inst == nil {
		return s.noConfig(step)
	}
	b, err := s.backend(inst)
	if err != nil {
		return Line{}, err
	}
	var token []byte
	if cid := pdoc.String("repo", "gitCredentialId"); cid != "" {
		svc, err := s.service()
		if err != nil {
			return Line{}, err
		}
		if token, err = svc.Secret(cid); err != nil {
			return Line{}, toControl(err)
		}
	}
	err = git.CloneCanonical(ctx, b.Askpass(), url, canonical, token)
	clear(token)
	if err != nil {
		msg := err.Error()
		var ge *git.Error
		if errors.As(err, &ge) {
			msg = ge.Message
		}
		s.repoRefusal(fmt.Sprintf(textRepoClone, url, strings.TrimSuffix(control.OneLine(msg), "."), HostCommand(s.root)), url)
		msg += "; add the token with setup git-credential and rerun"
		return fix(step, msg), refused(step, msg)
	}
	if msg, empty := emptyClone(ctx, url, canonical); empty {
		s.covered = true // S1.repo-empty is the record itself
		// The clone this run made goes again, so the next run clones anew once the repository
		// has a commit; its repo.//url stays for that run.
		_ = os.RemoveAll(canonical)
		return fix(step, msg), refused(step, msg)
	}
	l, err := s.defaultBranch(ctx, id, pdoc, canonical)
	return s.afterClone(ctx, pdoc, canonical, l, err)
}

// afterClone is the project step's push check on a clone it made or found (decisions/
// 0027-setup-guided.md, The push check): l and err as they are under --check, whose check step
// makes the push check instead, or when err is set; a refusal is the step's fix line and
// refused-project, which the next run meets again at this step.
func (s *State) afterClone(ctx context.Context, pdoc *config.Doc, canonical string, l Line, err error) (Line, error) {
	if s.check || err != nil {
		return l, err
	}
	url, refusal, err := s.pushCheck(ctx, pdoc, canonical)
	if err != nil {
		return Line{}, err
	}
	if refusal != "" {
		msg := "the bot cannot push to " + url + ": " + refusal
		text := fmt.Sprintf(textRepoPush, url, strings.TrimSuffix(refusal, "."))
		if strings.HasPrefix(strings.ToLower(url), "https://") {
			text = fmt.Sprintf(textRepoPushHTTPS, url, strings.TrimSuffix(refusal, "."), HostCommand(s.root))
		}
		s.repoRefusal(text, url)
		return fix("project", msg), refused("project", msg)
	}
	if l.Result == ResultOK {
		s.repoOK(pdoc, url)
	}
	return l, nil
}

// repoRefusal prints a project refusal's text (S1.repo-clone, S1.repo-push, S1.repo-push-https),
// then S1.repo-ssh when the address is an SSH one; S0.failed is not printed after it.
func (s *State) repoRefusal(text, url string) {
	if !s.proseOn() {
		return
	}
	s.covered = true
	s.title(9)
	s.sayWrapped(text)
	if host := sshHost(url); host != "" {
		s.sayWrapped(fmt.Sprintf(textRepoSSH, host))
	}
}

// repoOK is S1.repo-ok after the clone and the push check passed: the first line, then the
// second by case, the practice repository, a folder, an address, an address on GitHub with a
// token stored.
func (s *State) repoOK(pdoc *config.Doc, origin string) {
	if !s.proseOn() {
		return
	}
	s.title(9)
	if s.isPractice(origin) {
		s.sayWrapped(fmt.Sprintf(textRepoOKPractice, origin))
		s.sayWrapped(fmt.Sprintf(textRepoOKPracticeNext, s.instance))
		return
	}
	name := pdoc.String("name")
	if name == "" {
		name = RepoName(origin)
	}
	s.sayWrapped(fmt.Sprintf(textRepoOK, name, pdoc.String("repo", "defaultBranch"), origin))
	switch {
	case !isAddress(origin):
		s.sayWrapped(fmt.Sprintf(textRepoOKFolder, s.instance))
	default:
		s.sayWrapped(fmt.Sprintf(textRepoOKAddress, s.instance))
		if pdoc.String("repo", "forge") == config.ForgeGitHub && pdoc.String("repo", "gitCredentialId") != "" {
			s.sayWrapped(textRepoOKGitHub)
		}
	}
}

// isAddress reports whether a repository is named by an address (a URL, or git's scp-like
// user@host:path) rather than a folder on this computer.
func isAddress(u string) bool {
	if strings.HasPrefix(strings.ToLower(u), "file://") {
		return false
	}
	return strings.Contains(u, "://") || sshHost(u) != ""
}

// sshHost is the host of an SSH address (ssh://[user@]host[:port]/path, or git's scp-like
// [user@]host:path, a colon before any slash and more than one letter before it, so a drive
// letter is no host); "" for any other.
func sshHost(u string) string {
	if rest, ok := strings.CutPrefix(u, "ssh://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
		host, _, _ = strings.Cut(host, ":")
		return host
	}
	if strings.Contains(u, "://") {
		return ""
	}
	i := strings.Index(u, ":")
	if i <= 1 || strings.ContainsAny(u[:i], `/\`) {
		return ""
	}
	host := u[:i]
	if j := strings.LastIndex(host, "@"); j >= 0 {
		host = host[j+1:]
	}
	return host
}

// pushCheck runs git.PushCheck from canonical: the default branch's tip to
// refs/heads/broodforge/<instanceName>/setup-check on the project's remote, with the stored git
// credential when the project names one, for every handoff value. It returns the remote's URL
// and, when the push would be refused, git's line; err is a failure before git could answer.
func (s *State) pushCheck(ctx context.Context, pdoc *config.Doc, canonical string) (url, refusal string, err error) {
	inst, err := s.instanceDoc()
	if err != nil {
		return "", "", toControl(err)
	}
	if inst == nil {
		return "", "", control.NewError(CodeNoConfig, s.instancePath()+" is missing; run setup")
	}
	b, err := s.backend(inst)
	if err != nil {
		return "", "", err
	}
	remote := pdoc.String("repo", "remote")
	if remote == "" {
		remote = "origin"
	}
	url, err = git.OriginURL(ctx, canonical, remote)
	if err != nil {
		return "", "", toControl(err)
	}
	branch := pdoc.String("repo", "defaultBranch")
	if branch == "" {
		if branch, err = git.HeadBranch(ctx, canonical); err != nil {
			return "", "", toControl(err)
		}
	}
	token, err := s.gitToken(inst, pdoc)
	if err != nil {
		return "", "", err
	}
	err = git.PushCheck(ctx, canonical, remote, "refs/heads/"+branch, "broodforge/"+s.instance+"/setup-check", b.Askpass(), token)
	clear(token)
	var ge *git.Error
	if errors.As(err, &ge) && ge.Code == git.CodePushCheck {
		return url, strings.TrimPrefix(ge.Message, "git push: "), nil
	}
	if err != nil {
		return "", "", toControl(err)
	}
	return url, "", nil
}

// gitToken is the project's stored git credential, nil when it names none. Under --check, which
// runs beside a bot, the store is read read-only and the credential file without the writer's
// sweep (ADR 0022, amended 2026-11-25).
func (s *State) gitToken(inst, pdoc *config.Doc) ([]byte, error) {
	cid := pdoc.String("repo", "gitCredentialId")
	if cid == "" {
		return nil, nil
	}
	if !s.check {
		svc, err := s.service()
		if err != nil {
			return nil, err
		}
		token, err := svc.Secret(cid)
		if err != nil {
			return nil, toControl(err)
		}
		return token, nil
	}
	key, err := s.keyPath(inst)
	if err != nil {
		return nil, err
	}
	r, err := store.OpenReadOnly(s.root)
	if err != nil {
		return nil, toControl(err)
	}
	defer r.Close()
	rec, err := credentials.Show(r, cid)
	if err != nil {
		return nil, toControl(err)
	}
	if rec.Status == credentials.StatusRemoved {
		return nil, mismatch("git-credential", cid, "no such credential")
	}
	v, err := credentials.OpenReader(credentials.StorePath(s.root), key)
	if err != nil {
		return nil, toControl(err)
	}
	token, err := v.Get(rec.StoreRef)
	if err != nil {
		return nil, toControl(err)
	}
	return token, nil
}

// pushEchoes are the check step's push lines, one per project whose canonical exists:
// `push  <project id>  ok`, or a failing `push  <project id>  <git's line>`.
func (s *State) pushEchoes(ctx context.Context) []Echo {
	var out []Echo
	for _, id := range s.projects() {
		pdoc, _, err := config.ReadDoc(s.projectPath(id))
		if err != nil || pdoc == nil {
			continue // the config and project steps name it
		}
		canonical := pdoc.String("repo", "canonical")
		if canonical == "" {
			canonical = s.canonicalDefault(id)
		}
		if !exists(canonical) {
			continue // the project step's fix names it
		}
		_, refusal, err := s.pushCheck(ctx, pdoc, canonical)
		switch {
		case err != nil:
			out = append(out, Echo{Text: "push  " + id + "  " + control.OneLine(err.Error())})
		case refusal != "":
			out = append(out, Echo{Text: "push  " + id + "  " + refusal})
		default:
			out = append(out, Echo{OK: true, Text: "push  " + id + "  ok"})
		}
	}
	return out
}

// defaultBranch writes project id's repo.defaultBranch from the clone's HEAD when the file has
// none.
func (s *State) defaultBranch(ctx context.Context, id string, pdoc *config.Doc, canonical string) (Line, error) {
	branch, err := git.HeadBranch(ctx, canonical)
	if err != nil {
		return Line{}, toControl(err)
	}
	if pdoc.String("repo", "defaultBranch") == "" {
		if err := pdoc.Set("", config.RawValue(branch), "repo", "defaultBranch"); err != nil {
			return Line{}, toControl(err)
		}
		if err := config.WriteDoc(s.projectPath(id), pdoc); err != nil {
			return Line{}, err
		}
	}
	return ok("project", canonical+"  "+branch), nil
}

// The defaults step's keys and values: timeouts 0, mode prompt.
var defaultKeys = []struct{ key, value string }{
	{"idleTimeoutMinutes", "0"}, {"promptTimeoutMinutes", "0"}, {"mode", `"prompt"`},
}

// stepDefaults writes the timeouts 0 and mode prompt where absent; the run that wrote the
// instance file wrote them with it.
func stepDefaults(_ context.Context, s *State) (Line, error) {
	const step = "defaults"
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	if inst == nil {
		return s.noConfig(step)
	}
	const want = "timeouts 0, mode prompt"
	var absent []string
	for _, k := range defaultKeys {
		if !inst.Has("defaults", k.key) {
			absent = append(absent, k.key)
		}
	}
	if len(absent) > 0 {
		if s.check {
			return fix(step, "defaults."+strings.Join(absent, ", defaults.")+" not set; run setup"), nil
		}
		for _, k := range defaultKeys {
			if !inst.Has("defaults", k.key) {
				if err := inst.Set("", []byte(k.value), "defaults", k.key); err != nil {
					return Line{}, toControl(err)
				}
			}
		}
		if err := config.WriteDoc(s.instancePath(), inst); err != nil {
			return Line{}, err
		}
		return ok(step, want), nil
	}
	raw := func(k string) string { v, _ := inst.Get("defaults", k); return strings.TrimSpace(string(v)) }
	have := fmt.Sprintf("timeouts %s and %s, mode %s", raw("idleTimeoutMinutes"), raw("promptTimeoutMinutes"), inst.String("defaults", "mode"))
	same := raw("idleTimeoutMinutes") == "0" && raw("promptTimeoutMinutes") == "0" && inst.String("defaults", "mode") == config.ModePrompt
	if same {
		have = want
	}
	if s.alone && !s.check && !same {
		yes, err := s.replace(step, have, want)
		if err != nil {
			return Line{}, err
		}
		if !yes {
			return skip(step, "kept "+have), nil
		}
		for _, k := range defaultKeys {
			if err := inst.Set("", []byte(k.value), "defaults", k.key); err != nil {
				return Line{}, toControl(err)
			}
		}
		if err := config.WriteDoc(s.instancePath(), inst); err != nil {
			return Line{}, err
		}
		return ok(step, want), nil
	}
	if s.wroteDefaults {
		return ok(step, have), nil
	}
	return skip(step, have), nil
}

// stepCheck runs `config check`, `spawn preflight`, `discord check` and the push check in
// process and echoes each line.
func stepCheck(ctx context.Context, s *State) (Line, error) {
	const step = "check"
	var echoes []Echo
	if s.env.Checks != nil {
		echoes = s.env.Checks(ctx, s.root)
	}
	echoes = append(echoes, s.discordEchoes(ctx)...)
	echoes = append(echoes, s.pushEchoes(ctx)...)
	if len(echoes) == 0 {
		return skip(step, "not run"), nil
	}
	failed := 0
	for _, e := range echoes {
		if !e.OK {
			failed++
		}
	}
	if failed == 0 {
		for _, e := range echoes[:len(echoes)-1] {
			if err := s.emit(ok(step, e.Text)); err != nil {
				return Line{}, err
			}
		}
		// S8.ok closes a run that guided the owner through something; a rerun on a finished
		// root, which titled no step, stays records alone.
		if s.titled != nil {
			s.title(10)
			s.say(textCheckOK)
		}
		return ok(step, echoes[len(echoes)-1].Text), nil
	}
	for _, e := range echoes {
		l := ok(step, e.Text)
		if !e.OK {
			l = fix(step, e.Text)
		}
		if err := s.emit(l); err != nil {
			return Line{}, err
		}
	}
	summary := fix(step, fmt.Sprintf("%d of %d lines failed; fix them and rerun", failed, len(echoes)))
	if s.check {
		return summary, nil
	}
	return summary, control.NewError(CodeCheckFailed, step)
}

// stepNext is the one closing line; under --check with a fix printed, what to run instead. It
// says the bot is running after `ok  start`, or under --check after `skip  start  serving`.
func stepNext(ctx context.Context, s *State) (Line, error) {
	if s.check && len(s.fixed) > 0 {
		if s.opt.DryRun {
			// Interim wording, the owner's review pending.
			return fix("next", "run broodforge setup --discord dry-run"), nil
		}
		return fix("next", "run broodforge setup"), nil
	}
	if s.opt.DryRun {
		return ok("next", textNextDryRun), nil
	}
	// The bot runs when the start step printed ok, whether a service or setup started it, or
	// under --check found it serving.
	l := ok("next", nextText(s.started, HostCommand(s.root)))
	if s.started && !s.check && !s.alone && s.proseOn() && s.sameAccount() {
		// A guided run on a same-account root goes on into the sign-in (decisions/
		// 0027-setup-guided.md, The sign-in on a same-account root).
		l.After = func() error { return s.login(ctx, "") }
	}
	return l, nil
}

// sameAccount reports whether the root's spawn backend is same-account (the template's when the
// instance file names none).
func (s *State) sameAccount() bool {
	inst, err := s.instanceDoc()
	if err != nil || inst == nil {
		return false
	}
	b := inst.String("spawn", "backend")
	return b == "" || b == config.BackendSameAccount
}
