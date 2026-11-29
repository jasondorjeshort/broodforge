// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/git"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// DefaultInstance is the instance name with no flag and no configured one.
const DefaultInstance = "main"

// State is one run: the flags, the resolved root and instance, the store setup opened, the
// project the config step settled, and the steps that printed fix under --check.
type State struct {
	opt    Options
	env    Env
	prompt *prompter
	log    *runLog // <root>/data/setup.log
	check  bool    // --check: report, change nothing
	alone  bool    // `setup <step>`: the one way a present key is replaced
	// guided: --guided, or a terminal without --yes (decisions/0027-setup-guided.md, The guided
	// run); the prose is printed when proseOn. current is the step running, for S0.failed;
	// titled the step numbers whose title this run printed; covered that a step's own text
	// explained the refusal, so S0.failed is not printed after it.
	guided  bool
	current string
	titled  map[int]bool
	covered bool

	root       string // absolute, slash form
	rootGiven  string // the root as given or typed, ~ expanded, before it is made absolute
	instance   string
	configured string // config/instance.json's instanceName when valid, else ""
	st         *store.Store

	project       string // the project id, once known
	repoURL       string // the repository URL, when given or asked
	wroteDefaults bool   // the config step wrote the defaults keys in this run
	fixed         []string

	// The Discord steps: the role question's answer once asked or given (nil: not yet), the
	// steps that wrote a config key in this run (a passing line after a poll is then ok).
	createRole  *bool
	channelsYes *bool // the channels question's answer once asked
	wrote       map[string]bool
	liveNote    string // the role line's note once discord.mode was switched
	// heldToken is a new bot token Discord did not answer for, held in memory, never stored,
	// while the token step's poll asks again (heldAsk: the replace question still to come).
	heldToken string
	heldAsk   bool

	// The start: the held control address, released before the bot starts; started once the
	// start step printed ok (or, under --check, found a bot serving), so next says the bot runs;
	// the bot's and the server's names for S9.live, as the Discord steps learned them.
	hold      *binding
	started   bool
	botName   string
	guildName string
	// bootAlone: `setup boot` alone, whose S11.on is followed by S11.notrunning or S11.handover.
	bootAlone bool
	// The lobby as the channels step settled it (name without the #, id), for Step 12's texts;
	// "" when the step did not run against Discord in this run.
	lobbyName, lobbyID string

	// --from: the export, read before the root is resolved, and what its import wrote.
	from     *config.ExportDoc
	imported []string
	ignored  []string // "<file> <key>": present keys holding another value than the export's
}

// DefaultRoot is the root with no --root: %ProgramData%\Broodforge\<instance> where the
// ProgramData variable is set, else /srv/broodforge/<instance>.
func DefaultRoot(lookup func(string) (string, bool), instance string) string {
	if pd, ok := lookup("ProgramData"); ok && pd != "" {
		return filepath.ToSlash(filepath.Join(pd, "Broodforge", instance))
	}
	return "/srv/broodforge/" + instance
}

// DefaultKeyFile is credentials.keyFile for a new instance file: on the droplet's default root
// /etc/broodforge/<instance>.key, elsewhere <instance>.key beside the root, outside the backup
// set (ADR 0022 and its ADR 0027 amendment).
func DefaultKeyFile(root, instance string) string {
	if root == "/srv/broodforge/"+instance {
		return "/etc/broodforge/" + instance + ".key"
	}
	return filepath.ToSlash(filepath.Join(filepath.Dir(filepath.FromSlash(root)), instance+".key"))
}

// practiceRepo is the repository answer that names the practice repository on a root with no
// project: the question's default, `--repo practice`, or --yes with no --repo
// (decisions/0027-setup-guided.md, The practice repository); on a root with a project the
// literal is refused bad-args. A folder named practice is ./practice.
const practiceRepo = "practice"

// textPracticeTaken is the refusal of `--repo practice` on a root that has a project. not 04: the
// coordinator's wording, the owner's review pending.
const textPracticeTaken = "--repo practice makes the practice repository on a root with no project; this root has one already."

// practiceBare is the practice repository's bare repository, <root>/projects/practice.git, the
// practice project's repo.//url.
func (s *State) practiceBare() string {
	return filepath.ToSlash(filepath.Join(s.root, "projects", practiceRepo+".git"))
}

// isPractice reports whether url is this root's practice repository.
func (s *State) isPractice(url string) bool { return url != "" && url == s.practiceBare() }

// absRepo is a repository named by a relative path made absolute against the working directory,
// slash form, before it is cloned (in <root>/projects) or written as repo.//url; a URL, an
// scp-like address (git's rule: a colon before any slash) and an absolute path are as given.
func absRepo(u string) string {
	if u == "" || strings.Contains(u, "://") || filepath.IsAbs(u) || strings.HasPrefix(u, "/") || strings.HasPrefix(u, `\`) {
		return u
	}
	if i := strings.Index(u, ":"); i > 0 && !strings.ContainsAny(u[:i], `/\`) {
		return u
	}
	abs, err := filepath.Abs(u)
	if err != nil {
		return u
	}
	return filepath.ToSlash(abs)
}

// tempDirHolding is the root step's test of a live root inside the OS temporary directory
// (decisions/0027-setup-guided.md, The guided run): the temporary directory, slash form, when the
// root or an ancestor is the same file as it, else "". The scripted Discord, --discord dry-run and
// a run without Discord are exempt.
func (s *State) tempDirHolding() string {
	if s.env.Discord == nil || s.env.FakeDiscord || s.opt.DryRun {
		return ""
	}
	tempDir := os.TempDir
	if s.env.TempDir != nil {
		tempDir = s.env.TempDir
	}
	temp := tempDir()
	if temp == "" || !inside(s.root, temp) {
		return ""
	}
	return filepath.ToSlash(temp)
}

// rootRefusal is the root step's refusal of the root as a record's detail, "" when it may be
// used, and the guided run's text for it: inside the temporary directory (tempDirHolding, S1.temp), or
// the root or its key file inside a git working tree (gitTree, S1.gittree), where a commit could
// carry the key and the tokens it seals (a root and key once landed in a checkout from an
// unexpanded ~, hidden there by a `*~` ignore pattern).
func (s *State) rootRefusal() (record, text string) {
	if tildeLeft(s.rootGiven) {
		return fmt.Sprintf(recordTilde, s.rootGiven), fmt.Sprintf(textTilde, s.rootGiven)
	}
	if s.isHome(s.root) {
		return fmt.Sprintf(recordHome, s.root), fmt.Sprintf(textHome, s.root, s.root)
	}
	if temp := s.tempDirHolding(); temp != "" {
		return fmt.Sprintf(recordTemp, s.root, temp), fmt.Sprintf(textTemp, s.root, temp)
	}
	if top := gitTree(s.root); top != "" {
		return fmt.Sprintf(recordGitTree, s.root, top), fmt.Sprintf(textGitTree, s.root, top)
	}
	var inst *config.Doc
	if d, err := s.instanceDoc(); err == nil {
		inst = d
	}
	if key, err := s.keyPath(inst); err == nil && key != "" {
		if top := gitTree(filepath.Dir(filepath.FromSlash(key))); top != "" {
			key = filepath.ToSlash(key)
			return fmt.Sprintf(recordGitTreeKey, key, top), fmt.Sprintf(textGitTreeKey, key, top)
		}
	}
	return "", ""
}

// isHome reports whether dir is the home directory itself, which --root ~ would make the root.
func (s *State) isHome(dir string) bool {
	if s.env.Home == nil {
		return false
	}
	h, err := s.env.Home()
	if err != nil || h == "" {
		return false
	}
	a, errA := os.Stat(filepath.FromSlash(dir))
	b, errB := os.Stat(h)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// gitTree is the top of the git working tree holding dir, slash form: the nearest of dir and its
// ancestors with a .git entry (a directory, or a worktree's file), as written and with every link
// resolved (resolveLinks); "" when there is none. dir need not exist.
func gitTree(dir string) string {
	written := filepath.Clean(filepath.FromSlash(dir))
	for _, p := range []string{written, resolveLinks(written)} {
		for d := p; ; d = filepath.Dir(d) {
			if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
				return filepath.ToSlash(d)
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return ""
}

// expandHome is p with a leading ~, ~/ or ~\ made the home directory, slash form: PowerShell and
// cmd pass ~ on as written, and so does bash inside --root=~/x. Any other p, and p when the home
// directory is unknown, is as given.
func expandHome(p string, home func() (string, error)) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p
	}
	h, err := home()
	if err != nil || h == "" {
		return p
	}
	rest := p[1:]
	if strings.HasPrefix(p, `~\`) {
		// A Windows spelling: its separators are slashes on every host, Unix's Join included.
		rest = strings.ReplaceAll(rest, `\`, "/")
	}
	return filepath.ToSlash(filepath.Join(h, rest))
}

// tildeLeft reports whether a path still starts with ~ after expandHome: ~user/x, or ~ when the
// home directory is unknown. Setup refuses it rather than make a folder named ~... .
func tildeLeft(p string) bool { return strings.HasPrefix(p, "~") }

// asking reports whether a question is put to the owner: a terminal or --guided, not --yes,
// not --check.
func (s *State) asking() bool { return s.prompt.tty && !s.prompt.yes && !s.check }

// inside reports whether dir or one of its ancestors is the same file as other (os.SameFile, so
// letter case and a second spelling of the same folder cannot hide it); dir need not exist. The
// walk is made on dir as written and on dir with every link on its existing part resolved, so a
// root reached through a junction or symlink into the temporary directory is inside it too.
func inside(dir, other string) bool {
	target, err := os.Stat(other)
	if err != nil {
		return false
	}
	written := filepath.Clean(filepath.FromSlash(dir))
	for _, p := range []string{written, resolveLinks(written)} {
		for d := p; ; d = filepath.Dir(d) {
			if st, err := os.Stat(d); err == nil && os.SameFile(st, target) {
				return true
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return false
}

// maxLinks bounds the links resolveLinks follows (a loop of links ends there).
const maxLinks = 40

// resolveLinks is p with every link on its existing part followed, by hand: a link is what
// Lstat reports as a symlink or irregular (a Windows directory junction), read with os.Readlink,
// since filepath.EvalSymlinks does not follow a junction (docs/reference/go-on-windows.md). The
// part past the first missing component is kept as written; a link that cannot be read ends the
// walk with the rest as written.
func resolveLinks(p string) string {
	for range maxLinks {
		vol := filepath.VolumeName(p)
		parts := strings.Split(strings.Trim(p[len(vol):], `/\`), string(filepath.Separator))
		cur := vol + string(filepath.Separator)
		followed := false
		for i, part := range parts {
			if part == "" {
				continue
			}
			next := filepath.Join(cur, part)
			fi, err := os.Lstat(next)
			if err != nil {
				return filepath.Join(append([]string{next}, parts[i+1:]...)...)
			}
			if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				if t, err := os.Readlink(next); err == nil {
					if !filepath.IsAbs(t) {
						t = filepath.Join(cur, t)
					}
					p = filepath.Clean(filepath.Join(append([]string{t}, parts[i+1:]...)...))
					followed = true
					break
				}
			}
			cur = next
		}
		if !followed {
			return filepath.Clean(cur)
		}
	}
	return p
}

// resolve settles the instance name and the root before anything is written: the flags, the
// root's own instance file, then the defaults, asked for when no flag gives them (--yes takes
// the default; --check never asks).
func (s *State) resolve() error {
	lookup := s.env.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
		s.env.LookupEnv = lookup
	}
	s.instance = s.opt.Instance
	if s.asking() && (s.opt.Root == "" || s.opt.Instance == "" && !s.rootNamesInstance()) {
		s.title(1)
		s.say(textRootAsk)
	}
	if s.opt.Root != "" {
		s.rootGiven = s.opt.Root
		abs, err := filepath.Abs(s.opt.Root)
		if err != nil {
			return err
		}
		s.root = filepath.ToSlash(abs)
		// The root's own name: the default for --instance, and an address to probe besides.
		if d, _, err := config.ReadDoc(s.instancePath()); err == nil && d != nil && d.Has("instanceName") {
			s.configured = d.String("instanceName")
			if !config.ValidInstanceName(s.configured) {
				if s.instance == "" {
					return mismatch("config", "instanceName "+quote(s.configured), "no name that can name the control pipe; pass --instance")
				}
				s.configured = ""
			} else if s.instance == "" {
				s.instance = s.configured
			}
		}
	}
	if s.instance == "" {
		def := DefaultInstance
		if s.from != nil {
			// --from: the export's instance name is the shown default.
			if n := s.from.Instance.String("instanceName"); config.ValidInstanceName(n) {
				def = n
			}
		}
		s.instance = def
		if !s.check {
			name, err := s.prompt.Prompt("root", "instance", textInstancePrompt, def)
			if err != nil {
				return err
			}
			s.instance = name
		}
	}
	if !config.ValidInstanceName(s.instance) {
		return control.NewError("bad-args", "instance name "+quote(s.instance)+": want 1 to 64 of [A-Za-z0-9._-], starting with a letter or digit")
	}
	if s.root == "" {
		def := DefaultRoot(lookup, s.instance)
		s.root = def
		for !s.check {
			r, err := s.prompt.Prompt("root", "root", textRootPrompt, def)
			if err != nil {
				return err
			}
			s.rootGiven = expandHome(r, s.env.Home)
			abs, err := filepath.Abs(filepath.FromSlash(s.rootGiven))
			if err != nil {
				return err
			}
			s.root = filepath.ToSlash(abs)
			// Guided, a folder the root step would refuse is named and asked again; otherwise
			// the refusal is the run's (runAll).
			if _, text := s.rootRefusal(); text != "" && s.proseOn() && s.asking() {
				s.sayWrapped(text)
				continue
			}
			break
		}
	}
	return nil
}

// rootNamesInstance reports whether --root names a root whose instance file gives a valid
// instance name, so the instance question is not asked.
func (s *State) rootNamesInstance() bool {
	abs, err := filepath.Abs(s.opt.Root)
	if err != nil {
		return false
	}
	d, _, err := config.ReadDoc(config.InstancePath(filepath.ToSlash(abs)))
	return err == nil && d != nil && config.ValidInstanceName(d.String("instanceName"))
}

func quote(s string) string { return `"` + s + `"` }

// readExport reads --from's export and checks it against this binary's schema: a key the
// schema rejects, or a newer schemaVersion, is mismatch-config naming it.
func (s *State) readExport() error {
	path, err := filepath.Abs(s.opt.From)
	if err != nil {
		return control.NewError("bad-args", "--from: "+err.Error())
	}
	e, err := config.ReadExport(path)
	var inv *config.InvalidError
	switch {
	case errors.As(err, &inv):
		var found []string
		for _, p := range inv.Problems {
			found = append(found, p.String())
		}
		// Wording pending the owner's review (the coordinator's interim text).
		return control.NewError("mismatch-config", "export "+filepath.ToSlash(path)+" has "+strings.Join(found, ", ")+
			"; fix the file or export it again with this version")
	case err != nil:
		return control.NewError("bad-args", "--from: "+control.OneLine(err.Error()))
	}
	s.from = e
	return nil
}

// importExport is `config import` inside the run, once the address is bound: the export's copy
// at <root>/data/config-export.json (unless --from names it), then its files written, absent
// keys only. The config step's line reports what it wrote.
func (s *State) importExport() error {
	// The project is settled over the files the import will leave, before it writes any: a
	// refusal here (needs-input-project) leaves the root as it was.
	if _, err := s.resolveProject(); err != nil {
		return err
	}
	src, err := filepath.Abs(s.opt.From)
	if err != nil {
		return err
	}
	dst := filepath.Join(s.root, "data", config.ExportName)
	if filepath.Clean(src) != filepath.Clean(dst) { // a copy onto itself would only rewrite it
		b, err := os.ReadFile(src)
		if err != nil {
			return control.NewError("bad-args", "--from: "+control.OneLine(err.Error()))
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			return err
		}
	}
	// The host-bound keys are filled from this host's templates as the files are written, so no
	// file is left with an empty repo.canonical whatever the run does next.
	wrote, err := config.Import(s.root, s.from, config.ImportOptions{InstanceName: s.instance,
		Instance: s.instanceTemplate(), Project: s.projectTemplate})
	if err != nil {
		return toControl(err)
	}
	for _, w := range wrote {
		// The relay key never travels (05-debug-interface-credentials.md, The relay key and
		// Claude's terms): an export that had it on says so on stderr, as a waiting fix's note
		// does, but not under --json, whose stderr is the wire object only.
		if text := w.RelayWarning(filepath.ToSlash(s.opt.From)); text != "" && s.env.Stderr != nil && !s.opt.JSON {
			fmt.Fprintln(s.env.Stderr, "warning: "+text)
		}
		if w.NotWritten {
			continue
		}
		if len(w.Keys) > 0 || len(w.Ignored) == 0 {
			s.imported = append(s.imported, w.String())
		}
		for _, k := range w.Ignored {
			s.ignored = append(s.ignored, w.File+" "+k)
		}
	}
	return nil
}

// instanceTemplate is the instance file setup writes on this host.
func (s *State) instanceTemplate() *config.Doc {
	return config.SetupInstance(config.SetupOptions{InstanceName: s.instance,
		KeyFile: DefaultKeyFile(s.root, s.instance), Install: filepath.ToSlash(s.env.Install)})
}

// projectTemplate is the host-bound part of a project file on this host: its canonical under
// the root.
func (s *State) projectTemplate(id string) *config.Doc {
	return config.SetupProject(config.SetupProjectOptions{ID: id, Canonical: s.canonicalDefault(id)})
}

func (s *State) canonicalDefault(id string) string {
	return filepath.ToSlash(filepath.Join(s.root, "projects", id))
}

// instancePath and projectPath are the config files.
func (s *State) instancePath() string { return config.InstancePath(s.root) }

func (s *State) projectPath(id string) string {
	return filepath.ToSlash(filepath.Join(config.Dir(s.root), "projects", id+".json"))
}

// instanceDoc is config/instance.json; nil when it is absent.
func (s *State) instanceDoc() (*config.Doc, error) {
	d, _, err := config.ReadDoc(s.instancePath())
	return d, err
}

// keyPath is the store key's file as the bot will read it: BROODFORGE_KEY_FILE, else the
// instance file's credentials.keyFile, else the default beside the root.
func (s *State) keyPath(inst *config.Doc) (string, error) {
	configured := DefaultKeyFile(s.root, s.instance)
	if inst != nil && inst.String("credentials", "keyFile") != "" {
		configured = inst.String("credentials", "keyFile")
	}
	p, err := credentials.KeyPath(s.root, s.instance, configured, s.env.LookupEnv)
	if err != nil {
		return "", toControl(err)
	}
	return p, nil
}

// projectIDRE is 03's project id rule.
var projectIDRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

var notIDChars = regexp.MustCompile(`[^a-z0-9-]+`)
var hyphens = regexp.MustCompile(`-{2,}`)

// RepoName is the repository's name in its URL or path: the last segment, `.git` removed.
func RepoName(url string) string {
	u := strings.TrimRight(strings.TrimSpace(url), `/\`)
	if i := strings.LastIndexAny(u, `/\:`); i >= 0 {
		u = u[i+1:]
	}
	return strings.TrimSuffix(u, ".git")
}

// DeriveProjectID is the companion's id rule: the repository's name lowered, runs outside
// [a-z0-9-] made -, collapsed, cut to 32. It is valid when it starts with a letter (03).
func DeriveProjectID(url string) (string, bool) {
	id := strings.ToLower(RepoName(url))
	id = notIDChars.ReplaceAllString(id, "-")
	id = hyphens.ReplaceAllString(id, "-")
	if len(id) > 32 {
		id = id[:32]
	}
	return id, projectIDRE.MatchString(id)
}

// projects is the ids of config/projects/*.json, sorted; with --from (not --check), the
// export's projects too, so the project is settled over the files the import leaves.
func (s *State) projects() []string {
	var ids []string
	if ents, err := os.ReadDir(filepath.Join(config.Dir(s.root), "projects")); err == nil {
		for _, e := range ents {
			if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && !e.IsDir() {
				ids = append(ids, id)
			}
		}
	}
	if s.from != nil && !s.check {
		for _, id := range s.from.IDs {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// resolveProject settles the project id and, when one is given or asked, the repository URL:
// --project, else the id derived from --repo or the asked URL; with no --repo, a root with one
// project file names it. Under --check nothing is asked: ok is false when it stays unknown.
func (s *State) resolveProject() (bool, error) {
	if s.project != "" {
		return true, nil
	}
	if s.opt.Project != "" && !projectIDRE.MatchString(s.opt.Project) {
		return false, control.NewError("bad-args", "--project "+quote(s.opt.Project)+": want "+projectIDRE.String())
	}
	if err := checkRepoURL(s.opt.Repo); err != nil {
		return false, err
	}
	s.repoURL = s.opt.Repo
	if s.repoURL == "" {
		have := s.projects()
		switch {
		case s.opt.Project != "":
			s.project = s.opt.Project
			s.storedURL()
			return true, nil
		case len(have) == 1:
			s.project = have[0]
			s.storedURL()
			return true, nil
		case len(have) > 1:
			if s.check {
				return false, nil
			}
			return false, needsInput("project", "project")
		case s.check:
			return false, nil
		}
		// A root with no project: Enter (and --yes) takes the practice repository.
		if s.asking() {
			s.title(2)
			s.say(textRepoAsk + "\n")
		}
		for {
			url, err := s.prompt.Prompt("repo", "repo", textRepoPrompt, practiceRepo)
			if err != nil {
				return false, err
			}
			url = expandHome(url, s.env.Home)
			if tildeLeft(url) {
				if s.proseOn() && s.asking() {
					s.sayWrapped(fmt.Sprintf(textTilde, url))
					continue
				}
				return false, control.NewError("bad-args", url+": "+fmt.Sprintf(recordTilde, "it"))
			}
			if err := checkRepoURL(url); err != nil {
				if s.proseOn() && s.asking() {
					s.sayWrapped(textRepoSecret) // S1.repo-secret, then the prompt again
					continue
				}
				return false, err
			}
			s.repoURL = url
			break
		}
	}
	if s.repoURL == practiceRepo {
		// The practice repository is for a root with no project only (decisions/
		// 0027-setup-guided.md, The practice repository).
		if len(s.projects()) > 0 {
			return false, control.NewError("bad-args", textPracticeTaken)
		}
		s.repoURL = s.practiceBare()
	}
	s.repoURL = absRepo(s.repoURL)
	if s.opt.Project != "" {
		s.project = s.opt.Project
		return true, nil
	}
	id, ok := DeriveProjectID(s.repoURL)
	for !ok {
		if s.check {
			return false, nil
		}
		s.title(2)
		asked, err := s.prompt.Prompt("project", "project", textProjectID, "")
		if err != nil {
			return false, err
		}
		id, ok = asked, projectIDRE.MatchString(asked)
	}
	s.project = id
	return true, nil
}

// storedURL takes the repository URL the settled project's file keeps (config.SetupURLKey),
// when no flag gave one.
func (s *State) storedURL() {
	if d, _, err := config.ReadDoc(s.projectPath(s.project)); err == nil && d != nil {
		s.repoURL = d.String("repo", config.SetupURLKey)
	} else if s.from != nil && s.from.Projects[s.project] != nil {
		s.repoURL = s.from.Projects[s.project].String("repo", config.SetupURLKey)
	}
}

// checkRepoURL refuses a repository URL carrying a credential: it would be written to the
// project file and travel in an export.
func checkRepoURL(u string) error {
	if config.RepoURLCredential(u) {
		return control.NewError("bad-args", "the repository URL carries a credential; pass it without the user and "+
			"password, and add the token with setup git-credential")
	}
	return nil
}

// backend is the spawn backend the instance file names, for the askpass helper of the clone.
func (s *State) backend(inst *config.Doc) (spawn.Backend, error) {
	name := inst.String("spawn", "backend")
	if name == "" {
		name = config.BackendSameAccount
	}
	b, err := spawn.New(spawn.Config{Backend: name, Install: inst.String("paths", "install")})
	if err != nil {
		return nil, toControl(err)
	}
	return b, nil
}

// asControl is errors.As for a *control.Error.
func asControl(err error, ce **control.Error) bool { return errors.As(err, ce) }

// toControl maps a refusal of the packages setup calls to a control error with its code.
func toControl(err error) error {
	if err == nil {
		return nil
	}
	var ce *control.Error
	if errors.As(err, &ce) {
		return ce
	}
	if e, ok := credentials.IsRefusal(err); ok {
		return control.NewError(e.Code, e.Message)
	}
	var ge *git.Error
	if errors.As(err, &ge) {
		return control.NewError(ge.Code, ge.Message)
	}
	var se *spawn.Error
	if errors.As(err, &se) {
		return control.NewError(se.Code, se.Message)
	}
	var inv *config.InvalidError
	if errors.As(err, &inv) {
		return control.NewError("bad-config", inv.Error())
	}
	return err
}
