// SPDX-License-Identifier: GPL-3.0-or-later

package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/cli/clitest"
	"github.com/jasondorjeshort/broodforge/internal/config"
)

// The relay key on the bot (08-implementation-plan-credential-login.md, P51, first half): the
// warnings at config check, serve and config reload; status's relay line and key; credential
// show's login, null with no login in flight; the reload that switches it on and off.

// setRelayKey sets relay.loginByDirectMessage in the scratch root's own instance file.
func setRelayKey(t *testing.T, root string, on bool) {
	t.Helper()
	d, _, err := config.ReadDoc(config.InstancePath(root))
	if err != nil || d == nil {
		t.Fatalf("read the instance file: %v", err)
	}
	if err := d.Set("", config.RawValue(on), "relay", "loginByDirectMessage"); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteDoc(config.InstancePath(root), d); err != nil {
		t.Fatal(err)
	}
}

// relayWarnings are the two warning lines while the key is on with a same-account backend.
func relayWarnings(root string) string {
	ipath := config.InstancePath(root)
	return "warning: " + ipath + ": " + config.RelayTermsWarning + "\n" + "warning: " + ipath + ": " + config.RelayGapWarning + "\n"
}

// TestRelayStatus: with the key on, config check prints both warnings, serve prints them on
// stderr at its start, status has the relay line after the discord line and its --json key, and
// credential show's login is null from the bot and from the store file.
func TestRelayStatus(t *testing.T) {
	_, env := scratchEnv(t)
	root, _ := scratchNew(t, env)
	run := func(args ...string) clitest.Result {
		return clitest.Run(t, env, append([]string{"--root", root}, args...)...)
	}
	setRelayKey(t, root, true)
	want(t, run("config", "check"), 0, "ok  1  2\n"+relayWarnings(root), "")

	_, stderr, exit := startServeBuffers(t, env, root)
	r := run("status", "--wait", "10", "--expect", "ok")
	if r.Code != 0 || !strings.Contains(r.Stdout, "\ndiscord: dry-run connected\nrelay: login by direct message\nsessions: ") {
		t.Errorf("status: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	if r := run("--json", "status"); r.Code != 0 || !strings.Contains(r.Stdout, `"relay":{"loginByDirectMessage":true}`) {
		t.Errorf("status --json: %d %q", r.Code, r.Stdout)
	}
	if r := run("credential", "show", "cred-scratch", "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"login":null`) {
		t.Errorf("credential show --json from the bot: %d %q", r.Code, r.Stdout)
	}
	want(t, run("stop"), 0, "stopped  0\n", "")
	<-exit
	if !strings.Contains(stderr.String(), relayWarnings(root)) {
		t.Errorf("serve stderr %q lacks the relay warnings", stderr.String())
	}
	if r := run("credential", "show", "cred-scratch", "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"login":null`) {
		t.Errorf("credential show --json from the store file: %d %q", r.Code, r.Stdout)
	}
}

// TestConfigImportRelayWarning: an export of a root whose key is on, imported into an empty root,
// says on stderr that the key was not imported and is off here, and the file written says false.
func TestConfigImportRelayWarning(t *testing.T) {
	tmp, env := scratchEnv(t)
	root, _ := scratchNew(t, env)
	setRelayKey(t, root, true)
	file := filepath.ToSlash(filepath.Join(tmp, "e.json"))
	if r := clitest.Run(t, env, "--root", root, "config", "export", "--out", file); r.Code != 0 {
		t.Fatalf("config export: %d %q", r.Code, r.Stderr)
	}
	dst := filepath.ToSlash(filepath.Join(tmp, "imported"))
	if err := os.MkdirAll(dst, 0o750); err != nil {
		t.Fatal(err)
	}
	r := clitest.Run(t, env, "--root", dst, "config", "import", file)
	wantErr := "warning: " + file + ": relay.loginByDirectMessage is on there and was not imported; it is off here until set by hand\n"
	if r.Code != 0 || r.Stderr != wantErr || !strings.Contains(r.Stdout, "written  "+dst+"/config/instance.json\n") {
		t.Errorf("config import: %d\nstdout %q\nstderr %q, want %q", r.Code, r.Stdout, r.Stderr, wantErr)
	}
	d, _, err := config.ReadDoc(config.InstancePath(dst))
	if err != nil || d == nil {
		t.Fatalf("the imported instance file: %v", err)
	}
	if v, ok := d.Get("relay", "loginByDirectMessage"); !ok || strings.TrimSpace(string(v)) != "false" {
		t.Errorf("the imported key: %q %v", v, ok)
	}
}

// TestRelayReloadCancelsInFlight: with the key on and the login stand-in as engine.path, a login
// started by `discord inject command "/credential login id:<id>"` is waiting for its code; a reload
// that sets the key false prints `reloaded  relay` and ends it: the rows attempted then failed
// relay-off, the direct message's last post relay-off, the credential still needs-login, no login
// in flight. The same command then answers the host route and starts nothing. Neither the link nor
// a code is in any output, the audit rows or the outbox.
func TestRelayReloadCancelsInFlight(t *testing.T) {
	_, env := scratchEnv(t)
	root, _ := scratchNew(t, env)
	run := func(args ...string) clitest.Result {
		return clitest.Run(t, env, append([]string{"--root", root}, args...)...)
	}
	d, _, err := config.ReadDoc(config.InstancePath(root))
	if err != nil || d == nil {
		t.Fatalf("read the instance file: %v", err)
	}
	if err := d.Set("", config.RawValue(loginStandin(t)), "engine", "path"); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteDoc(config.InstancePath(root), d); err != nil {
		t.Fatal(err)
	}
	setRelayKey(t, root, true)
	_, exit := startServe(t, env, root)
	var outs []string
	keep := func(r clitest.Result) clitest.Result { outs = append(outs, r.Stdout, r.Stderr); return r }
	if r := keep(run("status", "--wait", "10", "--expect", "ok")); r.Code != 0 {
		t.Fatalf("status: %d %q", r.Code, r.Stderr)
	}
	if r := keep(run("register", "1001", "--name", "Ada Example", "--email", "ada@example.com")); r.Code != 0 {
		t.Fatalf("register: %d %q", r.Code, r.Stderr)
	}
	r := keep(run("credential", "add", "--kind", "subscription", "--user", "1001", "--label", "s"))
	id := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || !strings.HasPrefix(id, "cred-") {
		t.Fatalf("credential add: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	inject := []string{"discord", "inject", "command", "--channel", "100", "--user", "1001", "--roles", "10", "/credential login id:" + id}
	want(t, keep(run(inject...)), 0, "ephemeral  Check your direct messages from Broodforge.\n", "")
	if r := keep(run("credential", "show", id, "--json")); !strings.Contains(r.Stdout, `"login":{"state":"waiting-code","user":"1001"`) {
		t.Errorf("the login in flight: %q", r.Stdout)
	}

	setRelayKey(t, root, false)
	want(t, keep(run("config", "reload")), 0, "reloaded  relay\n", "")
	r = keep(run("--json", "audit", "--kind", "credential-login"))
	var rows []string
	for _, l := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		var e struct {
			Phase   *string
			Actor   string
			Details map[string]string
		}
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatalf("audit line %q: %v", l, err)
		}
		phase := ""
		if e.Phase != nil {
			phase = *e.Phase
		}
		rows = append(rows, strings.TrimSpace(phase+" "+e.Actor+" "+e.Details["route"]+" "+e.Details["reason"]))
	}
	if strings.Join(rows, "; ") != "attempted 1001 relay; failed 1001 relay relay-off" {
		t.Errorf("credential-login rows: %q", rows)
	}
	r = keep(run("session", "outbox", "-", "--channel", "dm:1001"))
	if lines := strings.Split(strings.TrimSpace(r.Stdout), "\n"); len(lines) != 2 ||
		!strings.HasSuffix(lines[0], "  relay-link") || !strings.Contains(lines[0], "  create  ") ||
		!strings.HasSuffix(lines[1], "  relay-off") || !strings.Contains(lines[1], "  edit  ") {
		t.Errorf("the direct message's posts:\n%s", r.Stdout)
	}
	keep(run("--json", "session", "outbox", "-", "--channel", "dm:1001"))
	if r := keep(run("credential", "show", id, "--json")); !strings.Contains(r.Stdout, `"status":"needs-login"`) || !strings.Contains(r.Stdout, `"login":null`) {
		t.Errorf("after relay-off: %q", r.Stdout)
	}
	// Off: the host route (a member's form: no --owner here), nothing started.
	if r := keep(run(inject...)); r.Code != 0 || r.Stdout != "ephemeral  The owner signs "+id+" in on the host and sends you a link; reply with the code.\n" {
		t.Errorf("the command with the key off: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	if r := keep(run("--json", "audit", "--kind", "credential-login")); strings.Count(strings.TrimSpace(r.Stdout), "\n") != 1 {
		t.Errorf("the key off wrote a credential-login row:\n%s", r.Stdout)
	}
	keep(run("--json", "audit"))
	want(t, run("stop"), 0, "stopped  0\n", "")
	<-exit
	for _, o := range outs {
		for _, bad := range []string{"example.invalid", "code_challenge", "good-code", "Invalid code"} {
			if strings.Contains(o, bad) {
				t.Errorf("an output holds %q", bad)
			}
		}
	}
}

// TestRelayReload: a reload that turns the key on prints `reloaded  relay` and the warnings and
// writes configuration-changed with changed relay, and status gains the line; one that turns it
// off prints `reloaded  relay` alone and the line is gone. (The login in flight that the second
// cancels, relay-off, is TestRelayReloadCancelsInFlight's.)
func TestRelayReload(t *testing.T) {
	_, env := scratchEnv(t)
	root, _ := scratchNew(t, env)
	run := func(args ...string) clitest.Result {
		return clitest.Run(t, env, append([]string{"--root", root}, args...)...)
	}
	_, exit := startServe(t, env, root)
	if r := run("status", "--wait", "10", "--expect", "ok"); r.Code != 0 || strings.Contains(r.Stdout, "relay:") {
		t.Fatalf("status: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	if r := run("--json", "status"); !strings.Contains(r.Stdout, `"relay":{"loginByDirectMessage":false}`) {
		t.Errorf("status --json off: %q", r.Stdout)
	}

	setRelayKey(t, root, true)
	want(t, run("config", "reload"), 0, "reloaded  relay\n"+relayWarnings(root), "")
	r := run("--json", "audit", "--kind", "configuration-changed")
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var last struct{ Details map[string]string }
	if r.Code != 0 || json.Unmarshal([]byte(lines[len(lines)-1]), &last) != nil || last.Details["changed"] != "relay" {
		t.Errorf("configuration-changed: %d %q", r.Code, r.Stdout)
	}
	if r := run("status"); !strings.Contains(r.Stdout, "\nrelay: login by direct message\n") {
		t.Errorf("status after on: %q", r.Stdout)
	}

	setRelayKey(t, root, false)
	want(t, run("config", "reload"), 0, "reloaded  relay\n", "")
	if r := run("status"); strings.Contains(r.Stdout, "relay:") {
		t.Errorf("status after off: %q", r.Stdout)
	}
	want(t, run("stop"), 0, "stopped  0\n", "")
	<-exit
}
