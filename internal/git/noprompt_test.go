// SPDX-License-Identifier: GPL-3.0-or-later

package git_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/git"
	"github.com/jasondorjeshort/broodforge/internal/git/gittest"
)

// A git that can ask nothing (05-debug-interface-git.md, Drive; ADR 0027, Amendments 2026-11-25
// (h)): the push, the fetch, the clone, the land's push and setup's push check reach an ssh
// stand-in with batch mode and strict host key checking; core.sshCommand is read where git reads
// it; a foreign client is left alone with a warning; the account's credential helper is never
// called. No test contacts a network remote: the remotes are local bare repositories, the ssh
// address's host is never resolved (the stand-in serves the local repository), and the http
// remote is a loopback test server.

// sshAddr is the ssh address every stand-in serves; nothing resolves its host.
const sshAddr = "git@example.invalid:p.git"

// sshOptions is what NoPromptEnv inserts right after an ssh client's program.
const sshOptions = "-o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no"

// isolate keeps this computer's git configuration out of the test: HOME and the global
// configuration are the test's own (an empty file until a test writes one), no system file, no
// inherited ssh client. It returns the global file's path.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	unsetEnv(t, "GIT_SSH_COMMAND")
	unsetEnv(t, "GIT_SSH")
	return global
}

// unsetEnv removes name for the test, restored after it.
func unsetEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

// sq is s single-quoted for a POSIX shell.
func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// sshStandIn writes <dir>/<name>, a program named like an ssh client that appends its arguments
// to <dir>/<name>.args and serves git's upload-pack or receive-pack from the local repository
// remote, so a push, fetch or clone over sshAddr runs offline; with remote "" it fails every
// connection. It returns the program's path in the host's own form and the arguments file.
func sshStandIn(t *testing.T, dir, name, remote string) (program, argsFile string) {
	t.Helper()
	program = filepath.Join(dir, name)
	argsFile = filepath.ToSlash(program + ".args")
	serve := "echo 'stand-in: no repository' >&2\nexit 1\n"
	if remote != "" {
		serve = "case \"$last\" in\n" +
			"git-upload-pack*) exec git upload-pack " + sq(remote) + " ;;\n" +
			"git-receive-pack*) exec git receive-pack " + sq(remote) + " ;;\n" +
			"esac\n" + serve
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + sq(argsFile) + "\nfor last; do :; done\n" + serve
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return program, argsFile
}

// takeArgs is what the stand-in recorded since the last call, the file then removed.
func takeArgs(t *testing.T, argsFile string) string {
	t.Helper()
	b, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("the stand-in did not run: %v", err)
	}
	if err := os.Remove(argsFile); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// wantBatch fails unless the stand-in ran for service with the three options.
func wantBatch(t *testing.T, what, argsFile, service string) {
	t.Helper()
	got := takeArgs(t, argsFile)
	if !strings.Contains(got, sshOptions) || !strings.Contains(got, service) || !strings.Contains(got, "example.invalid") {
		t.Errorf("%s: the ssh client got %q, want %q and %s", what, got, sshOptions, service)
	}
}

func errCode(err error) string {
	var ge *git.Error
	if errors.As(err, &ge) {
		return ge.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// sshCommandVar is NoPromptEnv's GIT_SSH_COMMAND, "" when it sets none.
func sshCommandVar(t *testing.T, dir string) string {
	t.Helper()
	for _, v := range git.NoPromptEnv(context.Background(), dir, "askpass", nil) {
		if v.Name == "GIT_SSH_COMMAND" {
			return v.Value
		}
	}
	return ""
}

// TestNoPromptSSHPushFetchClone: with an ssh client on GIT_SSH_COMMAND, the fetch at session
// start, the handoff's push, the clone and the push check each run it with the three options,
// and the push check writes nothing at the remote; ssh itself is not warned about.
func TestNoPromptSSHPushFetchClone(t *testing.T) {
	isolate(t)
	f := newFixture(t)
	ssh, args := sshStandIn(t, t.TempDir(), "ssh", f.remote)
	t.Setenv("GIT_SSH_COMMAND", sq(filepath.ToSlash(ssh)))
	gittest.Git(t, f.sess.Canonical, "remote", "set-url", "origin", sshAddr)
	ctx := context.Background()
	askpass := f.backend.Askpass()

	if r, err := git.Fetch(ctx, f.sess, askpass, nil); err != nil || r.Stale {
		t.Fatalf("fetch over ssh: %+v %v", r, err)
	}
	wantBatch(t, "the fetch", args, "git-upload-pack")

	head := gittest.Commit(t, gittest.Driver, nil, f.tree, "a.txt", "a\n", msg("one", opus))
	h := f.handoff(git.ModePush)
	var warned []string
	h.Warn = func(l string) { warned = append(warned, l) }
	if out, err := h.Run(ctx, false); err != nil || out.Outcome != git.OutcomePushed {
		t.Fatalf("handoff over ssh: %+v %v", out, err)
	}
	wantBatch(t, "the handoff's push", args, "git-receive-pack")
	if got := strings.TrimSpace(gittest.Git(t, f.remote, "rev-parse", "broodforge/test/s0001")); got != head {
		t.Errorf("remote branch %q, want %q", got, head)
	}
	if len(warned) != 0 {
		t.Errorf("ssh itself warned: %q", warned)
	}

	dst := filepath.ToSlash(filepath.Join(t.TempDir(), "clone"))
	if err := git.CloneCanonical(ctx, askpass, sshAddr, dst, nil); err != nil {
		t.Fatalf("clone over ssh: %v", err)
	}
	wantBatch(t, "the clone", args, "git-upload-pack")

	if err := git.PushCheck(ctx, f.sess.Canonical, "origin", "refs/heads/main", "broodforge/test/setup-check", askpass, nil); err != nil {
		t.Fatalf("push check over ssh: %v", err)
	}
	wantBatch(t, "the push check", args, "git-receive-pack")
	if out := gittest.Git(t, f.remote, "branch", "--list", "broodforge/test/setup-check"); strings.TrimSpace(out) != "" {
		t.Errorf("the dry run wrote a branch: %q", out)
	}
}

// TestNoPromptSSHLand: a main land's fetch and push both run the ssh client with the options.
func TestNoPromptSSHLand(t *testing.T) {
	isolate(t)
	f := newFixture(t)
	ssh, args := sshStandIn(t, t.TempDir(), "ssh", f.remote)
	t.Setenv("GIT_SSH_COMMAND", sq(filepath.ToSlash(ssh)))
	gittest.Git(t, f.sess.Canonical, "remote", "set-url", "origin", sshAddr)
	head := gittest.Commit(t, gittest.Driver, nil, f.tree, "a.txt", "a\n", msg("one", opus))
	var tips []string
	h := f.lander(&tips)
	res, err := h.Land(context.Background(), git.LandOptions{Gate: h.Gate})
	if err != nil || res.Outcome.Outcome != git.OutcomeLanded || res.Stale != "" {
		t.Fatalf("land over ssh: %+v %v", res, err)
	}
	got := takeArgs(t, args)
	for _, service := range []string{"git-upload-pack", "git-receive-pack"} {
		n := 0
		for _, l := range strings.Split(got, "\n") {
			if strings.Contains(l, service) {
				n++
				if !strings.Contains(l, sshOptions) {
					t.Errorf("the land's %s ran without the options: %q", service, l)
				}
			}
		}
		if n == 0 {
			t.Errorf("the land made no %s call: %q", service, got)
		}
	}
	if got := f.rev(t, f.remote, "main"); got != head {
		t.Errorf("remote main %s, want %s", got, head)
	}
}

// TestNoPromptEnvQuotesGitSSH: a GIT_SSH program path with a space and a quote, backslashes on
// Windows, is shell-quoted when folded into GIT_SSH_COMMAND and reaches the stand-in as one word.
func TestNoPromptEnvQuotesGitSSH(t *testing.T) {
	isolate(t)
	f := newFixture(t)
	dir := filepath.Join(t.TempDir(), "an ssh's dir")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ssh, args := sshStandIn(t, dir, "ssh", f.remote)
	t.Setenv("GIT_SSH", ssh)
	// A program path: quoted whole, the options right after it.
	want := "'" + strings.ReplaceAll(ssh, "'", `'\''`) + "' " + sshOptions
	if got := sshCommandVar(t, f.sess.Canonical); got != want {
		t.Errorf("GIT_SSH_COMMAND %q, want %q", got, want)
	}
	gittest.Git(t, f.sess.Canonical, "remote", "set-url", "origin", sshAddr)
	if err := git.PushCheck(context.Background(), f.sess.Canonical, "origin", "refs/heads/main", "broodforge/test/setup-check",
		f.backend.Askpass(), nil); err != nil {
		t.Fatalf("push check through GIT_SSH %s: %v", ssh, err)
	}
	wantBatch(t, "GIT_SSH", args, "git-receive-pack")
}

// TestNoPromptCoreSSHCommand: core.sshCommand set in the canonical is the client, over GIT_SSH,
// as git has it, and gets the options.
func TestNoPromptCoreSSHCommand(t *testing.T) {
	isolate(t)
	f := newFixture(t)
	bin := t.TempDir()
	ssh, args := sshStandIn(t, bin, "ssh", f.remote)
	plink, plinkArgs := sshStandIn(t, bin, "plink", f.remote)
	t.Setenv("GIT_SSH", plink)
	gittest.Git(t, f.sess.Canonical, "config", "core.sshCommand", sq(filepath.ToSlash(ssh)))
	gittest.Git(t, f.sess.Canonical, "remote", "set-url", "origin", sshAddr)
	ctx := context.Background()
	if w := git.SSHWarning(ctx, f.sess.Canonical, sshAddr); w != "" {
		t.Errorf("core.sshCommand is ssh, yet: %s", w)
	}
	if err := git.PushCheck(ctx, f.sess.Canonical, "origin", "refs/heads/main", "broodforge/test/setup-check", f.backend.Askpass(), nil); err != nil {
		t.Fatalf("push check through core.sshCommand: %v", err)
	}
	wantBatch(t, "core.sshCommand", args, "git-receive-pack")
	if _, err := os.Stat(plinkArgs); err == nil {
		t.Error("GIT_SSH ran over core.sshCommand")
	}
}

// TestNoPromptCloneReadsGlobalNotTheWorkingRepository: a clone reads core.sshCommand at global
// (then system) scope only; one set in the repository the test stands in is never read.
func TestNoPromptCloneReadsGlobalNotTheWorkingRepository(t *testing.T) {
	global := isolate(t)
	root := t.TempDir()
	_, remote := gittest.Project(t, root, "p")
	bin := t.TempDir()
	good, goodArgs := sshStandIn(t, bin, "ssh", remote)
	bad, badArgs := sshStandIn(t, filepath.Join(root, "projects"), "ssh", remote)
	// The client's own -o comes after the three options, which then win (ssh keeps the first).
	if err := os.WriteFile(global, []byte("[core]\n\tsshCommand = "+sq(filepath.ToSlash(good))+" -o BatchMode=no\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stand := filepath.ToSlash(filepath.Join(root, "projects", "p"))
	gittest.Git(t, stand, "config", "core.sshCommand", sq(filepath.ToSlash(bad)))
	t.Chdir(stand)

	if got, want := sshCommandVar(t, ""), sq(filepath.ToSlash(good))+" "+sshOptions+" -o BatchMode=no"; got != want {
		t.Errorf("a clone's GIT_SSH_COMMAND %q, want %q", got, want)
	}
	dst := filepath.ToSlash(filepath.Join(t.TempDir(), "clone"))
	if err := git.CloneCanonical(context.Background(), "askpass", sshAddr, dst, nil); err != nil {
		t.Fatalf("clone over ssh: %v", err)
	}
	wantBatch(t, "the clone", goodArgs, "git-upload-pack")
	if _, err := os.Stat(badArgs); err == nil {
		t.Error("the clone ran the working repository's core.sshCommand")
	}

	// Nothing at global scope: the clone's client is ssh itself, not the working repository's.
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := sshCommandVar(t, ""), "ssh "+sshOptions; got != want {
		t.Errorf("with no global core.sshCommand, GIT_SSH_COMMAND %q, want %q", got, want)
	}
}

// TestNoPromptForeignClientLeftAlone: a client that is not ssh (on GIT_SSH or GIT_SSH_COMMAND)
// gets no options and a warning for an ssh remote only; the handoff's push through it warns once.
func TestNoPromptForeignClientLeftAlone(t *testing.T) {
	isolate(t)
	ctx := context.Background()
	for _, env := range [][2]string{{"GIT_SSH", "C:/Program Files/PuTTY/plink.exe"}, {"GIT_SSH_COMMAND", "plink -batch"}, {"GIT_SSH_COMMAND", "ssh-wrapper -v"}} {
		unsetEnv(t, "GIT_SSH")
		unsetEnv(t, "GIT_SSH_COMMAND")
		t.Setenv(env[0], env[1])
		if v := sshCommandVar(t, ""); v != "" {
			t.Errorf("%s=%s: GIT_SSH_COMMAND set to %q", env[0], env[1], v)
		}
		if w := git.SSHWarning(ctx, "", sshAddr); !strings.HasPrefix(w, env[0]+" is ") {
			t.Errorf("%s=%s: warning %q", env[0], env[1], w)
		}
		for _, remote := range []string{"https://example.invalid/o/r.git", "/srv/git/repo", "C:/src/repo", `C:\src\repo`, "file:///srv/git/r"} {
			if w := git.SSHWarning(ctx, "", remote); w != "" {
				t.Errorf("%s warned for %s: %s", env[0], remote, w)
			}
		}
	}
	unsetEnv(t, "GIT_SSH_COMMAND")

	f := newFixture(t)
	plink, args := sshStandIn(t, t.TempDir(), "plink", f.remote)
	t.Setenv("GIT_SSH", plink)
	gittest.Git(t, f.sess.Canonical, "remote", "set-url", "origin", sshAddr)
	gittest.Commit(t, gittest.Driver, nil, f.tree, "a.txt", "a\n", msg("one", opus))
	h := f.handoff(git.ModePush)
	var warned []string
	h.Warn = func(l string) { warned = append(warned, l) }
	if out, err := h.Run(ctx, false); err != nil || out.Outcome != git.OutcomePushed {
		t.Fatalf("handoff through a foreign client: %+v %v", out, err)
	}
	if len(warned) != 1 || warned[0] != "GIT_SSH is "+plink+", not ssh: it is left as it is and may ask, which a detached bot cannot answer" {
		t.Errorf("warnings %q, want one naming GIT_SSH", warned)
	}
	if got := takeArgs(t, args); strings.Contains(got, "BatchMode") {
		t.Errorf("the foreign client got the options: %q", got)
	}
}

// TestNoPromptSSHChoice: the client is judged by git's rule, its program's last path part ssh or
// ssh.exe in any case, quotes removed; the options go right after the program word as written,
// its quotes kept, ahead of the client's own arguments. want "" is a client left alone.
func TestNoPromptSSHChoice(t *testing.T) {
	isolate(t)
	const o = " " + sshOptions
	for cmd, want := range map[string]string{
		"ssh":               "ssh" + o,
		"ssh -i ~/.ssh/bot": "ssh" + o + " -i ~/.ssh/bot",
		`"C:/Program Files/Git/usr/bin/ssh.exe" -v`: `"C:/Program Files/Git/usr/bin/ssh.exe"` + o + " -v",
		"'/usr/bin/SSH.EXE'":                        "'/usr/bin/SSH.EXE'" + o,
		`/opt/my\ tools/ssh -4`:                     `/opt/my\ tools/ssh` + o + " -4",
		`ssh	-p 2222`:                               "ssh" + o + "\t-p 2222",
		"plink -batch":                              "",
		"/usr/local/bin/ssh-agent-wrapper":          "",
		"sshpass -p x ssh":                          "",
	} {
		t.Setenv("GIT_SSH_COMMAND", cmd)
		if got := sshCommandVar(t, ""); got != want {
			t.Errorf("GIT_SSH_COMMAND=%s: %q, want %q", cmd, got, want)
		}
	}
}

// TestNoPromptOptionsWinOverTheUsersOwn: ssh takes the first value it obtains for an option, so
// the three options must come before any -o in the client's own command line.
func TestNoPromptOptionsWinOverTheUsersOwn(t *testing.T) {
	isolate(t)
	for _, cmd := range []string{
		"ssh -o BatchMode=no -o StrictHostKeyChecking=accept-new",
		`"C:/Program Files/Git/usr/bin/ssh.exe" -oStrictHostKeyChecking=no -oBatchMode=no`,
	} {
		t.Setenv("GIT_SSH_COMMAND", cmd)
		got := sshCommandVar(t, "")
		for _, opt := range []string{"BatchMode=", "StrictHostKeyChecking="} {
			if i, j := strings.Index(got, opt+"yes"), strings.Index(got, opt); i < 0 || i != j {
				t.Errorf("GIT_SSH_COMMAND=%s: %q lets the client's own %s win", cmd, got, opt)
			}
		}
	}
}

// TestSSHWarningNamesTheProgramOnly: the warning names the client's program, never its
// arguments, which may carry a password (plink -pw, sshpass -p).
func TestSSHWarningNamesTheProgramOnly(t *testing.T) {
	isolate(t)
	t.Setenv("GIT_SSH_COMMAND", "plink -batch -pw s3cret-pass")
	if w := git.SSHWarning(context.Background(), "", sshAddr); w == "" || strings.Contains(w, "s3cret-pass") {
		t.Errorf("warning %q", w)
	}
}

func TestSSHHostRemoteHelper(t *testing.T) {
	for _, addr := range []string{"ext::ssh -i key example.com %S r.git", "fd::7"} {
		if h, ok := git.SSHHost(addr); ok {
			t.Errorf("SSHHost(%q) = %q true, want false", addr, h)
		}
	}
}

func TestSSHHost(t *testing.T) {
	for addr, want := range map[string]string{
		"git@github.com:owner/repo.git":        "github.com",
		"ssh://git@example.com:22/owner/r.git": "example.com",
		"git+ssh://example.com/owner/r.git":    "example.com",
		"ssh://git@[::1]:2222/r.git":           "::1",
		"git@[fe80::1]:r.git":                  "fe80::1",
		"example.com:owner/r.git":              "example.com",
		"https://example.com/o/r.git":          "",
		"file:///srv/git/r":                    "",
		"C:/src/repo":                          "",
		`C:\src\repo`:                          "",
		"/srv/git/repo":                        "",
		"./repo:with-colon":                    "",
		"../a/b:c":                             "",
	} {
		got, ok := git.SSHHost(addr)
		if got != want || ok != (want != "") {
			t.Errorf("SSHHost(%q) = %q %v, want %q", addr, got, ok, want)
		}
	}
}

// TestPushCheckLocalRemotes: the push check against a local bare remote and against a folder's
// repository for a branch not checked out passes and writes nothing; a remote that is gone is
// push-check with git's line.
func TestPushCheckLocalRemotes(t *testing.T) {
	isolate(t)
	ctx := context.Background()
	root := t.TempDir()
	canonical, remote := gittest.Project(t, root, "alpha")
	const branch = "broodforge/test/setup-check"
	if err := git.PushCheck(ctx, canonical, "origin", "refs/heads/main", branch, "askpass", nil); err != nil {
		t.Errorf("push check to a bare remote: %v", err)
	}
	if out := gittest.Git(t, remote, "branch", "--list", "broodforge/*"); strings.TrimSpace(out) != "" {
		t.Errorf("the dry run wrote a branch: %q", out)
	}

	other := filepath.ToSlash(filepath.Join(root, "other"))
	gittest.Git(t, root, "clone", "--quiet", canonical, other)
	if err := git.PushCheck(ctx, other, "origin", "refs/heads/main", branch, "askpass", nil); err != nil {
		t.Errorf("push check to a folder's repository: %v", err)
	}
	if out := gittest.Git(t, canonical, "branch", "--list", "broodforge/*"); strings.TrimSpace(out) != "" {
		t.Errorf("the dry run wrote a branch in the folder's repository: %q", out)
	}

	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	err := git.PushCheck(ctx, canonical, "origin", "refs/heads/main", branch, "askpass", nil)
	if errCode(err) != git.CodePushCheck || !strings.Contains(err.Error(), "git push: ") {
		t.Errorf("push check to a gone remote: %v", err)
	}
}

// TestNoPromptSkipsCredentialHelpers: a credential helper in the test's global configuration is
// called by a plain clone of a remote that asks for a password, and never by the clone, the fetch
// or the push check.
func TestNoPromptSkipsCredentialHelpers(t *testing.T) {
	global := isolate(t)
	dir := t.TempDir()
	called := filepath.ToSlash(filepath.Join(dir, "called"))
	cfg := "[credential]\n\thelper = \"!f() { echo called >> " + sq(called) + "; }; f\"\n"
	if err := os.WriteFile(global, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	url := srv.URL + "/owner/repo.git"
	askpass := filepath.ToSlash(filepath.Join(dir, "no-askpass"))

	plain := exec.Command("git", "clone", "--quiet", url, filepath.Join(dir, "plain"))
	plain.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS="+askpass)
	_ = plain.Run()
	if _, err := os.Stat(called); err != nil {
		t.Skipf("a plain clone did not call the helper either (%v); nothing to compare", err)
	}
	if err := os.Remove(called); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := git.CloneCanonical(ctx, askpass, url, filepath.ToSlash(filepath.Join(dir, "named")), nil); errCode(err) != git.CodeClone {
		t.Errorf("clone of a remote that asks: %v", err)
	}
	canonical, _ := gittest.Project(t, filepath.Join(dir, "p"), "p")
	gittest.Git(t, canonical, "remote", "set-url", "origin", url)
	if err := git.PushCheck(ctx, canonical, "origin", "refs/heads/main", "broodforge/test/setup-check", askpass, nil); errCode(err) != git.CodePushCheck {
		t.Errorf("push check to a remote that asks: %v", err)
	}
	s := git.Session{Root: dir, ID: "s0001", Instance: "test", Canonical: canonical, Remote: "origin", DefaultBranch: "main"}
	if r, err := git.Fetch(ctx, s, askpass, nil); err != nil || !r.Stale {
		t.Errorf("fetch from a remote that asks: %+v %v", r, err)
	}
	if _, err := os.Stat(called); err == nil {
		t.Error("a git that can ask nothing called the account's credential helper")
	}
}
