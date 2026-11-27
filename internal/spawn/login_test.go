// SPDX-License-Identifier: GPL-3.0-or-later

package spawn

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The sign-in's functions against the login stand-in (internal/tools/loginstandin), built once
// per test binary. Nothing here prints what the stand-in prints: its link stays in a buffer.

var (
	standinOnce sync.Once
	standinPath string
	standinErr  error
)

func loginStandin(t *testing.T) string {
	t.Helper()
	standinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "broodforge-loginstandin-")
		if err != nil {
			standinErr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "github.com/jasondorjeshort/broodforge/internal/tools/loginstandin")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			standinErr = errors.New(err.Error() + ": " + string(out))
			return
		}
		name := "loginstandin"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		standinPath = filepath.Join(dir, name)
	})
	if standinErr != nil {
		t.Fatalf("build the login stand-in: %v", standinErr)
	}
	return standinPath
}

// envNames is standin-env.txt's names.
func envNames(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "standin-env.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

func signedIn(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "standin-login.json"))
	return err == nil
}

// TestEngineLoginEnvironment: of the parent's CLAUDE_X, ANTHROPIC_API_KEY and
// CLAUDE_CODE_GIT_BASH_PATH only the last reaches the child, beside the CLAUDE_CONFIG_DIR and
// DISABLE_AUTOUPDATER the sign-in sets; good-code signs the stand-in in.
func TestEngineLoginEnvironment(t *testing.T) {
	engine := loginStandin(t)
	t.Setenv("CLAUDE_X", "x")
	t.Setenv("ANTHROPIC_API_KEY", "not-a-key")
	t.Setenv("CLAUDE_CODE_GIT_BASH_PATH", "/usr/bin/bash")
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := EngineLogin(context.Background(), engine, dir, strings.NewReader("good-code\n"), &out, &errOut); err != nil {
		t.Fatalf("EngineLogin: %v (stderr %d bytes)", err, errOut.Len())
	}
	if !signedIn(dir) {
		t.Error("good-code left no standin-login.json")
	}
	if !strings.HasPrefix(out.String(), "Open https://example.invalid/authorize?") {
		t.Errorf("the stand-in's stdout did not reach the writer (%d bytes)", out.Len())
	}
	seen := map[string]bool{}
	for _, n := range envNames(t, dir) {
		up := strings.ToUpper(n)
		seen[up] = true
		if (strings.HasPrefix(up, "CLAUDE") || strings.HasPrefix(up, "ANTHROPIC_")) &&
			up != "CLAUDE_CONFIG_DIR" && up != "CLAUDE_CODE_GIT_BASH_PATH" {
			t.Errorf("the child got %s", n)
		}
	}
	for _, n := range []string{"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_GIT_BASH_PATH", "DISABLE_AUTOUPDATER"} {
		if !seen[n] {
			t.Errorf("the child lacks %s", n)
		}
	}
}

// TestEngineLoginExits: a wrong code is the stand-in's exit 1 as an *exec.ExitError; a hang
// ends when the context does; a missing engine is spawn-failed.
func TestEngineLoginExits(t *testing.T) {
	engine := loginStandin(t)
	dir := t.TempDir()
	var out bytes.Buffer
	err := EngineLogin(context.Background(), engine, dir, strings.NewReader("bad-code\n"), &out, &out)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 || signedIn(dir) {
		t.Errorf("bad-code: %v, signed in %v", err, signedIn(dir))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if err := EngineLogin(ctx, engine, dir, strings.NewReader("hang\n"), &out, &out); err == nil || time.Since(start) > 20*time.Second {
		t.Errorf("hang: %v after %v", err, time.Since(start))
	}
	if err := EngineLogin(context.Background(), filepath.Join(dir, "no-such-engine"), dir, strings.NewReader(""), &out, &out); code(err) != CodeSpawnFailed {
		t.Errorf("missing engine: %v", err)
	}
}

// withStdio runs f with os.Stdin a pipe holding input and os.Stdout and os.Stderr the null
// device, so the console form's child reads the pipe and prints nowhere a test log shows.
func withStdio(t *testing.T, input string, f func()) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(input); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	in, out, errOut := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = r, null, null
	defer func() {
		os.Stdin, os.Stdout, os.Stderr = in, out, errOut
		_ = r.Close()
		_ = null.Close()
	}()
	f()
}

// TestEngineLoginConsole: the console form hands the caller's stdin, here a pipe, through to
// the child as it is, and returns the child's exit code.
func TestEngineLoginConsole(t *testing.T) {
	engine := loginStandin(t)
	dir := t.TempDir()
	var code1, code0 int
	var err1, err0 error
	withStdio(t, "bad-code\n", func() { code1, err1 = EngineLoginConsole(context.Background(), engine, dir) })
	if code1 != 1 || err1 != nil || signedIn(dir) {
		t.Errorf("bad-code: exit %d %v, signed in %v", code1, err1, signedIn(dir))
	}
	withStdio(t, "good-code\n", func() { code0, err0 = EngineLoginConsole(context.Background(), engine, dir) })
	if code0 != 0 || err0 != nil || !signedIn(dir) {
		t.Errorf("good-code: exit %d %v, signed in %v", code0, err0, signedIn(dir))
	}
	c, err := EngineLoginConsole(context.Background(), filepath.Join(dir, "no-such-engine"), dir)
	if c != -1 || code(err) != CodeSpawnFailed {
		t.Errorf("missing engine: exit %d %v", c, err)
	}
}

// TestEngineLoginStatus: the status form reads the exit code alone, 1 before the sign-in and
// 0 after it.
func TestEngineLoginStatus(t *testing.T) {
	engine := loginStandin(t)
	dir := t.TempDir()
	if err := EngineLoginStatus(engine, dir); code(err) != CodeLoginStatus || !strings.Contains(err.Error(), "exited 1") {
		t.Errorf("before the sign-in: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "standin-login.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EngineLoginStatus(engine, dir); err != nil {
		t.Errorf("after the sign-in: %v", err)
	}
	if err := EngineLoginStatus(filepath.Join(dir, "no-such-engine"), dir); code(err) != CodeSpawnFailed {
		t.Errorf("missing engine: %v", err)
	}
}

// TestEngineLoginStdinLeftOpen: a stdin that gives the code and then stays open (the relay's, as
// C25's runs had it) does not hold the return: good-code exits 0 and EngineLogin returns nil
// within loginWaitDelay, not os/exec's ErrWaitDelay after it.
func TestEngineLoginStdinLeftOpen(t *testing.T) {
	engine := loginStandin(t)
	dir := t.TempDir()
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() { _, _ = io.WriteString(pw, "good-code\n") }() // and never closed
	var out bytes.Buffer
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- EngineLogin(context.Background(), engine, dir, pr, &out, &out) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("EngineLogin with stdin left open: %v", err)
		}
		if d := time.Since(start); d >= loginWaitDelay {
			t.Errorf("returned after %v, not within %v", d, loginWaitDelay)
		}
	case <-time.After(loginWaitDelay + 10*time.Second):
		t.Fatal("EngineLogin did not return with stdin left open")
	}
	if !signedIn(dir) {
		t.Error("good-code left no standin-login.json")
	}
}

// TestEngineLoginBackend: the backends' login methods (P51): same-account runs the stand-in
// with its engine.path, refuses spawn-failed without one; the held Linux backend refuses both
// preflight-backend: held.
func TestEngineLoginBackend(t *testing.T) {
	engine := loginStandin(t)
	dir := t.TempDir()
	b, err := NewSameAccount(Config{Backend: NameSameAccount, EnginePath: engine})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := b.EngineLogin(context.Background(), dir, strings.NewReader("good-code\n"), &out, &out); err != nil {
		t.Fatalf("EngineLogin: %v", err)
	}
	if err := b.EngineLoginStatus(dir); err != nil {
		t.Errorf("EngineLoginStatus after good-code: %v", err)
	}
	unset, err := NewSameAccount(Config{Backend: NameSameAccount})
	if err != nil {
		t.Fatal(err)
	}
	if err := unset.EngineLogin(context.Background(), dir, strings.NewReader(""), &out, &out); code(err) != CodeSpawnFailed {
		t.Errorf("no engine.path: %v", err)
	}
	if err := unset.EngineLoginStatus(dir); code(err) != CodeSpawnFailed {
		t.Errorf("no engine.path, status: %v", err)
	}
	var held Backend = LinuxSudoBwrap{}
	if err := held.EngineLogin(context.Background(), dir, strings.NewReader(""), &out, &out); code(err) != CodeBackendHeld {
		t.Errorf("held EngineLogin: %v", err)
	}
	if err := held.EngineLoginStatus(dir); code(err) != CodeBackendHeld {
		t.Errorf("held EngineLoginStatus: %v", err)
	}
}

// TestOwnsDirLink: a link the caller made is judged by the folder it reaches: on Windows a
// junction to %SystemRoot%\System32 (owned by TrustedInstaller), elsewhere a symlink to / (owned
// by root, so skipped under root). Both the target and the link are not the caller's, with no
// error. The link is removed before TempDir's cleanup, so that never walks into the target.
func TestOwnsDirLink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	var target string
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			t.Skip("no SystemRoot")
		}
		target = filepath.Join(root, "System32")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v %s", err, out)
		}
	} else {
		if os.Geteuid() == 0 {
			t.Skip("root owns /")
		}
		target = "/"
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if err := os.Remove(link); err != nil {
			t.Errorf("remove the link: %v", err)
		}
	})
	if ok, err := OwnsDir(target); ok || err != nil {
		t.Errorf("OwnsDir(%s): %v %v, want false and no error", target, ok, err)
	}
	if ok, err := OwnsDir(link); ok || err != nil {
		t.Errorf("OwnsDir(link to %s): %v %v, want false and no error", target, ok, err)
	}
}

// TestOwnsDir: a directory the test made is the caller's; a missing one is the OS error; a
// file is not a directory the caller owns; on Unix under root, one chowned away is not.
func TestOwnsDir(t *testing.T) {
	dir := t.TempDir()
	if ok, err := OwnsDir(dir); !ok || err != nil {
		t.Errorf("own directory: %v %v", ok, err)
	}
	var pe *os.PathError
	if ok, err := OwnsDir(filepath.Join(dir, "missing")); ok || !errors.As(err, &pe) {
		t.Errorf("missing directory: %v %v", ok, err)
	}
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := OwnsDir(file); ok || err != nil {
		t.Errorf("a file: %v %v", ok, err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		t.Skip("a directory of another account needs root on Unix")
	}
	other := filepath.Join(dir, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(other, 65534, 65534); err != nil {
		t.Fatal(err)
	}
	if ok, err := OwnsDir(other); ok || err != nil {
		t.Errorf("chowned away: %v %v", ok, err)
	}
}
