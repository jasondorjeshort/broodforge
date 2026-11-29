// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/git/gittest"
	"github.com/jasondorjeshort/broodforge/internal/setup"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/spawn/spawntest"
)

// TestMain makes this test binary the stand-in engine when the engine step runs it with
// spawntest.Env set: its --version prints 2.1.296 (Claude Code).
func TestMain(m *testing.M) {
	spawntest.Main()
	os.Exit(m.Run())
}

// syncBuffer is a bytes.Buffer safe for a run writing while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeClock advances by each Sleep, so a poll runs out at once.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time        { return c.now }
func (c *fakeClock) Sleep(d time.Duration) { c.now = c.now.Add(d) }

// fixture is one test's world: a bare repository holding main, the stand-in engine, a root
// under the test's directory and an instance name no other run uses (pipe names are machine-wide).
type fixture struct {
	t        *testing.T
	dir      string
	root     string
	instance string
	repo     string
	engine   string // "" leaves the engine off PATH
	// fake is the scripted Discord the five Discord steps call; nil leaves them out.
	fake *discord.FakeSetup
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	_, remote := gittest.Project(t, filepath.Join(dir, "src"), "demo")
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(spawntest.Env, "1")
	t.Setenv("BROODFORGE_KEY_FILE", "")
	return &fixture{t: t, dir: dir, root: filepath.ToSlash(filepath.Join(dir, "r", "root")), instance: "t-" + hex.EncodeToString(b[:]),
		repo: remote, engine: filepath.ToSlash(exe)}
}

func (f *fixture) env(stdin io.Reader, stdout io.Writer) setup.Env {
	env := setup.Env{
		Stdin: stdin, Stdout: stdout, Stderr: io.Discard,
		LookupEnv: func(k string) (string, bool) {
			if k == "ProgramData" {
				return filepath.Join(f.dir, "programdata"), true
			}
			if k == "BROODFORGE_KEY_FILE" {
				return "", false
			}
			return os.LookupEnv(k)
		},
		// The engine alone is on this PATH: no git, so no engine.gitBashPath (TestEngineGitBash).
		LookPath: func(name string) (string, error) {
			if f.engine == "" || !strings.HasPrefix(name, "claude") {
				return "", errors.New("not found")
			}
			return f.engine, nil
		},
		// A home of the test's own: the engine search looks in its .local/bin.
		Home: func() (string, error) { return filepath.Join(f.dir, "home"), nil },
		// The pinned place under the test's directory on every host, so an engine pinned on the
		// host running the tests is never run.
		PinnedEngine: func() string { return filepath.Join(f.dir, "programdata", "Broodforge", "engine", "claude.exe") },
		Clock:        &fakeClock{now: time.Unix(0, 0)},
		Install:      f.dir,
		// The fixture's scripted Discord is not marked FakeDiscord, so the root is judged against
		// the temporary directory: one that holds no fixture root (TestTempRoot injects its own).
		TempDir: func() string { return filepath.Join(f.dir, "no-temp") },
		Checks: func(context.Context, string) []setup.Echo {
			return []setup.Echo{{OK: true, Text: "config check  ok  1  0"}, {OK: true, Text: "spawn preflight  ok  backend  same-account"}}
		},
	}
	if f.fake != nil {
		env.Discord = f.fake.API
	}
	return env
}

func (f *fixture) opts(mod ...func(*setup.Options)) setup.Options {
	o := setup.Options{Root: f.root, Instance: f.instance, Repo: f.repo, Yes: true, Wait: time.Second}
	for _, m := range mod {
		m(&o)
	}
	return o
}

// run runs setup and returns its stdout and refusal code ("" for none).
func (f *fixture) run(stdin string, mod ...func(*setup.Options)) (string, string) {
	f.t.Helper()
	var out syncBuffer
	err := setup.Run(context.Background(), f.opts(mod...), f.env(strings.NewReader(stdin), &out))
	return out.String(), code(err)
}

// runTTY is run with stdin a terminal: the questions are asked, not refused.
func (f *fixture) runTTY(stdin io.Reader, mod ...func(*setup.Options)) (string, string) {
	f.t.Helper()
	var out syncBuffer
	env := f.env(stdin, &out)
	env.TTY = true
	err := setup.Run(context.Background(), f.opts(mod...), env)
	return out.String(), code(err)
}

// lineThenFail gives one empty line (the key's Enter), then fails every read.
type lineThenFail struct{ done bool }

func (r *lineThenFail) Read(p []byte) (int, error) {
	if r.done {
		return 0, errors.New("the terminal went away")
	}
	r.done = true
	return copy(p, "\n"), nil
}

func code(err error) string {
	if err == nil {
		return ""
	}
	var ce *control.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return "error: " + err.Error()
}

// results is each line's first two columns: `ok root`.
func results(out string) []string {
	var r []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(l, "  ", 3)
		if len(f) >= 2 {
			r = append(r, f[0]+" "+f[1])
		}
	}
	return r
}

var discordSteps = []string{"token", "application", "guild", "channels", "role"}

func TestSteps(t *testing.T) {
	f := newFixture(t)
	out, c := f.run("")
	if c != "" {
		t.Fatalf("setup refused %s:\n%s", c, out)
	}
	want := []string{"ok root", "ok config", "ok key", "ok engine"}
	for _, s := range discordSteps {
		want = append(want, "skip "+s)
	}
	want = append(want, "skip git-credential", "ok project", "ok defaults", "ok check", "ok check", "ok check", "skip boot", "skip start", "ok next")
	if got := results(out); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("lines:\n%s\nwant %v", out, want)
	}
	for _, s := range discordSteps {
		if !strings.Contains(out, "skip  "+s+"  no Discord\n") {
			t.Errorf("no `skip  %s  no Discord`:\n%s", s, out)
		}
	}
	c2, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config does not load after setup: %v", err)
	}
	in := c2.Instance
	if in.InstanceName != f.instance || in.Engine.Path != f.engine || in.Engine.Version != "2.1.296" || in.Defaults.Mode != config.ModePrompt ||
		strings.Join(in.Privacy.Allow, ",") != "broodforge,broodforge-engine" {
		t.Errorf("instance: %+v", in)
	}
	if len(c2.Projects) != 1 || c2.Projects[0].ID != "demo" || c2.Projects[0].Repo.DefaultBranch != "main" {
		t.Errorf("projects: %+v", c2.Projects)
	}
	if _, err := os.Stat(filepath.Join(f.root, "projects", "demo", "README")); err != nil {
		t.Errorf("no clone: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(f.root, "config", "instance.json")); err != nil || !bytes.Contains(b, []byte(`"//"`)) {
		t.Errorf("instance.json has no comments: %v", err)
	}
	// No starter (the fixture's Env sets none), so nothing started: the closing line names the
	// binary and the root.
	if !strings.Contains(out, "skip  start  no starter\n") {
		t.Errorf("no `skip  start  no starter`:\n%s", out)
	}
	if want := "ok  next  Setup done. Nothing is running yet: start the bot with " + setup.HostCommand(f.root) +
		" serve, then in Discord run /register and /credential add.\n"; !strings.HasSuffix(out, want) || !strings.Contains(want, " --root "+f.root+" serve") {
		t.Errorf("closing line:\n%s\nwant %q", out, want)
	}
}

// TestNextService: on a live root with a service installed, the start step starts it and the
// closing line says the bot is running (the owner's answer 2026-10-31 keeps the old line there).
func TestNextService(t *testing.T) {
	f := withFake(newFixture(t), fresh())
	clk := &syncClock{now: time.Unix(0, 0)}
	bot := newStandin(t, f, clk, serving)
	var out syncBuffer
	env := f.env(strings.NewReader(tokA+"\n"), &out)
	env.Clock = clk
	env.ServiceInstalled = func(string, string) (string, bool) { return "Broodforge-" + f.instance, true }
	env.ServiceStart = func(string) error { return bot.listen() }
	if err := setup.Run(context.Background(), f.opts(), env); err != nil {
		t.Fatalf("setup: %v\n%s", err, out.String())
	}
	addr, _ := control.Address(f.root, f.instance)
	if want := "\nok  start  Broodforge-" + f.instance + "  " + addr + "\nok  next  the bot is running. "; !strings.Contains(out.String(), want) {
		t.Errorf("closing lines:\n%s\nwant %q", out.String(), want)
	}
}

// TestGitCredentialPrompt: the hidden question names the repository URL the token pushes to.
func TestGitCredentialPrompt(t *testing.T) {
	f := newFixture(t)
	var out, prompts syncBuffer
	env := f.env(strings.NewReader("\n\n"), &out) // the key's Enter, then Enter defers the token
	env.TTY, env.Stderr = true, &prompts
	if err := setup.Run(context.Background(), f.opts(func(o *setup.Options) { o.Yes = false }), env); err != nil {
		t.Fatalf("setup: %v\n%s", err, out.String())
	}
	want := "Token for pushes to " + f.repo + " (not shown; Enter to add later with setup git-credential):"
	if !strings.Contains(prompts.String(), want) {
		t.Errorf("prompts:\n%s\nwant %q", prompts.String(), want)
	}
}

// TestRerun is prediction 1 of ADR 0027: a rerun prints only ok and skip and changes no file.
func TestRerun(t *testing.T) {
	f := newFixture(t)
	if out, c := f.run(""); c != "" {
		t.Fatalf("first run refused %s:\n%s", c, out)
	}
	before := snapshot(t, f.root)
	out, c := f.run("")
	if c != "" {
		t.Fatalf("rerun refused %s:\n%s", c, out)
	}
	for _, r := range results(out) {
		if !strings.HasPrefix(r, "ok ") && !strings.HasPrefix(r, "skip ") {
			t.Errorf("rerun printed %q:\n%s", r, out)
		}
	}
	for _, s := range []string{"root", "config", "key", "engine", "project", "defaults"} {
		if !strings.Contains(out, "skip  "+s+"  ") {
			t.Errorf("rerun: %s is not skip:\n%s", s, out)
		}
	}
	if after := snapshot(t, f.root); after != before {
		t.Errorf("the rerun changed config/ or the key")
	}
	// --check on the configured root: every line passes.
	out, c = f.run("", func(o *setup.Options) { o.Check = true })
	if c != "" {
		t.Errorf("--check on a configured root refused %s:\n%s", c, out)
	}
}

// TestCheckLeavesStoreTemp: --check on a configured root with the scripted Discord reads the
// stored bot token as a reader, so a write's temp file beside the store, which a serving bot may
// be about to rename, survives it (ADR 0022, amended 2026-11-25).
func TestCheckLeavesStoreTemp(t *testing.T) {
	f := withFake(newFixture(t), fresh())
	if out, c := f.run(tokA + "\n"); c != "" {
		t.Fatalf("setup refused %s:\n%s", c, out)
	}
	pending := filepath.Join(f.root, "credentials", ".store-456.json")
	if err := os.WriteFile(pending, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, c := f.run("", func(o *setup.Options) { o.Check = true })
	if c != "" || !strings.Contains(out, "skip  token  ") || !strings.Contains(out, "ok  check  discord check  guild  3000  Test\n") {
		t.Fatalf("--check refused %s:\n%s", c, out)
	}
	if _, err := os.Stat(pending); err != nil {
		t.Errorf("--check removed the writer's temp file: %v", err)
	}
}

// snapshot is config/ and the key file, as one string.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range []string{filepath.Join(root, "config"), filepath.Dir(root)} {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || (dir != filepath.Join(root, "config") && filepath.Ext(p) != ".key") {
				return nil
			}
			c, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			b.WriteString(p + "\n" + string(c))
			return nil
		})
	}
	return b.String()
}

func TestRefusals(t *testing.T) {
	t.Run("check on an empty root", func(t *testing.T) {
		f := newFixture(t)
		out, c := f.run("", func(o *setup.Options) { o.Check = true })
		if c != setup.CodeCheckFailed {
			t.Fatalf("code %q:\n%s", c, out)
		}
		for _, s := range []string{"root", "config", "key", "engine", "git-credential", "project", "defaults", "next"} {
			if !strings.Contains(out, "fix  "+s+"  ") {
				t.Errorf("no fix for %s:\n%s", s, out)
			}
		}
		if _, err := os.Stat(filepath.Dir(f.root)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("--check created %s: %v", filepath.Dir(f.root), err)
		}
	})
	t.Run("needs-input-repo off a terminal without --yes", func(t *testing.T) {
		// --yes takes the practice repository (TestPractice); off a terminal without it the
		// repository question is refused as every question is.
		f := newFixture(t)
		_, c := f.run("", func(o *setup.Options) { o.Repo, o.Yes = "", false })
		if c != "needs-input-repo" {
			t.Errorf("code %q", c)
		}
	})
	t.Run("needs-input-project", func(t *testing.T) {
		f := newFixture(t)
		_, c := f.run("", func(o *setup.Options) { o.Repo = filepath.ToSlash(filepath.Join(f.dir, "9lives.git")) })
		if c != "needs-input-project" {
			t.Errorf("code %q", c)
		}
	})
	t.Run("needs-input-root off a terminal", func(t *testing.T) {
		f := newFixture(t)
		_, c := f.run("", func(o *setup.Options) { o.Yes, o.Instance = false, "" })
		if c != "needs-input-root" {
			t.Errorf("code %q", c)
		}
	})
	t.Run("timeout-engine", func(t *testing.T) {
		f := newFixture(t)
		f.engine = ""
		out, c := f.run("")
		if c != "timeout-engine" || !strings.Contains(out, "fix  engine  install Claude Code\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("mismatch-key and setup key", func(t *testing.T) {
		f := newFixture(t)
		if out, c := f.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		key := filepath.Join(filepath.Dir(f.root), f.instance+".key")
		if err := os.Chmod(key, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(key, []byte("placeholder\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, c := f.run(""); c != "mismatch-key" {
			t.Errorf("code %q:\n%s", c, out)
		}
		out, c := f.run("", func(o *setup.Options) { o.Step = "key" })
		if c != "" || !strings.Contains(out, "old  ") || !strings.Contains(out, "\nok  key  ") {
			t.Errorf("setup key: code %q:\n%s", c, out)
		}
		// With an entry in the store, a new key would make it unreadable: key-in-use.
		if out, c := f.run("ghp_example\n", func(o *setup.Options) { o.Step = "git-credential" }); c != "" {
			t.Fatalf("setup git-credential: %s:\n%s", c, out)
		}
		if out, c := f.run("", func(o *setup.Options) { o.Step = "key" }); c != setup.CodeKeyInUse {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("mismatch-engine", func(t *testing.T) {
		f := newFixture(t)
		if out, c := f.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		t.Setenv(spawntest.EnvVersion, "2.1.300")
		if out, c := f.run(""); c != "mismatch-engine" {
			t.Errorf("code %q:\n%s", c, out)
		}
		out, c := f.run("", func(o *setup.Options) { o.Step = "engine" })
		if c != "" || !strings.Contains(out, "ok  engine  "+f.engine+"  2.1.300") {
			t.Errorf("setup engine: code %q:\n%s", c, out)
		}
	})
	t.Run("refused-project", func(t *testing.T) {
		f := newFixture(t)
		f.repo = filepath.ToSlash(filepath.Join(f.dir, "missing", "demo.git"))
		out, c := f.run("")
		if c != "refused-project" || !strings.Contains(out, "; add the token with setup git-credential and rerun") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
}

// TestConfigKeys is the rerun rule on a present, hand-written instance file: absent keys are
// written, present ones kept; privacy.allow without the service accounts is mismatch-config,
// and `setup config` adds them to the owner's list.
func TestConfigKeys(t *testing.T) {
	f := newFixture(t)
	hand := `{ "//": "by hand", "schemaVersion": 1, "instanceName": "` + f.instance + `",
  "discord": { "mode": "dry-run" }, "spawn": { "backend": "same-account" },
  "defaults": { "idleTimeoutMinutes": 60, "mode": "policy", "harness": "claude-code" },
  "privacy": { "allow": ["owner-word"] } }
`
	path := filepath.Join(f.root, "config", "instance.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, c := f.run(""); c != "mismatch-config" || !strings.Contains(out, "found the service accounts broodforge, broodforge-engine missing from it") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	out, c := f.run("", func(o *setup.Options) { o.Step = "config" })
	if c != "" || !strings.Contains(out, `new  privacy.allow ["owner-word","broodforge","broodforge-engine"]`) {
		t.Fatalf("setup config: code %q:\n%s", c, out)
	}
	if out, c := f.run(""); c != "" {
		t.Fatalf("setup after setup config: code %q:\n%s", c, out)
	}
	c2, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config does not load: %v", err)
	}
	d := c2.Instance.Defaults
	if d.IdleTimeoutMinutes != 60 || d.PromptTimeoutMinutes != 0 || d.Mode != config.ModePolicy || c2.Instance.Credentials.KeyFile == "" ||
		c2.Instance.Engine.Path == "" {
		t.Errorf("present keys changed or absent ones not written: %+v", c2.Instance)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"//": "by hand"`) {
		t.Errorf("the owner's comment is gone:\n%s", b)
	}
}

// TestReview is the review of P21: each case one fix.
func TestReview(t *testing.T) {
	t.Run("a missing key with entries in the store is key-in-use", func(t *testing.T) {
		f := newFixture(t)
		if out, c := f.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		if out, c := f.run("ghp_example\n", func(o *setup.Options) { o.Step = "git-credential" }); c != "" {
			t.Fatalf("setup git-credential: %s:\n%s", c, out)
		}
		key := filepath.Join(filepath.Dir(f.root), f.instance+".key")
		if err := os.Chmod(key, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(key); err != nil {
			t.Fatal(err)
		}
		if out, c := f.run(""); c != setup.CodeKeyInUse {
			t.Errorf("code %q:\n%s", c, out)
		}
		if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a new key was written over a populated store: %v", err)
		}
	})
	t.Run("a CRLF key is valid", func(t *testing.T) {
		f := newFixture(t)
		if out, c := f.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		key := filepath.Join(filepath.Dir(f.root), f.instance+".key")
		b, err := os.ReadFile(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(key, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(key, []byte(strings.TrimSpace(string(b))+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, c := f.run(""); c != "" || !strings.Contains(out, "skip  key  exists\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("the rerun after refused-project finds the URL, or asks on a terminal", func(t *testing.T) {
		f := newFixture(t)
		late := filepath.Join(f.dir, "late")
		f.repo = filepath.ToSlash(filepath.Join(late, "remote", "demo.git"))
		if out, c := f.run(""); c != "refused-project" {
			t.Fatalf("code %q:\n%s", c, out)
		}
		gittest.Project(t, late, "demo") // the repository now exists at the URL
		out, c := f.run("", func(o *setup.Options) { o.Repo = "" })
		if c != "" || !strings.Contains(out, "\nok  project  ") {
			t.Fatalf("rerun without --repo: code %q:\n%s", c, out)
		}
		// With no URL kept and no clone, a terminal is asked for it, and the answer is kept.
		g := newFixture(t)
		if out, c := g.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		pfile := filepath.Join(g.root, "config", "projects", "demo.json")
		pdoc, _, err := config.ReadDoc(pfile)
		if err != nil {
			t.Fatal(err)
		}
		if err := pdoc.Set("", config.RawValue(""), "repo", config.SetupURLKey); err != nil {
			t.Fatal(err)
		}
		if err := config.WriteDoc(pfile, pdoc); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(g.root, "projects", "demo")); err != nil {
			t.Fatal(err)
		}
		if out, c := g.run("", func(o *setup.Options) { o.Repo = "" }); c != "needs-input-repo" {
			t.Errorf("off a terminal: code %q:\n%s", c, out)
		}
		out, c = g.runTTY(strings.NewReader(g.repo+"\n"), func(o *setup.Options) { o.Repo, o.Yes, o.Step = "", false, "project" })
		if c != "" || !strings.Contains(out, "ok  project  ") {
			t.Fatalf("on a terminal: code %q:\n%s", c, out)
		}
		if pdoc, _, _ = config.ReadDoc(pfile); pdoc.String("repo", config.SetupURLKey) != g.repo {
			t.Errorf("the asked URL is not kept")
		}
	})
	t.Run("a placeholder instanceName is mismatch-config", func(t *testing.T) {
		f := newFixture(t)
		path := filepath.Join(f.root, "config", "instance.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{ "schemaVersion": 1, "instanceName": "<name>" }`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, c := f.run("", func(o *setup.Options) { o.Instance = "" }); c != "mismatch-config" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("a bot under the configured name is running whatever --instance says", func(t *testing.T) {
		f := newFixture(t)
		if out, c := f.run(""); c != "" {
			t.Fatalf("first run refused %s:\n%s", c, out)
		}
		addr, err := control.Address(f.root, f.instance)
		if err != nil {
			t.Fatal(err)
		}
		reg := control.NewRegistry()
		reg.Handle("status", func(context.Context, *control.Call) (json.RawMessage, error) {
			return json.RawMessage(`{"config":"ok"}`), nil
		})
		srv, err := control.Listen(addr, reg)
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = srv.Serve() }()
		defer srv.Close()
		other := f.instance + "-y"
		if out, c := f.run("", func(o *setup.Options) { o.Instance, o.Step = other, "config" }); c != setup.CodeRunning {
			t.Errorf("code %q:\n%s", c, out)
		}
		if c2, err := config.Load(f.root, config.AnyCredential); err != nil || c2.Instance.InstanceName != f.instance {
			t.Errorf("the live file changed: %v", err)
		}
	})
	t.Run("a failed hidden read prints only the error", func(t *testing.T) {
		f := newFixture(t)
		out, c := f.runTTY(&lineThenFail{}, func(o *setup.Options) { o.Yes = false })
		if c == "" || strings.Contains(out, "skip  git-credential") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
}

func TestGitCredential(t *testing.T) {
	f := newFixture(t)
	if out, c := f.run(""); c != "" {
		t.Fatalf("first run refused %s:\n%s", c, out)
	}
	out, c := f.run("ghp_first\n", func(o *setup.Options) { o.Step = "git-credential" })
	if c != "" || !strings.HasPrefix(out, "ok  git-credential  cred-") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	first := strings.TrimSpace(strings.TrimPrefix(out, "ok  git-credential  "))
	out, c = f.run("ghp_second\n", func(o *setup.Options) { o.Step = "git-credential" })
	if c != "" || !strings.Contains(out, "old  "+first+"\n") || !strings.Contains(out, first+" removed") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	for _, p := range []string{filepath.Join(f.root, "credentials", "store.json"), filepath.Join(f.root, "config", "projects", "demo.json")} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("ghp_")) {
			t.Errorf("%s holds the token in the clear", p)
		}
	}
	if out, c := f.run("", func(o *setup.Options) { o.Step = "git-credential" }); c != "needs-input-git-credential" {
		t.Errorf("empty stdin: code %q:\n%s", c, out)
	}
}

func TestSingleWriter(t *testing.T) {
	f := newFixture(t)
	// A setup paused at the key, reading its Enter from a pipe.
	pr, pw := io.Pipe()
	var out syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- setup.Run(context.Background(), f.opts(func(o *setup.Options) { o.Yes = false }), f.env(pr, &out))
	}()
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(out.String(), "ok  key  ") {
		if time.Now().After(deadline) {
			t.Fatalf("setup did not reach the key:\n%s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, c := f.run(""); c != setup.CodeSetupRunning {
		t.Errorf("second setup: code %q", c)
	}
	addr, err := control.Address(f.root, f.instance)
	if err != nil {
		t.Fatal(err)
	}
	res, err := control.Do(context.Background(), addr, "status", json.RawMessage(`{}`), nil)
	if err != nil || !strings.Contains(string(res), `"config":"setup"`) {
		t.Errorf("status: %s %v", res, err)
	}
	// --check binds nothing: it runs beside the held address.
	if _, c := f.run("", func(o *setup.Options) { o.Check = true }); c == setup.CodeSetupRunning {
		t.Errorf("--check was refused setup-running")
	}
	_, _ = pw.Write([]byte("\n"))
	if err := <-done; err != nil {
		t.Fatalf("paused setup: %v\n%s", err, out.String())
	}

	// A bot on the address: running, with the owner's text.
	reg := control.NewRegistry()
	reg.Handle("status", func(context.Context, *control.Call) (json.RawMessage, error) {
		return json.RawMessage(`{"config":"ok"}`), nil
	})
	srv, err := control.Listen(addr, reg)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	defer srv.Close()
	err = setup.Run(context.Background(), f.opts(), f.env(strings.NewReader(""), io.Discard))
	var ce *control.Error
	if !errors.As(err, &ce) || ce.Code != setup.CodeRunning ||
		ce.Message != "a bot answers at "+addr+"; stop it with broodforge stop in this shell (every open session is interrupted) or use setup --check" {
		t.Errorf("with a bot: %v", err)
	}
	if _, c := f.run("", func(o *setup.Options) { o.Check = true }); c != "" {
		t.Errorf("--check with a bot: code %q", c)
	}
}

func TestJSON(t *testing.T) {
	f := newFixture(t)
	out, c := f.run("", func(o *setup.Options) { o.JSON = true })
	if c != "" {
		t.Fatalf("code %q:\n%s", c, out)
	}
	var key string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		var obj map[string]string
		if err := json.Unmarshal([]byte(l), &obj); err != nil {
			t.Fatalf("not one object per line: %q: %v", l, err)
		}
		if obj["result"] == "" || obj["step"] == "" {
			t.Errorf("line without result or step: %q", l)
		}
		if obj["step"] == "key" {
			key = obj["key"]
			if len(key) != 64 || obj["path"] == "" {
				t.Errorf("key object: %q", l)
			}
		}
	}
	if key == "" || strings.Count(out, key) != 1 {
		t.Errorf("the key is printed %d times, want once in the key object:\n%s", strings.Count(out, key), out)
	}
	// The key never prints again: the rerun's key object carries none.
	out, _ = f.run("", func(o *setup.Options) { o.JSON = true })
	if strings.Contains(out, key) || strings.Contains(out, `"key":"`) {
		t.Errorf("the rerun printed a key:\n%s", out)
	}
}

// dryRun is --discord dry-run.
func dryRun(o *setup.Options) { o.DryRun = true }

// withFixtures gives the fixture's install directory (Env.Install, paths.install) a
// fixtures/engine, as a checkout has beside bin/.
func withFixtures(f *fixture) *fixture {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.dir, "fixtures", "engine"), 0o700); err != nil {
		f.t.Fatal(err)
	}
	return f
}

// TestDryRun: the dry-run form (decisions/0027-setup-commands.md, The dry-run form; P27): no
// Discord call, the three skip lines, the placeholder channels and role, engine.fakeFixtures,
// PATH before the pinned engine, no discord check, the dry-run closing line; the rerun only ok
// and skip; live-instance on a live root and for a live export; refused-channels without
// fixtures/engine.
func TestDryRun(t *testing.T) {
	// The scripted Discord is set too: dry-run wins and calls nothing.
	f := withFake(withFixtures(newFixture(t)), fresh())
	// A pinned engine that is no engine: the live order would take it and fail its --version.
	pinned := filepath.Join(f.dir, "programdata", "Broodforge", "engine", "claude.exe")
	if err := os.MkdirAll(filepath.Dir(pinned), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pinned, []byte("not an engine"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, c := f.run("", dryRun)
	if c != "" {
		t.Fatalf("setup --discord dry-run refused %s:\n%s", c, out)
	}
	want := []string{"ok root", "ok config", "ok key", "ok engine", "skip token", "skip application", "skip guild",
		"ok channels", "ok role", "skip git-credential", "ok project", "ok defaults", "ok check", "ok check", "ok check", "skip boot", "skip start", "ok next"}
	if got := results(out); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("lines:\n%s\nwant %v", out, want)
	}
	fixtures := filepath.ToSlash(filepath.Join(f.dir, "fixtures", "engine"))
	for _, w := range []string{"skip  token  dry-run", "skip  application  dry-run", "skip  guild  dry-run", "skip  boot  dry-run",
		"ok  engine  " + f.engine + "  2.1.296",
		"ok  channels  dry-run 100 fake, 200 claude-code; fixtures " + fixtures, "ok  role  dry-run 10",
		"ok  next  the dry-run instance is ready: broodforge serve --discord dry-run starts it; a rerun with --discord live adds Discord"} {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("no %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "discord check") {
		t.Errorf("a discord check line under dry-run:\n%s", out)
	}
	if n := len(f.fake.Script().Calls); n != 0 {
		t.Errorf("dry-run called the scripted Discord: %v", f.fake.Script().Calls)
	}
	cfg, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config after setup: %v", err)
	}
	in := cfg.Instance
	if in.Discord.Mode != config.DiscordDryRun || strings.Join(in.RoleGroups["trusted"], ",") != config.PlaceholderRole ||
		in.Engine.FakeFixtures == nil || *in.Engine.FakeFixtures != fixtures {
		t.Errorf("instance: mode %s, trusted %v, fakeFixtures %v", in.Discord.Mode, in.RoleGroups["trusted"], in.Engine.FakeFixtures)
	}
	p := cfg.Projects[0]
	if len(p.Channels) != len(config.DryRunChannels) || p.Venue.Category != "" {
		t.Errorf("project channels %v, category %q", p.Channels, p.Venue.Category)
	}
	for _, dc := range config.DryRunChannels {
		ch, ok := p.Channels[dc.ID]
		if !ok || ch.Reach != config.ReachCode || ch.Mode == nil || *ch.Mode != config.ModePrompt || ch.Harness == nil ||
			*ch.Harness != dc.Harness || strings.Join(ch.Roles.Start, ",") != "trusted" ||
			strings.Join(ch.Roles.Contribute, ",") != "trusted" || strings.Join(ch.Roles.Answer, ",") != "trusted" {
			t.Errorf("channel %s: %+v", dc.ID, ch)
		}
	}

	// The rerun: only ok and skip, the Discord steps skip, config/ unchanged.
	before := snapshot(t, f.root)
	out, c = f.run("", dryRun)
	if c != "" {
		t.Fatalf("rerun refused %s:\n%s", c, out)
	}
	for _, r := range results(out) {
		if !strings.HasPrefix(r, "ok ") && !strings.HasPrefix(r, "skip ") {
			t.Errorf("rerun printed %q:\n%s", r, out)
		}
	}
	for _, w := range []string{"skip  channels  dry-run 100 fake, 200 claude-code; fixtures " + fixtures, "skip  role  dry-run 10"} {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("rerun: no %q:\n%s", w, out)
		}
	}
	if after := snapshot(t, f.root); after != before {
		t.Error("the rerun changed config/ or the key")
	}
	// --check under the flag: every line passes.
	if out, c := f.run("", dryRun, func(o *setup.Options) { o.Check = true }); c != "" {
		t.Errorf("--check --discord dry-run refused %s:\n%s", c, out)
	}

	t.Run("live root", func(t *testing.T) {
		f.setKey("instance.json", `"live"`, "discord", "mode")
		before := snapshot(t, f.root)
		for _, check := range []bool{false, true} {
			var out syncBuffer
			err := setup.Run(context.Background(), f.opts(dryRun, func(o *setup.Options) { o.Check = check }), f.env(strings.NewReader(""), &out))
			var ce *control.Error
			if !errors.As(err, &ce) || ce.Code != setup.CodeLiveInstance || ce.Message != "--discord dry-run is refused on a live instance" {
				t.Errorf("check %v: got %v, want live-instance", check, err)
			}
			if out.String() != "" {
				t.Errorf("check %v: lines before the refusal:\n%s", check, out.String())
			}
		}
		if after := snapshot(t, f.root); after != before {
			t.Error("the refusal changed config/ or the key")
		}
	})

	t.Run("live export", func(t *testing.T) {
		live := withFake(newFixture(t), fresh())
		if out, c := live.run(tokA + "\n"); c != "" {
			t.Fatalf("the live setup refused %s:\n%s", c, out)
		}
		export := exportRoot(t, live.root, live.dir)
		g := newFixture(t)
		_, c := g.run("", dryRun, func(o *setup.Options) { o.From = export })
		if c != setup.CodeLiveInstance {
			t.Errorf("code %q, want live-instance", c)
		}
		if _, err := os.Stat(filepath.Dir(g.root)); err == nil {
			t.Error("the refused run created the root")
		}
	})

	t.Run("no fixtures", func(t *testing.T) {
		g := newFixture(t)
		out, c := g.run("", dryRun)
		if c != "refused-channels" {
			t.Fatalf("code %q:\n%s", c, out)
		}
		if l := line(out, "fix  channels  "); l != "fix  channels  build the binary in a checkout: no fixtures/engine beside bin/" {
			t.Errorf("channels line %q", l)
		}
		d, _, err := config.ReadDoc(g.root + "/config/projects/demo.json")
		if err != nil || d == nil {
			t.Fatalf("project file: %v", err)
		}
		if raw, _ := d.Get("channels"); strings.TrimSpace(string(raw)) != "{}" {
			t.Errorf("channels written without fixtures: %s", raw)
		}
	})
}

// TestPlaceholders: a dry-run root turned live against the scripted Discord keeps no 100, 200 or
// 10 and prints no mismatch, no old or new record (decisions/0027-setup-commands.md, the rerun
// rule's placeholder entry); --check without the flag on the dry-run root prints no mismatch.
func TestPlaceholders(t *testing.T) {
	f := withFixtures(newFixture(t))
	if out, c := f.run("", dryRun); c != "" {
		t.Fatalf("setup --discord dry-run refused %s:\n%s", c, out)
	}
	withFake(f, fresh())
	out, c := f.run("", func(o *setup.Options) { o.Check = true })
	if c != setup.CodeCheckFailed || strings.Contains(out, "mismatch") {
		t.Errorf("--check on the dry-run root: code %q:\n%s", c, out)
	}
	for _, s := range discordSteps {
		if !strings.Contains(out, "fix  "+s+"  ") {
			t.Errorf("--check: %s is not fix:\n%s", s, out)
		}
	}
	out, c = f.run(tokA + "\n")
	if c != "" {
		t.Fatalf("the live run refused %s:\n%s", c, out)
	}
	if strings.Contains(out, "mismatch") || line(out, "old  ") != "" || line(out, "new  ") != "" {
		t.Errorf("the live run asked or printed a mismatch:\n%s", out)
	}
	for _, w := range []string{"ok  channels  Sessions 9001, #demo 9002, #demo-notices 9003, Ended sessions 9004", "ok  role  Trusted  9005  held by 6000; discord.mode live"} {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("no %q:\n%s", w, out)
		}
	}
	cfg, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config after the live run: %v", err)
	}
	if got := strings.Join(cfg.Instance.RoleGroups["trusted"], ","); got != "9005" {
		t.Errorf("trusted %s, want 9005", got)
	}
	p := cfg.Projects[0]
	if _, ok := p.Channels["9002"]; !ok || len(p.Channels) != 1 {
		t.Errorf("channels %v, want the lobby 9002 alone", p.Channels)
	}
	for _, dc := range config.DryRunChannels {
		if _, ok := p.Channels[dc.ID]; ok {
			t.Errorf("placeholder channel %s kept", dc.ID)
		}
	}
	if cfg.Instance.Discord.Mode != config.DiscordLive {
		t.Errorf("discord.mode %s, want live", cfg.Instance.Discord.Mode)
	}
	// The live rerun: only ok and skip.
	out, c = f.run("")
	if c != "" {
		t.Fatalf("the live rerun refused %s:\n%s", c, out)
	}
	for _, r := range results(out) {
		if !strings.HasPrefix(r, "ok ") && !strings.HasPrefix(r, "skip ") {
			t.Errorf("live rerun printed %q:\n%s", r, out)
		}
	}
}

// isolateGit keeps this computer's git configuration and credential helpers out of the test:
// HOME and an empty global file of the test's own, no system file, no inherited ssh client.
func isolateGit(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_SSH_COMMAND", "GIT_SSH"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// sq is s single-quoted for a POSIX shell.
func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// sshAddr is the ssh address the stand-in serves; nothing resolves its host.
const sshAddr = "git@example.invalid:demo.git"

// sshStandIn makes GIT_SSH_COMMAND a program named ssh that appends its arguments and the git
// credential it was handed to <dir>/args, serves git's upload-pack from remote and, when push,
// its receive-pack too; without push a push is refused with `ERROR: write access denied`.
// Rewritten by a later call, it changes what the remote allows.
func sshStandIn(t *testing.T, dir, remote string, push bool) (argsFile string) {
	t.Helper()
	program := filepath.ToSlash(filepath.Join(dir, "ssh"))
	argsFile = filepath.ToSlash(filepath.Join(dir, "args"))
	receive := "echo 'ERROR: write access denied' >&2; exit 1"
	if push {
		receive = "exec git receive-pack " + sq(remote)
	}
	script := "#!/bin/sh\n" +
		"printf '%s token=%s\\n' \"$*\" \"${BROODFORGE_GIT_CREDENTIAL:-none}\" >> " + sq(argsFile) + "\n" +
		"for last; do :; done\n" +
		"case \"$last\" in\n" +
		"git-upload-pack*) exec git upload-pack " + sq(remote) + " ;;\n" +
		"git-receive-pack*) " + receive + " ;;\n" +
		"esac\nexit 1\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", sq(program))
	return argsFile
}

// TestPushCheckRefusedProject: the clone over ssh succeeds but the remote refuses the push, so
// the project step prints its fix and ends refused-project; the next run meets it again at the
// present clone; once the remote allows the push, the stored token reaches it, `project` is skip
// and check prints `push  demo  ok`, under --check too. Every ssh call ran in batch mode.
func TestPushCheckRefusedProject(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	bare := f.repo
	f.repo = sshAddr
	bin := t.TempDir()
	args := sshStandIn(t, bin, bare, false)

	const want = "fix  project  the bot cannot push to " + sshAddr + ": ERROR: write access denied\n"
	out, c := f.run("")
	if c != "refused-project" || !strings.Contains(out, want) {
		t.Fatalf("code %q, want refused-project and %q:\n%s", c, want, out)
	}
	if _, err := os.Stat(filepath.Join(f.root, "projects", "demo", "README")); err != nil {
		t.Errorf("the clone is not kept for the next run: %v", err)
	}
	if out, c := f.run(""); c != "refused-project" || !strings.Contains(out, want) {
		t.Fatalf("rerun on the present clone: code %q:\n%s", c, out)
	}

	sshStandIn(t, bin, bare, true)
	if out, c := f.run("ghp_example\n", func(o *setup.Options) { o.Step = "git-credential" }); c != "" {
		t.Fatalf("setup git-credential refused %s:\n%s", c, out)
	}
	if err := os.Remove(args); err != nil {
		t.Fatal(err)
	}
	for _, check := range []bool{false, true} {
		out, c := f.run("", func(o *setup.Options) { o.Check = check })
		if c != "" || !strings.Contains(out, "skip  project  ") || !strings.Contains(out, "ok  check  push  demo  ok\n") {
			t.Fatalf("--check %v: code %q:\n%s", check, c, out)
		}
	}
	b, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	// The run: the project step's push check and the check step's; --check: the check step's.
	if len(lines) != 3 {
		t.Errorf("ssh calls %q, want three push checks", lines)
	}
	for _, l := range lines {
		if !strings.Contains(l, "-o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no") ||
			!strings.Contains(l, "git-receive-pack") || !strings.HasSuffix(l, " token=ghp_example") {
			t.Errorf("ssh call %q: want batch mode, a push and the stored token", l)
		}
	}
	if strings.Contains(out, "ghp_example") {
		t.Errorf("a line printed the token:\n%s", out)
	}
}

// TestPushCheckGoneBeforeCheck: a remote that goes away after setup fails check's push line, and
// --check ends check-failed naming check, the project step still skip.
func TestPushCheckGoneBeforeCheck(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	if out, c := f.run(""); c != "" || !strings.Contains(out, "ok  check  push  demo  ok\n") {
		t.Fatalf("setup refused %s:\n%s", c, out)
	}
	if err := os.RemoveAll(f.repo); err != nil {
		t.Fatal(err)
	}
	var out syncBuffer
	err := setup.Run(context.Background(), f.opts(func(o *setup.Options) { o.Check = true }), f.env(strings.NewReader(""), &out))
	if code(err) != "check-failed" || !strings.Contains(err.Error(), "check-failed: check") {
		t.Fatalf("code %v:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "skip  project  ") || !lineWithPrefix(out.String(), "fix  check  push  demo  ") {
		t.Errorf("no failing push line:\n%s", out.String())
	}
}

// lineWithPrefix reports whether a line of out starts with prefix and has more after it.
func lineWithPrefix(out, prefix string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) && len(l) > len(prefix) {
			return true
		}
	}
	return false
}

// standin copies this test binary, the stand-in engine, to path (made executable).
func standin(t *testing.T, path string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(path)
}

// engineKeys is the instance file's engine.path, engine.version and engine.gitBashPath.
func (f *fixture) engineKeys() (string, string, string) {
	f.t.Helper()
	d, _, err := config.ReadDoc(f.root + "/config/instance.json")
	if err != nil || d == nil {
		f.t.Fatalf("read the instance file: %v", err)
	}
	return d.String("engine", "path"), d.String("engine", "version"), d.String("engine", "gitBashPath")
}

// unsetEngine runs setup with the engine on PATH, then clears engine.path and engine.version and
// takes the engine off PATH, so the next engine step searches with nothing configured.
func (f *fixture) unsetEngine() {
	f.t.Helper()
	if out, c := f.run(""); c != "" {
		f.t.Fatalf("setup refused %s:\n%s", c, out)
	}
	f.setKey("instance.json", `""`, "engine", "path")
	f.setKey("instance.json", `""`, "engine", "version")
	f.engine = ""
}

// TestEngineLocalBin (P46): an engine found only in the home's .local/bin, where the native
// installer puts it, is written; the plain rerun is skip; an updated engine is still
// mismatch-engine, lifted by setup engine.
func TestEngineLocalBin(t *testing.T) {
	f := newFixture(t)
	f.engine = ""
	want := standin(t, filepath.Join(f.dir, "home", ".local", "bin", "claude.exe"))
	out, c := f.run("")
	if c != "" || !strings.Contains(out, "\nok  engine  "+want+"  2.1.296\n") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	if p, v, _ := f.engineKeys(); p != want || v != "2.1.296" {
		t.Errorf("engine.path %q, engine.version %q", p, v)
	}
	if out, c := f.run(""); c != "" || !strings.Contains(out, "\nskip  engine  "+want+"  2.1.296\n") {
		t.Errorf("rerun: code %q:\n%s", c, out)
	}
	t.Setenv(spawntest.EnvVersion, "2.1.300")
	if out, c := f.run(""); c != "mismatch-engine" {
		t.Errorf("an updated engine: code %q:\n%s", c, out)
	}
	if out, c := f.run("", func(o *setup.Options) { o.Step = "engine" }); c != "" || !strings.Contains(out, "ok  engine  "+want+"  2.1.300") {
		t.Errorf("setup engine: code %q:\n%s", c, out)
	}
}

// TestEngineGuided (P46): with no engine found, a guided run opens step 4 with S6.what, names a
// launcher given by --engine-path with S6.refused (and S6.shim where the check refuses it as a
// launcher, Windows), waits at S6.missing, looks again on Enter, and takes a typed path; then
// S6.found, S6.version and S6.login, each once. A guided rerun on the configured engine prints
// the skip record and no text; the end of stdin at S6.missing is needs-input-engine.
func TestEngineGuided(t *testing.T) {
	f := newFixture(t)
	f.unsetEngine()
	home := filepath.ToSlash(filepath.Join(f.dir, "home"))
	shim := filepath.Join(f.dir, "npm", "claude.cmd")
	if err := os.MkdirAll(filepath.Dir(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shim, []byte("@echo off\r\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	shim = filepath.ToSlash(shim)
	nothing := filepath.ToSlash(filepath.Join(f.dir, "nothing", "claude.exe"))
	typed := standin(t, filepath.Join(f.dir, "elsewhere", "claude.exe"))
	// Enter judges the flag's launcher again; a typed path that is not there; a quoted one.
	in := &answers{lines: []string{"", nothing, `"` + typed + `"`}}
	out, errOut, c, _ := f.runGuided(in, func(o *setup.Options) { o.Step, o.EnginePath = "engine", shim })
	if c != "" || !strings.Contains(out, "ok  engine  "+typed+"  2.1.296\n") {
		t.Fatalf("code %q:\n%s\n%s", c, out, errOut)
	}
	if p, v, _ := f.engineKeys(); p != typed || v != "2.1.296" {
		t.Errorf("engine.path %q, engine.version %q", p, v)
	}
	T := setup.Texts
	givenShim := fmt.Sprintf(T["S6.missing-given"], shim, setup.InstallPage)
	has(t, "stderr", errOut, fmt.Sprintf(T["title"], 4, 12, "The engine"), T["S6.what"], givenShim,
		fmt.Sprintf(T["S6.missing-given"], nothing, setup.InstallPage),
		setup.Wrap(fmt.Sprintf(T["S6.refused"], nothing, T["reason-absent"])),
		setup.Wrap(fmt.Sprintf(T["S6.found"], "2.1.296", typed)),
		setup.Wrap(fmt.Sprintf(T["S6.version"], "2.1.296", setup.HostCommand(f.root))), setup.Wrap(T["S6.login"]))
	if n := strings.Count(errOut, givenShim); n != 2 {
		t.Errorf("S6.missing for the flag printed %d times, want 2 (its refusal, then Enter):\n%s", n, errOut)
	}
	if strings.Contains(errOut, "looked on PATH") {
		t.Errorf("S6.missing claims a search where only given paths were judged:\n%s", errOut)
	}
	if n := strings.Count(errOut, T["S6.what"]); n != 1 {
		t.Errorf("S6.what printed %d times", n)
	}
	if strings.Contains(errOut, "engine.path") {
		t.Errorf("S6.refused shows the check's raw text:\n%s", errOut)
	}
	shimText := setup.Wrap(fmt.Sprintf(T["S6.shim"], home))
	if r := spawn.EnginePath(shim); r.Reason == spawn.EnginePathNotExe {
		refused := setup.Wrap(fmt.Sprintf(T["S6.refused"], shim, T["reason-not-exe"]))
		if n := strings.Count(errOut, refused); n != 2 {
			t.Errorf("S6.refused for the launcher printed %d times, want 2", n)
		}
		if n := strings.Count(errOut, shimText); n != 2 {
			t.Errorf("S6.shim printed %d times, want 2", n)
		}
	} else {
		// A host that takes a launcher as a file runs it, and its --version fails.
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(T["S6.refused"], shim, T["reason-version"])))
		if strings.Contains(errOut, shimText) {
			t.Error("S6.shim printed for a reason other than not-exe")
		}
	}

	out, errOut, c, _ = f.runGuided(&answers{}, func(o *setup.Options) { o.Step = "engine" })
	if c != "" || strings.TrimSpace(out) != "skip  engine  "+typed+"  2.1.296" || errOut != "" {
		t.Errorf("guided rerun: code %q:\n%s\nstderr:\n%s", c, out, errOut)
	}

	// No flag: S6.missing names the search; the end of stdin there is needs-input-engine; Enter
	// after the native installer put the engine in .local/bin takes it.
	g := newFixture(t)
	g.unsetEngine()
	ghome := filepath.ToSlash(filepath.Join(g.dir, "home"))
	missing := fmt.Sprintf(T["S6.missing"], ghome, setup.InstallPage)
	if _, errOut, c, _ := g.runGuided(&answers{}, func(o *setup.Options) { o.Step = "engine" }); c != "needs-input-engine" ||
		!strings.Contains(errOut, missing) {
		t.Errorf("stdin ended at S6.missing: code %q:\n%s", c, errOut)
	}
	local := ghome + "/.local/bin/claude.exe"
	in = &answers{lines: []string{""}, before: map[int]func(){0: func() { standin(t, local) }}}
	out, errOut, c, _ = g.runGuided(in, func(o *setup.Options) { o.Step = "engine" })
	if c != "" || !strings.Contains(out, "ok  engine  "+local+"  2.1.296\n") || strings.Count(errOut, missing) != 1 {
		t.Errorf("Enter after installing in .local/bin: code %q:\n%s\n%s", c, out, errOut)
	}
}

// TestEngineGuidedFlagAgain (P46): Enter at S6.missing after a --engine-path that is not there
// yet judges that path again, so an engine installed there since is taken.
func TestEngineGuidedFlagAgain(t *testing.T) {
	f := newFixture(t)
	f.unsetEngine()
	given := filepath.ToSlash(filepath.Join(f.dir, "later", "claude.exe"))
	in := &answers{lines: []string{""}, before: map[int]func(){0: func() { standin(t, given) }}}
	out, errOut, c, _ := f.runGuided(in, func(o *setup.Options) { o.Step, o.EnginePath = "engine", given })
	if c != "" || !strings.Contains(out, "ok  engine  "+given+"  2.1.296\n") {
		t.Errorf("Enter after installing at the --engine-path: code %q:\n%s\n%s", c, out, errOut)
	}
}

// TestEngineRefused (P46): off the guided run, a path given by --engine-path that the check
// refuses (a folder: not-file on every host) is refused at once with the check's full text
// (refused-engine), never searched past though the engine is on PATH; a refused candidate in
// .local/bin is named in the waiting fix line (timeout-engine). Where the check refuses
// launchers (Windows), a launcher in .local/bin is named the same way.
func TestEngineRefused(t *testing.T) {
	f := newFixture(t)
	folder := filepath.ToSlash(filepath.Join(f.dir, "folder", "claude.exe"))
	local := filepath.ToSlash(filepath.Join(f.dir, "home", ".local", "bin", "claude.exe"))
	for _, d := range []string{folder, local} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := spawn.EnginePath(folder)
	if r.Reason != spawn.EnginePathNotFile {
		t.Fatalf("a folder: %+v", r)
	}
	out, c := f.run("", func(o *setup.Options) { o.EnginePath = folder })
	if c != "refused-engine" || !strings.Contains(out, "\nfix  engine  "+r.Detail+"\n") {
		t.Errorf("--engine-path a folder: code %q:\n%s", c, out)
	}
	f.engine = ""
	want := "\nfix  engine  install Claude Code; refused: " + spawn.EnginePath(local).Detail
	shim := filepath.ToSlash(filepath.Join(f.dir, "home", ".local", "bin", "claude"))
	if err := os.WriteFile(shim, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if rs := spawn.EnginePath(shim); rs.Reason == spawn.EnginePathNotExe {
		want += "; " + rs.Detail
	} else if err := os.Remove(shim); err != nil { // a host that takes it as a file would run it
		t.Fatal(err)
	}
	out, c = f.run("")
	if c != "timeout-engine" || !strings.Contains(out, want+"\n") {
		t.Errorf("refused candidates in .local/bin: code %q, want %q:\n%s", c, want, out)
	}
}

// TestEngineGitBash (P46): engine.gitBashPath is written when empty and Git's bash.exe stands in
// the bin directory one or two directories above the git PATH gives; a miss leaves it empty, and
// a rerun changes nothing.
func TestEngineGitBash(t *testing.T) {
	for _, tc := range []struct{ name, git, bash string }{
		{"one up", "Git/cmd/git.exe", "Git/bin/bash.exe"},
		{"two up", "Git/mingw64/bin/git.exe", "Git/bin/bash.exe"},
		{"none", "Git/cmd/git.exe", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			git := filepath.Join(f.dir, filepath.FromSlash(tc.git))
			files := []string{git}
			if tc.bash != "" {
				files = append(files, filepath.Join(f.dir, filepath.FromSlash(tc.bash)))
			}
			for _, p := range files {
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("x"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			run := func() string {
				var out syncBuffer
				env := f.env(strings.NewReader(""), &out)
				look := env.LookPath
				env.LookPath = func(name string) (string, error) {
					if name == "git" {
						return git, nil
					}
					return look(name)
				}
				if err := setup.Run(context.Background(), f.opts(), env); err != nil {
					t.Fatalf("setup: %v\n%s", err, out.String())
				}
				return out.String()
			}
			run()
			want := ""
			if tc.bash != "" {
				want = filepath.ToSlash(filepath.Join(f.dir, filepath.FromSlash(tc.bash)))
			}
			if _, _, b := f.engineKeys(); b != want {
				t.Errorf("engine.gitBashPath %q, want %q", b, want)
			}
			before, err := os.ReadFile(f.root + "/config/instance.json")
			if err != nil {
				t.Fatal(err)
			}
			if out := run(); !strings.Contains(out, "\nskip  engine  ") {
				t.Errorf("rerun:\n%s", out)
			}
			if after, _ := os.ReadFile(f.root + "/config/instance.json"); !bytes.Equal(before, after) {
				t.Error("the rerun changed the instance file")
			}
		})
	}
}
