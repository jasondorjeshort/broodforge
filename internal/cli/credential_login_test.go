// SPDX-License-Identifier: GPL-3.0-or-later

package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/cli"
	"github.com/jasondorjeshort/broodforge/internal/cli/clitest"
	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
)

// credential login <id> (P50) against controltest's credential handlers and the login
// stand-in (internal/tools/loginstandin) as engine.path. The stand-in's link is never logged:
// loginRun logs the exit code and stderr alone.

var (
	loginStandinOnce sync.Once
	loginStandinPath string
	loginStandinErr  error
)

func loginStandin(t *testing.T) string {
	t.Helper()
	loginStandinOnce.Do(func() {
		// A directory of its own, not the first test's TempDir: the binary outlives that test.
		// TestMain removes it.
		dir, err := os.MkdirTemp("", "broodforge-loginstandin-")
		if err != nil {
			loginStandinErr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "github.com/jasondorjeshort/broodforge/internal/tools/loginstandin")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			loginStandinErr = errors.New(err.Error() + ": " + string(out))
			return
		}
		// loginstandin, or loginstandin.exe on Windows: the one file go build wrote.
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			loginStandinErr = errors.New("expected one file in " + dir)
			return
		}
		loginStandinPath = filepath.ToSlash(filepath.Join(dir, entries[0].Name()))
	})
	if loginStandinErr != nil {
		t.Fatalf("build the login stand-in: %v", loginStandinErr)
	}
	return loginStandinPath
}

// writeLoginConfig writes a complete config/instance.json under the harness's instanceName,
// engine.path and spawn.backend as given.
func writeLoginConfig(t *testing.T, root, engine, backend string) {
	t.Helper()
	name, err := config.InstanceName(root)
	if err != nil {
		t.Fatal(err)
	}
	q := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	b := []byte(`{
  "schemaVersion": 1, "instanceName": ` + q(name) + `,
  "credentials": { "keyFile": ` + q(filepath.ToSlash(filepath.Join(root, "test.key"))) + ` },
  "discord": { "mode": "dry-run", "applicationId": "", "guildId": "", "botCredentialId": "", "noticeChannelId": "" },
  "engine": { "path": ` + q(engine) + `, "version": "", "gitBashPath": "", "fakeFixtures": "" },
  "spawn": { "backend": ` + q(backend) + `, "interruptTimeoutSeconds": null },
  "paths": { "install": ` + q(filepath.ToSlash(root)) + ` },
  "roleGroups": { "trusted": ["10"] },
  "defaults": { "idleTimeoutMinutes": 60, "promptTimeoutMinutes": 5, "mode": "prompt", "harness": "fake" }
}`)
	if err := os.MkdirAll(filepath.Join(root, "config", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config", "instance.json"), append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// loginRun runs the binary with stdin and returns its result, logging the exit code and stderr
// but not stdout, which carries the stand-in's link.
func loginRun(t *testing.T, env []string, stdin string, args ...string) clitest.Result {
	t.Helper()
	cmd := exec.Command(clitest.Binary(t), args...)
	cmd.Env = clitest.Environ(env)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := clitest.Result{Stdout: out.String(), Stderr: errb.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.Code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run %q: %v", args, err)
	}
	t.Logf("$ broodforge %s\nexit %d\nstderr: %q", strings.Join(args, " "), r.Code, r.Stderr)
	return r
}

func TestCredentialLogin(t *testing.T) {
	engine := loginStandin(t)
	root, stop := credentialHarness(t)
	writeLoginConfig(t, root, engine, "same-account")
	r := func(args ...string) []string { return append([]string{"--root", root}, args...) }
	add := func(stdin string, args ...string) string {
		t.Helper()
		res := runStdin(t, nil, stdin, r(append([]string{"credential", "add"}, args...)...)...)
		id := strings.TrimSuffix(res.Stdout, "\n")
		if res.Code != 0 || !credID.MatchString(id) {
			t.Fatalf("credential add %v: exit %d %q %q", args, res.Code, res.Stdout, res.Stderr)
		}
		return id
	}
	sub := add("", "--kind", "subscription", "--user", "1001", "--label", "owner")
	dir := filepath.ToSlash(filepath.Join(root, "harness", sub))
	line := func(status string) string { return sub + "  subscription  1001  owner  " + status + "  -\n" }

	// A wrong code: the engine's exit 1, the status unchanged.
	res := loginRun(t, nil, "bad-code\n", r("credential", "login", sub)...)
	want(t, clitest.Result{Code: res.Code, Stderr: res.Stderr}, 1, "", "error: login-failed: the engine's sign-in exited 1; "+sub+" is still needs-login\n")
	want(t, clitest.Run(t, nil, r("credential", "show", sub)...), 0, line("needs-login"), "")

	// An engine that exits 0 and signs nothing in: auth status says so.
	marker := filepath.Join(dir, "standin-no-marker")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res = loginRun(t, nil, "good-code\n", r("credential", "login", sub)...)
	want(t, clitest.Result{Code: res.Code, Stderr: res.Stderr}, 1, "", "error: login-unconfirmed: the engine exited 0 but reports no sign-in; "+sub+" is still needs-login\n")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	// The sign-in: usable, one credential-login row; the child got CLAUDE_CONFIG_DIR and the
	// Git Bash path and no other CLAUDE* or ANTHROPIC_* name of the caller's.
	env := []string{"CLAUDE_X=1", "ANTHROPIC_API_KEY=not-a-key", "CLAUDE_CODE_GIT_BASH_PATH=/usr/bin/bash"}
	res = loginRun(t, env, "good-code\n", r("credential", "login", sub)...)
	if res.Code != 0 || res.Stderr != "" || lastLine(res.Stdout)+"\n" != line("usable") {
		t.Errorf("good-code: exit %d, last line %q, stderr %q", res.Code, lastLine(res.Stdout), res.Stderr)
	}
	show := clitest.Run(t, nil, r("credential", "show", sub, "--json")...)
	if !strings.Contains(show.Stdout, `"status":"usable"`) {
		t.Errorf("show --json: %s", show.Stdout)
	}
	b, err := os.ReadFile(filepath.Join(dir, "standin-env.txt"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, n := range strings.Fields(string(b)) {
		up := strings.ToUpper(n)
		seen[up] = true
		if (strings.HasPrefix(up, "CLAUDE") || strings.HasPrefix(up, "ANTHROPIC_")) && up != "CLAUDE_CONFIG_DIR" && up != "CLAUDE_CODE_GIT_BASH_PATH" {
			t.Errorf("the engine got %s", n)
		}
	}
	if !seen["CLAUDE_CONFIG_DIR"] || !seen["CLAUDE_CODE_GIT_BASH_PATH"] {
		t.Errorf("the engine's names: %s", b)
	}
	audit := clitest.Run(t, nil, r("--json", "audit", "--kind", "credential-login")...)
	rows := strings.Split(strings.TrimSpace(audit.Stdout), "\n")
	if audit.Code != 0 || len(rows) != 1 || !strings.Contains(rows[0], `"phase":null`) || !strings.Contains(rows[0], `"actor":"host"`) ||
		!strings.Contains(rows[0], `"details":{"id":"`+sub+`","route":"host"}`) {
		t.Errorf("audit: exit %d %q %q", audit.Code, audit.Stdout, audit.Stderr)
	}

	// --print, with the bot: both forms; --json one object.
	sh := "CLAUDE_CONFIG_DIR=" + dir + " " + engine + " auth login"
	ps := "$env:CLAUDE_CONFIG_DIR = '" + dir + "'; & '" + engine + "' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR"
	printed := "sh  " + sh + "\npowershell  " + ps + "\n"
	want(t, clitest.Run(t, nil, r("credential", "login", sub, "--print")...), 0, printed, "")
	pj, err := json.Marshal(map[string]string{"sh": sh, "powershell": ps})
	if err != nil {
		t.Fatal(err)
	}
	pjs := string(pj)
	if got := clitest.Run(t, nil, r("--json", "credential", "login", sub, "--print")...); got.Code != 0 || !jsonEqual(got.Stdout, pjs) {
		t.Errorf("--print --json: %q, want %s", got.Stdout, pjs)
	}

	// Refusals before anything starts.
	api := add("scratch", "--kind", "api-key", "--user", "1001", "--label", "k")
	bot := add("placeholder", "--instance", "--kind", "bot-token", "--label", "bot")
	gone := add("", "--kind", "subscription", "--user", "1001", "--label", "gone")
	want(t, clitest.Run(t, nil, r("credential", "remove", gone)...), 0, gone+"  subscription  1001  gone  removed  -\n", "")
	for id, line := range map[string]string{
		api:         "error: not-subscription: " + api + " is an api-key credential\n",
		bot:         "error: bad-kind: " + bot + " is the instance's bot-token credential; it has no login\n",
		gone:        "error: removed: " + gone + " is removed\n",
		"cred-nope": "error: unknown-credential: no credential cred-nope\n",
	} {
		want(t, loginRun(t, nil, "good-code\n", r("credential", "login", id)...), 1, "", line)
	}
	want(t, clitest.Run(t, nil, r("credential", "login", sub, "--done", "--print")...), 2, "", "error: usage: credential login: --done and --print are exclusive\n")
	want(t, clitest.Run(t, nil, r("credential", "login")...), 2, "", "error: usage: credential login: missing <id>\n")
	// P51: the host has no command that starts a relayed login; --relay is gone.
	want(t, clitest.Run(t, nil, r("credential", "login", sub, "--relay")...), 2, "", "error: usage: credential login: flag provided but not defined: -relay\n")

	sub2 := add("", "--kind", "subscription", "--user", "1001", "--label", "two")
	dir2 := filepath.ToSlash(filepath.Join(root, "harness", sub2))
	envFile := filepath.Join(dir2, "standin-env.txt")
	writeLoginConfig(t, root, engine, "linux-sudo-bwrap")
	want(t, loginRun(t, nil, "good-code\n", r("credential", "login", sub2)...), 1, "",
		"error: login-backend: "+sub2+" is signed in by setup login on the linux-sudo-bwrap backend\n")
	writeLoginConfig(t, root, "", "same-account")
	want(t, loginRun(t, nil, "good-code\n", r("credential", "login", sub2)...), 1, "",
		"error: no-engine: engine.path is unset or not a file (unset); run setup engine\n")
	want(t, clitest.Run(t, nil, r("credential", "login", sub2, "--print")...), 0,
		"sh  CLAUDE_CONFIG_DIR="+dir2+" claude auth login\npowershell  $env:CLAUDE_CONFIG_DIR = '"+dir2+"'; & 'claude' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR\n", "")
	writeLoginConfig(t, root, engine, "same-account")

	// Another account's directory, in process with the ownership check stubbed.
	restore := cli.SetOwnsDir(func(string) (bool, error) { return false, nil })
	var out, errb bytes.Buffer
	code := cli.Run(r("credential", "login", sub2), strings.NewReader("good-code\n"), &out, &errb)
	restore()
	want(t, clitest.Result{Code: code, Stdout: out.String(), Stderr: errb.String()}, 1, "",
		"error: login-account: "+dir2+" belongs to another account; sign it in from that account\n")
	if _, err := os.Stat(envFile); err == nil {
		t.Error("a refused sign-in started the engine")
	}

	// The wire's credential.login without done is bad-args: the sign-in is the CLI's.
	addr, err := control.Address(root, mustName(t, root))
	if err != nil {
		t.Fatal(err)
	}
	_, err = control.Do(context.Background(), addr, "credential.login", json.RawMessage(`{"id":"`+sub2+`"}`), nil)
	var ce *control.Error
	if !errors.As(err, &ce) || ce.Code != control.CodeBadArgs {
		t.Errorf("credential.login without done: %v", err)
	}

	// No bot: the sign-in starts nothing; --print still prints from the store file.
	stop()
	res = loginRun(t, nil, "good-code\n", r("credential", "login", sub2)...)
	if res.Code != 1 || !strings.HasPrefix(res.Stderr, "error: not-running: no bot at ") {
		t.Errorf("no bot: exit %d %q", res.Code, res.Stderr)
	}
	if _, err := os.Stat(envFile); err == nil {
		t.Error("the sign-in without a bot started the engine")
	}
	want(t, clitest.Run(t, nil, r("credential", "login", sub, "--print")...), 0, printed, "")
	if got := clitest.Run(t, nil, r("credential", "login", sub, "--done")...); got.Code != 1 || !strings.HasPrefix(got.Stderr, "error: not-running: no bot at ") {
		t.Errorf("--done without a bot: exit %d %q", got.Code, got.Stderr)
	}
}

// TestCredentialLoginNotRecorded: a bot that stops answering between the record's read and the
// recording leaves a signed-in credential the command says how to record. In process: the
// ownership check, which runs between the two, stops the bot; os.Stdin is a pipe holding the
// code and os.Stdout the null device, so the stand-in's link goes nowhere a log shows.
func TestCredentialLoginNotRecorded(t *testing.T) {
	engine := loginStandin(t)
	root, stop := credentialHarness(t)
	writeLoginConfig(t, root, engine, "same-account")
	res := runStdin(t, nil, "", "--root", root, "credential", "add", "--kind", "subscription", "--user", "1001", "--label", "owner")
	sub := strings.TrimSuffix(res.Stdout, "\n")
	if res.Code != 0 || !credID.MatchString(sub) {
		t.Fatalf("add: exit %d %q %q", res.Code, res.Stdout, res.Stderr)
	}
	restore := cli.SetOwnsDir(func(string) (bool, error) { stop(); return true, nil })
	defer restore()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("good-code\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = r, null
	var out, errb bytes.Buffer
	code := cli.Run([]string{"--root", root, "credential", "login", sub}, strings.NewReader(""), &out, &errb)
	os.Stdin, os.Stdout = stdin, stdout
	_ = r.Close()
	_ = null.Close()

	want(t, clitest.Result{Code: code, Stdout: out.String(), Stderr: errb.String()}, 1, "",
		"error: not-running: signed in but not recorded; start the bot, then run credential login "+sub+" --done\n")
	if _, err := os.Stat(filepath.Join(root, "harness", sub, "standin-login.json")); err != nil {
		t.Errorf("the engine did not sign in: %v", err)
	}
	want(t, clitest.Run(t, nil, "--root", root, "credential", "show", sub), 0, sub+"  subscription  1001  owner  needs-login  -\n", "")
}

// TestCredentialLoginMessages: an OS error's full stop is trimmed before login-account's
// semicolon; an exit code above 255 prints in hex.
func TestCredentialLoginMessages(t *testing.T) {
	root, _ := credentialHarness(t)
	writeLoginConfig(t, root, loginStandin(t), "same-account")
	res := runStdin(t, nil, "", "--root", root, "credential", "add", "--kind", "subscription", "--user", "1001", "--label", "owner")
	sub := strings.TrimSuffix(res.Stdout, "\n")
	dir := filepath.ToSlash(filepath.Join(root, "harness", sub))
	restore := cli.SetOwnsDir(func(d string) (bool, error) {
		return false, &os.PathError{Op: "owner", Path: d, Err: errors.New("Access is denied.")}
	})
	var out, errb bytes.Buffer
	code := cli.Run([]string{"--root", root, "credential", "login", sub}, strings.NewReader(""), &out, &errb)
	restore()
	want(t, clitest.Result{Code: code, Stdout: out.String(), Stderr: errb.String()}, 1, "",
		"error: login-account: "+dir+": Access is denied; sign it in from that account\n")
	for in, want := range map[int]string{0: "0", 1: "1", 255: "255", -1: "-1", 0xC000013A: "0xC000013A"} {
		if got := cli.ExitCodeText(in); got != want {
			t.Errorf("ExitCodeText(%d) = %q, want %q", in, got, want)
		}
	}
}

func mustName(t *testing.T, root string) string {
	t.Helper()
	name, err := config.InstanceName(root)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// jsonEqual compares one JSON object line with want, key order ignored.
func jsonEqual(got, want string) bool {
	var a, b map[string]string
	return json.Unmarshal([]byte(got), &a) == nil && json.Unmarshal([]byte(want), &b) == nil &&
		len(a) == len(b) && a["sh"] == b["sh"] && a["powershell"] == b["powershell"]
}
