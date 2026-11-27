// SPDX-License-Identifier: GPL-3.0-or-later

package credentials

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/audit"
)

// TestLoginCommands: the two bare forms of the sign-in, slash paths in both, sh quoting a word
// only when it needs it, PowerShell always in single quotes with a quote doubled and the
// variable removed at the end; no engine path is `claude`.
func TestLoginCommands(t *testing.T) {
	cases := []struct{ dir, engine, sh, ps string }{
		{filepath.FromSlash("C:/bf/harness/cred-1"), filepath.FromSlash("C:/bin/claude.exe"), // backslashes on Windows
			`CLAUDE_CONFIG_DIR=C:/bf/harness/cred-1 C:/bin/claude.exe auth login`,
			`$env:CLAUDE_CONFIG_DIR = 'C:/bf/harness/cred-1'; & 'C:/bin/claude.exe' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR`},
		{"C:/my bf/harness/cred-1", "C:/Program Files/claude.exe",
			`CLAUDE_CONFIG_DIR='C:/my bf/harness/cred-1' 'C:/Program Files/claude.exe' auth login`,
			`$env:CLAUDE_CONFIG_DIR = 'C:/my bf/harness/cred-1'; & 'C:/Program Files/claude.exe' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR`},
		{"/srv/it's/harness/cred-1", "/opt/it's/claude",
			`CLAUDE_CONFIG_DIR='/srv/it'\''s/harness/cred-1' '/opt/it'\''s/claude' auth login`,
			`$env:CLAUDE_CONFIG_DIR = '/srv/it''s/harness/cred-1'; & '/opt/it''s/claude' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR`},
		{"/r/harness/cred-1", "",
			`CLAUDE_CONFIG_DIR=/r/harness/cred-1 claude auth login`,
			`$env:CLAUDE_CONFIG_DIR = '/r/harness/cred-1'; & 'claude' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR`},
	}
	for _, c := range cases {
		sh, ps := LoginCommands(c.dir, c.engine)
		if sh != c.sh {
			t.Errorf("sh\n got %s\nwant %s", sh, c.sh)
		}
		if ps != c.ps {
			t.Errorf("powershell\n got %s\nwant %s", ps, c.ps)
		}
	}
}

// TestLoginDone: the subscription becomes usable and one credential-login row is written, no
// phase, actor host, details {"id","route":"host"}; a removed one, an API key and a bot token
// are refused and write nothing.
func TestLoginDone(t *testing.T) {
	svc, st, _ := newService(t)
	r, err := svc.Add(KindSubscription, "1001", "owner", nil)
	if err != nil {
		t.Fatal(err)
	}
	done, err := svc.LoginDone(r.ID)
	if err != nil || done.Status != StatusUsable {
		t.Fatalf("LoginDone: %+v %v", done, err)
	}
	if got, err := Show(st, r.ID); err != nil || got.Status != StatusUsable {
		t.Errorf("the record: %+v %v", got, err)
	}
	events, err := audit.Query(st, audit.Filter{Kinds: []audit.Kind{audit.KindCredentialLogin}})
	if err != nil || len(events) != 1 {
		t.Fatalf("credential-login rows: %+v %v", events, err)
	}
	e := events[0]
	var details map[string]string
	if err := json.Unmarshal(e.Details, &details); err != nil {
		t.Fatal(err)
	}
	if e.Phase != audit.PhaseNone || e.Actor != "host" || e.Registration != "1001" ||
		len(details) != 2 || details["id"] != r.ID || details["route"] != "host" {
		t.Errorf("credential-login row: %+v %s", e, e.Details)
	}

	api, err := svc.Add(KindAPIKey, "1001", "k", []byte("scratch"))
	if err != nil {
		t.Fatal(err)
	}
	bot, err := svc.AddInstance(KindBotToken, "bot", []byte("placeholder"))
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.Add(KindSubscription, "1001", "gone", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Remove(gone.ID); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{api.ID: CodeNotSubscription, bot.ID: CodeBadKind, gone.ID: CodeRemoved, "cred-nope": CodeUnknownCredential} {
		if _, err := svc.LoginDone(id); code(err) != want {
			t.Errorf("LoginDone(%s): %v, want %s", id, err, want)
		}
	}
	if events, err := audit.Query(st, audit.Filter{Kinds: []audit.Kind{audit.KindCredentialLogin}}); err != nil || len(events) != 1 {
		t.Errorf("a refused LoginDone wrote a row: %+v %v", events, err)
	}
}
