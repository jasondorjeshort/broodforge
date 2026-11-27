// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/git/gittest"
	"github.com/jasondorjeshort/broodforge/internal/setup"
)

// The first half of P45 (08-implementation-plan-setup-guided.md): the practice repository, the
// relative repository path, the root's temp refusal, the token stored only once accepted, and
// data/setup.log (decisions/0027-setup-guided.md, The guided run; The practice repository).

// TestPractice: --yes with no --repo on a root with no project makes the practice repository
// (a bare <root>/projects/practice.git with one commit by Broodforge setup, its clone the
// canonical), writes the practice project, skips the git credential, passes the push check and
// exits 0; the rerun changes nothing. `--repo practice --project <id>` names it another id, and
// Enter at the question on a terminal takes it too.
func TestPractice(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	f.repo = ""
	out, c := f.run("")
	if c != "" {
		t.Fatalf("setup --yes without --repo refused %s:\n%s", c, out)
	}
	bare := f.root + "/projects/practice.git"
	canonical := f.root + "/projects/practice"
	for _, w := range []string{"ok  config  wrote config/instance.json; config/projects/practice.json", "skip  git-credential  practice",
		"ok  project  " + canonical + "  main", "ok  check  push  practice  ok"} {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("no %q:\n%s", w, out)
		}
	}
	cfg, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config after setup: %v", err)
	}
	if len(cfg.Projects) != 1 {
		t.Fatalf("projects %+v", cfg.Projects)
	}
	p := cfg.Projects[0]
	if p.ID != "practice" || p.Name != "practice" || p.Handoff != config.HandoffPush || p.Repo.Forge != "" ||
		p.Repo.Canonical != canonical || p.Repo.DefaultBranch != "main" || p.Repo.GitCredentialID != "" {
		t.Errorf("project %+v", p)
	}
	if d, _, _ := config.ReadDoc(f.root + "/config/projects/practice.json"); d == nil || d.String("repo", config.SetupURLKey) != bare {
		t.Errorf("repo.//url is not %s", bare)
	}
	if who := strings.TrimSpace(gittest.Git(t, bare, "log", "--format=%an <%ae>|%cn <%ce>", "main")); who != "Broodforge setup <setup@example.com>|Broodforge setup <setup@example.com>" {
		t.Errorf("the practice repository's commits: %q", who)
	}
	if branches := strings.TrimSpace(gittest.Git(t, bare, "branch", "--list", "broodforge/*")); branches != "" {
		t.Errorf("the push check wrote %q", branches)
	}

	before := snapshot(t, f.root)
	out, c = f.run("")
	if c != "" {
		t.Fatalf("rerun refused %s:\n%s", c, out)
	}
	for _, r := range results(out) {
		if !strings.HasPrefix(r, "ok ") && !strings.HasPrefix(r, "skip ") {
			t.Errorf("rerun printed %q:\n%s", r, out)
		}
	}
	if !strings.Contains(out, "skip  project  "+canonical+"\n") {
		t.Errorf("rerun: project is not skip:\n%s", out)
	}
	if snapshot(t, f.root) != before {
		t.Error("the rerun changed config/ or the key")
	}

	t.Run("--repo practice --project mine", func(t *testing.T) {
		g := newFixture(t)
		out, c := g.run("", func(o *setup.Options) { o.Repo, o.Project = "practice", "mine" })
		if c != "" || !strings.Contains(out, "ok  project  "+g.root+"/projects/mine  main\n") {
			t.Fatalf("code %q:\n%s", c, out)
		}
		d, _, err := config.ReadDoc(g.root + "/config/projects/mine.json")
		if err != nil || d == nil || d.String("id") != "mine" || d.String("name") != "mine" ||
			d.String("repo", config.SetupURLKey) != g.root+"/projects/practice.git" {
			t.Errorf("mine.json: %v", err)
		}
	})
	t.Run("Enter at the question on a terminal", func(t *testing.T) {
		g := newFixture(t)
		var out, prompts syncBuffer
		env := g.env(strings.NewReader("\n\n"), &out) // the repository's Enter, the key's Enter
		env.TTY, env.Stderr = true, &prompts
		err := setup.Run(context.Background(), g.opts(func(o *setup.Options) { o.Repo, o.Yes = "", false }), env)
		if err != nil || !strings.Contains(out.String(), "ok  project  "+g.root+"/projects/practice  main\n") {
			t.Fatalf("setup: %v\n%s", err, out.String())
		}
		if !strings.Contains(prompts.String(), "Repository [practice]: ") {
			t.Errorf("the question does not show its default:\n%s", prompts.String())
		}
	})
}

// TestPracticeOnlyOnEmptyRoot: `--repo practice` on a root that has a project is refused and
// makes nothing.
func TestPracticeOnlyOnEmptyRoot(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	if out, c := f.run(""); c != "" {
		t.Fatalf("first run %q\n%s", c, out)
	}
	if _, c := f.run("", func(o *setup.Options) { o.Repo = "practice" }); c == "" {
		t.Error("--repo practice on a root with a project was accepted")
	}
	for _, p := range []string{"/config/projects/practice.json", "/projects/practice.git"} {
		if _, err := os.Stat(f.root + p); err == nil {
			t.Errorf("made %s", p)
		}
	}
}

// TestPracticeForgeEmpty: the practice project's forge is empty even when the root's path holds
// github.com.
func TestPracticeForgeEmpty(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	f.root = filepath.ToSlash(filepath.Join(f.dir, "github.com", "me", "root"))
	f.repo = ""
	if out, c := f.run(""); c != "" {
		t.Fatalf("%q\n%s", c, out)
	}
	if d, _, _ := config.ReadDoc(f.root + "/config/projects/practice.json"); d == nil || d.String("repo", "forge") != "" {
		t.Error("practice forge not empty")
	}
}

// TestEmptyCloneRefused: a repository with no commit on a branch is refused-project with the
// plan's line and the clone made in the run removed; once it has a commit, the rerun clones it.
func TestEmptyCloneRefused(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	empty := filepath.ToSlash(filepath.Join(f.dir, "empty", "void.git"))
	if err := os.MkdirAll(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, empty, "init", "--quiet", "--bare", "-b", "main")
	f.repo = empty
	out, c := f.run("")
	if c != "refused-project" || !strings.Contains(out, "fix  project  void has no commit on a branch yet; a session needs one to start from\n") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	if _, err := os.Stat(f.root + "/projects/void"); !os.IsNotExist(err) {
		t.Errorf("the empty clone was kept: %v", err)
	}
	src := t.TempDir()
	gittest.Git(t, src, "clone", "--quiet", empty, "c")
	gittest.Commit(t, gittest.Driver, nil, filepath.Join(src, "c"), "README", "x\n", "first")
	gittest.Git(t, filepath.Join(src, "c"), "push", "--quiet", "origin", "HEAD:main")
	if out, c := f.run("", func(o *setup.Options) { o.Repo = "" }); c != "" || !strings.Contains(out, "ok  project  "+f.root+"/projects/void  main\n") {
		t.Fatalf("rerun after a commit: code %q:\n%s", c, out)
	}
}

// TestRepoRelative: a repository named by a relative path is made absolute against the working
// directory, outside the root, before it is cloned and written as repo.//url.
func TestRepoRelative(t *testing.T) {
	f := newFixture(t)
	t.Chdir(filepath.Join(f.dir, "src"))
	out, c := f.run("", func(o *setup.Options) { o.Repo = "./remote/demo.git" })
	if c != "" || !strings.Contains(out, "ok  project  "+f.root+"/projects/demo  main\n") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	d, _, err := config.ReadDoc(f.root + "/config/projects/demo.json")
	if err != nil || d == nil {
		t.Fatalf("demo.json: %v", err)
	}
	if got := d.String("repo", config.SetupURLKey); got != f.repo {
		t.Errorf("repo.//url %q, want %q", got, f.repo)
	}
}

// TestTempRoot: a live run (a Discord that is not the scripted one) refuses a root inside the
// temporary directory at the root step, before anything is made or logged; --check prints the
// same fix; the scripted Discord and --discord dry-run are exempt.
func TestTempRoot(t *testing.T) {
	f := withFake(newFixture(t), fresh())
	temp := func() string { return f.dir }
	want := "fix  root  " + f.root + " is inside the temporary folder " + filepath.ToSlash(f.dir) + "\n"
	run := func(fake bool, mod ...func(*setup.Options)) (string, string) {
		var out syncBuffer
		env := f.env(strings.NewReader(tokA+"\n"), &out)
		env.TempDir, env.FakeDiscord = temp, fake
		err := setup.Run(context.Background(), f.opts(mod...), env)
		return out.String(), code(err)
	}
	out, c := run(false)
	if c != "refused-root" || out != want {
		t.Fatalf("code %q:\n%s\nwant %q", c, out, want)
	}
	if _, err := os.Stat(filepath.Dir(f.root)); !os.IsNotExist(err) {
		t.Errorf("the refused run made %s: %v", filepath.Dir(f.root), err)
	}
	out, c = run(false, func(o *setup.Options) { o.Check = true })
	if c != setup.CodeCheckFailed || !strings.HasPrefix(out, want) {
		t.Errorf("--check: code %q:\n%s", c, out)
	}
	if out, c := run(true); c != "" || !strings.HasPrefix(out, "ok  root  "+f.root+"\n") {
		t.Errorf("the scripted Discord: code %q:\n%s", c, out)
	}
}

// TestTempRootThroughJunction: a root reached through a junction to a folder below the temporary
// directory is inside it too: no ancestor of the root as written is the temporary directory
// (os.Stat of the junction is its target, a folder below it), so the walk needs the links
// resolved. Windows only in effect: it skips without mklink.
func TestTempRootThroughJunction(t *testing.T) {
	f := withFake(newFixture(t), fresh())
	temp := filepath.Join(f.dir, "systemp")
	below := filepath.Join(temp, "below")
	if err := os.MkdirAll(below, 0o700); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(f.dir, "via")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", via, below).CombinedOutput(); err != nil {
		t.Skipf("no junction: %v %s", err, out)
	}
	f.root = filepath.ToSlash(filepath.Join(via, "r", "root"))
	var out syncBuffer
	env := f.env(strings.NewReader(tokA+"\n"), &out)
	env.TempDir = func() string { return temp }
	err := setup.Run(context.Background(), f.opts(), env)
	if code(err) != "refused-root" || !strings.HasPrefix(out.String(), "fix  root  "+f.root+" is inside the temporary folder ") {
		t.Fatalf("code %q:\n%s", code(err), out.String())
	}
	if _, err := os.Stat(filepath.Join(below, "r")); !os.IsNotExist(err) {
		t.Errorf("the refused run made the root's parent: %v", err)
	}
}

// TestTokenHeld: a new token Discord does not answer for is held, never stored, while the poll
// asks again: stored once accepted, one entry; at timeout-token nothing is stored and
// discord.botCredentialId stays empty. The token is in no file under the root.
func TestTokenHeld(t *testing.T) {
	const noAnswer = "fix  token  Discord did not answer (Discord answered 502: Bad Gateway); setup is waiting\n"
	f := withFake(newFixture(t), fresh())
	f.edit(func(s *discord.FakeScript) { s.Fail = map[string][]int{"GetBotApplicationInfo": {502}} })
	out, c := f.run(tokA + "\n")
	if c != "" || !strings.Contains(out, noAnswer+"ok  token  cred-") {
		t.Fatalf("code %q:\n%s", c, out)
	}
	if n, err := credentials.Entries(credentials.StorePath(f.root)); err != nil || n != 1 {
		t.Errorf("store entries %d (%v), want 1", n, err)
	}

	g := withFake(newFixture(t), fresh())
	g.edit(func(s *discord.FakeScript) { s.Fail = map[string][]int{"GetBotApplicationInfo": {502, 502}} })
	out, c = g.run(tokA + "\n")
	if c != "timeout-token" || !strings.Contains(out, noAnswer) {
		t.Fatalf("code %q:\n%s", c, out)
	}
	if n, err := credentials.Entries(credentials.StorePath(g.root)); err != nil || n != 0 {
		t.Errorf("timeout-token left %d entries (%v)", n, err)
	}
	if d, _, _ := config.ReadDoc(g.root + "/config/instance.json"); d == nil || d.String("discord", "botCredentialId") != "" {
		t.Error("timeout-token wrote discord.botCredentialId")
	}
	for _, r := range []string{f.root, g.root} {
		noSecret(t, r, tokA)
	}
}

// timeRE is a log line's UTC time.
var timeRE = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ  `)

// TestLog: a run that writes appends every record to data/setup.log after a UTC time, the key
// record without the key, a refusal as `error  <code>  <message>`; neither the token nor the key
// is in the log, on stderr, or in any file under the root. A rerun appends; --check and a run
// refused at the bind log nothing.
func TestLog(t *testing.T) {
	f := withFake(newFixture(t), fresh())
	var out, stderr syncBuffer
	env := f.env(strings.NewReader(tokA+"\n"), &out)
	env.Stderr = &stderr
	if err := setup.Run(context.Background(), f.opts(), env); err != nil {
		t.Fatalf("setup: %v\n%s", err, out.String())
	}
	key := ""
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "ok  key  ") {
			key = strings.Fields(l)[2]
		}
	}
	if len(key) != 64 {
		t.Fatalf("no key line:\n%s", out.String())
	}
	logPath := filepath.Join(f.root, "data", "setup.log")
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("no log: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	records := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != len(records) {
		t.Fatalf("the log has %d lines, stdout %d records:\n%s", len(lines), len(records), b)
	}
	for i, l := range lines {
		if !timeRE.MatchString(l) {
			t.Errorf("log line without a UTC time: %q", l)
			continue
		}
		want := records[i]
		if strings.HasPrefix(want, "ok  key  ") {
			want = "ok  key  " + strings.Fields(want)[3]
		}
		if got := timeRE.ReplaceAllString(l, ""); got != want {
			t.Errorf("log line %d %q, want %q", i, got, want)
		}
	}
	if strings.Contains(stderr.String(), key) || strings.Contains(stderr.String(), tokA) {
		t.Errorf("stderr holds a secret:\n%s", stderr.String())
	}
	noSecret(t, f.root, tokA, key)

	// A refusal is logged; the rerun appends.
	f.setKey("instance.json", `"9999"`, "discord", "noticeChannelId")
	_, c := f.run("")
	if c != "mismatch-channels" {
		t.Fatalf("code %q", c)
	}
	b2, err := os.ReadFile(logPath)
	if err != nil || !strings.HasPrefix(string(b2), string(b)) {
		t.Fatalf("the rerun did not append: %v", err)
	}
	if last := lastLine(string(b2)); !strings.HasPrefix(timeRE.ReplaceAllString(last, ""), "error  mismatch-channels  config has channel 9999") {
		t.Errorf("the refusal's line %q", last)
	}

	// --check and a run refused at the bind log nothing.
	if _, c := f.run("", func(o *setup.Options) { o.Check = true }); c == "" {
		t.Fatal("--check passed on a mismatched channel")
	}
	addr, err := control.Address(f.root, f.instance)
	if err != nil {
		t.Fatal(err)
	}
	reg := control.NewRegistry()
	srv, err := control.Listen(addr, reg)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	defer srv.Close()
	if _, c := f.run(""); c != setup.CodeRunning {
		t.Errorf("with a listener: code %q", c)
	}
	if b3, err := os.ReadFile(logPath); err != nil || string(b3) != string(b2) {
		t.Errorf("--check or the refused bind wrote the log: %v\n%s", err, b3)
	}
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return l[len(l)-1]
}

// noSecret fails the test for any file under root holding one of the secrets.
func noSecret(t *testing.T, root string, secrets ...string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil // the store's database may be held open on Windows; its secrets are sealed
		}
		for _, s := range secrets {
			if strings.Contains(string(b), s) {
				t.Errorf("%s holds a secret", p)
			}
		}
		return nil
	})
}
