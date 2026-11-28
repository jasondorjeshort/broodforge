// SPDX-License-Identifier: GPL-3.0-or-later

package config_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/git/gittest"
	"github.com/jasondorjeshort/broodforge/internal/setup"
	"github.com/jasondorjeshort/broodforge/internal/spawn/spawntest"
)

// The relay key never travels and warns while it is on (08-implementation-plan-credential-login.md,
// P51; 05-debug-interface-credentials.md, The relay key and Claude's terms).

// setRelay sets relay.loginByDirectMessage in root's instance file.
func setRelay(t *testing.T, root string, on bool) {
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

// relayValue is the relay key's raw value in root's instance file, "" when absent.
func relayValue(t *testing.T, root string) string {
	t.Helper()
	d, _, err := config.ReadDoc(config.InstancePath(root))
	if err != nil || d == nil {
		t.Fatalf("read the instance file: %v", err)
	}
	v, ok := d.Get("relay", "loginByDirectMessage")
	if !ok {
		return ""
	}
	return string(bytes.TrimSpace(v))
}

// relayEntry is the instance file's entry of an import.
func relayEntry(t *testing.T, wrote []config.Written) config.Written {
	t.Helper()
	for _, w := range wrote {
		if w.File == "config/instance.json" {
			return w
		}
	}
	t.Fatalf("no entry for the instance file: %v", wrote)
	return config.Written{}
}

const (
	relayOffHere   = "e.json: relay.loginByDirectMessage is on there and was not imported; it is off here until set by hand"
	relayHostStand = "e.json: relay.loginByDirectMessage is on there and was not imported; this host's own value stands"
)

// TestImportWritesTheRelayKeyOff: an export with the key true imported into an empty root writes
// false and its entry says it is off here; into a root whose file lacks the key, false is added;
// into one whose file has true, the file keeps it and the entry says this host's value stands; an
// export with the key false says nothing; and the same export through setup --from on the
// scripted Discord leaves false in the file setup writes and the warning on its output.
func TestImportWritesTheRelayKeyOff(t *testing.T) {
	src := setupRoot(t)
	setRelay(t, src, true)
	e, err := config.ParseExport(export(t, src))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("empty root", func(t *testing.T) {
		dst := filepath.ToSlash(t.TempDir())
		wrote, err := config.Import(dst, e, config.ImportOptions{InstanceName: "second"})
		if err != nil {
			t.Fatal(err)
		}
		w := relayEntry(t, wrote)
		if w.NotWritten || !w.RelayOn || w.HostRelayOn || w.RelayWarning("e.json") != relayOffHere {
			t.Errorf("entry %+v: %q", w, w.RelayWarning("e.json"))
		}
		if v := relayValue(t, dst); v != "false" {
			t.Errorf("the new file's key: %q", v)
		}
	})

	t.Run("file lacks the key", func(t *testing.T) {
		dst := filepath.ToSlash(t.TempDir())
		if err := os.MkdirAll(config.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.InstancePath(dst), []byte(`{"schemaVersion": 1, "instanceName": "second"}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wrote, err := config.Import(dst, e, config.ImportOptions{InstanceName: "second"})
		if err != nil {
			t.Fatal(err)
		}
		w := relayEntry(t, wrote)
		if w.NotWritten || !w.RelayOn || w.HostRelayOn || !strings.Contains(strings.Join(w.Keys, ","), "relay") ||
			w.RelayWarning("e.json") != relayOffHere {
			t.Errorf("entry %+v", w)
		}
		if v := relayValue(t, dst); v != "false" {
			t.Errorf("the added key: %q", v)
		}
	})

	t.Run("file has true", func(t *testing.T) {
		dst := filepath.ToSlash(t.TempDir())
		if _, err := config.Import(dst, e, config.ImportOptions{InstanceName: "second"}); err != nil {
			t.Fatal(err)
		}
		setRelay(t, dst, true)
		before, err := os.ReadFile(config.InstancePath(dst))
		if err != nil {
			t.Fatal(err)
		}
		wrote, err := config.Import(dst, e, config.ImportOptions{InstanceName: "second"})
		if err != nil {
			t.Fatal(err)
		}
		w := relayEntry(t, wrote)
		if !w.NotWritten || !w.RelayOn || !w.HostRelayOn || len(w.Ignored) != 0 || w.RelayWarning("e.json") != relayHostStand {
			t.Errorf("entry %+v: %q", w, w.RelayWarning("e.json"))
		}
		if after, _ := os.ReadFile(config.InstancePath(dst)); !bytes.Equal(before, after) {
			t.Error("the import changed a file whose key was set by hand")
		}
	})

	t.Run("export has false", func(t *testing.T) {
		off := setupRoot(t)
		eo, err := config.ParseExport(export(t, off))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.ToSlash(t.TempDir())
		wrote, err := config.Import(dst, eo, config.ImportOptions{InstanceName: "second"})
		if err != nil {
			t.Fatal(err)
		}
		if w := relayEntry(t, wrote); w.RelayOn || w.RelayWarning("e.json") != "" {
			t.Errorf("entry %+v", w)
		}
	})

	t.Run("setup --from", func(t *testing.T) {
		f := newSetupWorld(t)
		if out, errOut, err := f.run(f.first, ""); err != nil {
			t.Fatalf("the first setup: %v\n%s\n%s", err, out, errOut)
		}
		setRelay(t, f.first, true)
		c, err := config.Load(f.first, config.AnyCredential)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := config.Export(c)
		if err != nil {
			t.Fatal(err)
		}
		exportFile := filepath.ToSlash(filepath.Join(f.dir, "e.json"))
		if err := os.WriteFile(exportFile, doc, 0o600); err != nil {
			t.Fatal(err)
		}
		out, errOut, err := f.run(f.second, exportFile)
		if err != nil {
			t.Fatalf("setup --from: %v\n%s\n%s", err, out, errOut)
		}
		if v := relayValue(t, f.second); v != "false" {
			t.Errorf("the file setup --from left: %q", v)
		}
		want := "warning: " + exportFile + ": relay.loginByDirectMessage is on there and was not imported; it is off here until set by hand\n"
		if !strings.Contains(errOut, want) {
			t.Errorf("setup --from stderr lacks %q:\n%s", want, errOut)
		}
		if strings.Contains(out, "relay") {
			t.Errorf("the step lines name the relay:\n%s", out)
		}
	})
}

// TestRelayWarning: with the key on, every load warns of the terms, and of the gap on a
// same-account backend only; with it off, neither.
func TestRelayWarning(t *testing.T) {
	root := setupRoot(t)
	ipath := config.InstancePath(root)
	warnings := func() []string {
		t.Helper()
		c, err := config.Load(root, config.AnyCredential)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, w := range c.Warnings {
			if strings.HasPrefix(w.Message, "relay.") {
				out = append(out, w.String())
			}
		}
		return out
	}
	if got := warnings(); len(got) != 0 {
		t.Errorf("off: %q", got)
	}
	setRelay(t, root, true)
	terms := ipath + ": relay.loginByDirectMessage is on: members sign in through Discord, and the operator answers for Anthropic's terms (https://code.claude.com/docs/en/legal-and-compliance)"
	gap := ipath + ": relay.loginByDirectMessage is on with spawn.backend same-account: any session on this host can read every signed-in member's credential files"
	if got := warnings(); strings.Join(got, "\n") != terms+"\n"+gap {
		t.Errorf("on, same-account:\n%s", strings.Join(got, "\n"))
	}
	d, _, err := config.ReadDoc(ipath)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Set("", config.RawValue(config.BackendLinuxSudoBwrap), "spawn", "backend"); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteDoc(ipath, d); err != nil {
		t.Fatal(err)
	}
	if got := warnings(); strings.Join(got, "\n") != terms {
		t.Errorf("on, linux-sudo-bwrap:\n%s", strings.Join(got, "\n"))
	}
}

// setupWorld is two roots for setup against one scripted Discord, as internal/setup's TestFrom has
// them: a bare repository, this test binary as the stand-in engine (TestMain calls spawntest.Main),
// instance names no other run uses (pipe names are machine-wide).
type setupWorld struct {
	t             *testing.T
	dir           string
	first, second string
	names         map[string]string
	repo          string
	fake          *discord.FakeSetup
}

// The scripted Discord's world: the bot 5000's token, its application, a guild the bot joins
// through the invite.
const (
	fakeToken = "NTAwMA.abcd.abcdefghijklmnopqrstuvwxyz"
	fakeOwner = "6000"
)

func newSetupWorld(t *testing.T) *setupWorld {
	t.Helper()
	dir := t.TempDir()
	_, remote := gittest.Project(t, filepath.Join(dir, "src"), "demo")
	name := func() string {
		var b [6]byte
		if _, err := rand.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		return "t-" + hex.EncodeToString(b[:])
	}
	t.Setenv(spawntest.Env, "1")
	t.Setenv("BROODFORGE_KEY_FILE", "")
	first, second := filepath.ToSlash(filepath.Join(dir, "a", "root")), filepath.ToSlash(filepath.Join(dir, "b", "root"))
	perms := discord.PermissionBits | discord.PermManageRoles
	g := discord.FakeGuild{ID: "3000", Name: "Test", OwnerID: fakeOwner,
		Roles:    []discord.FakeRole{{ID: "3000", Name: "@everyone"}, {ID: "5001", Name: "Broodforge", Position: 2, Permissions: perms}},
		BotRoles: []string{"5001"}, DropManageRolesAfter: 1}
	fake := discord.NewFakeSetup(discord.FakeScript{Token: fakeToken,
		Application: discord.FakeApp{ID: "4000", BotID: "5000", OwnerID: fakeOwner}, Invite: &g, JoinAfter: 1})
	return &setupWorld{t: t, dir: dir, first: first, second: second, names: map[string]string{first: name(), second: name()},
		repo: remote, fake: fake}
}

// run sets root up with --yes, the token on stdin; from names an export for --from. It returns
// the step lines and stderr.
func (w *setupWorld) run(root, from string) (string, string, error) {
	w.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	o := setup.Options{Root: root, Instance: w.names[root], Repo: w.repo, Yes: true, Wait: time.Second}
	if from != "" {
		o.From, o.Repo = from, ""
	}
	env := setup.Env{
		Stdin: strings.NewReader(fakeToken + "\n"), Stdout: &out, Stderr: &errOut,
		LookupEnv: func(k string) (string, bool) {
			if k == "ProgramData" {
				return filepath.Join(w.dir, "programdata"), true
			}
			if k == "BROODFORGE_KEY_FILE" {
				return "", false
			}
			return os.LookupEnv(k)
		},
		LookPath: func(string) (string, error) { return filepath.ToSlash(exe), nil },
		// No pinned engine and a home of the test's own, so the engine search finds the stand-in
		// alone and never runs an engine on the host.
		PinnedEngine: func() string { return "" },
		Home:         func() (string, error) { return filepath.Join(w.dir, "home"), nil },
		Clock:        &steppedSleep{now: time.Unix(0, 0)},
		Install:      w.dir,
		TempDir:      func() string { return filepath.Join(w.dir, "no-temp") },
		Checks: func(context.Context, string) []setup.Echo {
			return []setup.Echo{{OK: true, Text: "config check  ok  1  0"}, {OK: true, Text: "spawn preflight  ok  backend  same-account"}}
		},
		Discord: w.fake.API,
	}
	err = setup.Run(context.Background(), o, env)
	return out.String(), errOut.String(), err
}

// steppedSleep advances by each Sleep, so a poll runs out at once.
type steppedSleep struct{ now time.Time }

func (c *steppedSleep) Now() time.Time        { return c.now }
func (c *steppedSleep) Sleep(d time.Duration) { c.now = c.now.Add(d) }
