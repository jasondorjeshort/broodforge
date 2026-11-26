// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// listToken is a value of a bot token's shape; no test sends it anywhere (listFn stands in for
// Discord).
const listToken = "NTAwMA.Gabcde.abcdefghijklmnopqrstuvwxyz0123"

// listScratch is an in-process scratch root holding one bot-token credential, listToken; it
// returns the root and the credential's id. listFn is restored when the test ends.
func listScratch(t *testing.T) (root, id string) {
	t.Helper()
	root, _ = inProcessScratch(t)
	sc, err := config.Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	keyPath, err := credentials.KeyPath(root, sc.Instance.InstanceName, config.ScratchKeyFile, os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Create(root)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := credentials.NewService(st, audit.NewWriter(nil), credentials.Config{Root: root, KeyFile: keyPath})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := svc.AddInstance(credentials.KindBotToken, "bot", []byte(listToken))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	old := listFn
	t.Cleanup(func() { listFn = old })
	return root, rec.ID
}

// runList runs `discord list` in process with args after --root.
func runList(root string, args ...string) (code int, stdout, stderr string) {
	var out, errb strings.Builder
	code = Run(append([]string{"--root", root, "discord", "list"}, args...), strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

// TestDiscordListMasksTheToken: an error whose text carries the token, from a failed call or
// from a refusal of discord.List, prints with the token's literal replaced by discord.Masked.
func TestDiscordListMasksTheToken(t *testing.T) {
	root, id := listScratch(t)
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("Get \"https://discord.com/api/v10/users/@me/guilds?t=%s\": dial tcp: refused", listToken),
			"error: start-discord: Get \"https://discord.com/api/v10/users/@me/guilds?t=" + discord.Masked + "\": dial tcp: refused\n"},
		{&discord.ListError{Code: discord.CodeUnauthorized, Message: "Discord refused " + listToken},
			"error: discord-unauthorized: Discord refused " + discord.Masked + "\n"},
		{&discord.ListError{Code: discord.CodeNoGuild, Message: "42: the bot is not in that guild, or it does not exist"},
			"error: discord-no-guild: 42: the bot is not in that guild, or it does not exist\n"},
	} {
		got := ""
		listFn = func(_ context.Context, tok, _ string) (discord.ListResult, error) {
			got = tok
			return discord.ListResult{}, c.err
		}
		code, out, errb := runList(root, "--credential", id)
		if got != listToken {
			t.Errorf("listFn was not given the stored token")
		}
		if code != ExitFailure || out != "" || errb != c.want {
			t.Errorf("exit %d stdout %q\nstderr %q\nwant   %q", code, out, errb, c.want)
		}
		if strings.Contains(out+errb, listToken) {
			t.Error("the token's literal was printed")
		}
	}
	// --expect matches a refusal's code and exits 0, printing nothing.
	listFn = func(context.Context, string, string) (discord.ListResult, error) {
		return discord.ListResult{}, &discord.ListError{Code: discord.CodeUnauthorized, Message: "x"}
	}
	if code, out, errb := runList(root, "--credential", id, "--expect", discord.CodeUnauthorized); code != 0 || out != "" || errb != "" {
		t.Errorf("--expect discord-unauthorized: exit %d %q %q", code, out, errb)
	}
}

// TestDiscordListToken: the token is --credential's, else discord.botCredentialId's, found by
// the function `discord check` uses; with neither, start-discord as check gives it. The store
// file is read without the writer's sweep, so a temp file beside it survives (P41).
func TestDiscordListToken(t *testing.T) {
	root, id := listScratch(t)
	var guilds []string
	listFn = func(_ context.Context, tok, guild string) (discord.ListResult, error) {
		if tok != listToken {
			t.Errorf("listFn got another token")
		}
		guilds = append(guilds, guild)
		return discord.ListResult{Bot: discord.ListBot{Kind: discord.ListKindBot, ID: "5000", Name: "b", ApplicationID: "4000", ApplicationName: "a"},
			Guilds: []discord.ListGuild{{Kind: discord.ListKindGuild, ID: "3000", Name: "Test"}}}, nil
	}
	const noID = "error: start-discord: discord.botCredentialId is not set; add the token with credential add --instance --kind bot-token\n"
	if code, out, errb := runList(root); code != ExitFailure || out != "" || errb != noID {
		t.Errorf("no credential id: exit %d %q %q", code, out, errb)
	}
	if code, out, errb := runList(root, "--expect", "start-discord"); code != 0 || out != "" || errb != "" {
		t.Errorf("--expect start-discord: exit %d %q %q", code, out, errb)
	}
	if code, _, errb := runList(root, "--credential", "nope"); code != ExitFailure || !strings.HasPrefix(errb, "error: start-discord: ") {
		t.Errorf("an unknown credential: exit %d %q", code, errb)
	}

	planted := filepath.Join(root, "credentials", ".store-planted.json")
	if err := os.WriteFile(planted, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errb := runList(root, "--credential", id, "--expect", "bot"); code != 0 || out != "bot  5000  b  4000  a  message-content:off\nguild  3000  Test\n" || errb != "" {
		t.Errorf("--credential: exit %d %q %q", code, out, errb)
	}
	if _, err := os.Stat(planted); err != nil {
		t.Errorf("the reader swept a temp file beside the store: %v", err)
	}

	// discord.botCredentialId names it when --credential is absent.
	path := filepath.Join(root, "config", "instance.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var inst map[string]json.RawMessage
	if err := json.Unmarshal(b, &inst); err != nil {
		t.Fatal(err)
	}
	inst["discord"] = json.RawMessage(`{"mode":"dry-run","botCredentialId":"` + id + `"}`)
	if b, err = json.Marshal(inst); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errb := runList(root, "--guild", "3000", "--kind", "guild", "--json"); code != 0 || out != `{"kind":"guild","id":"3000","name":"Test"}`+"\n" || errb != "" {
		t.Errorf("botCredentialId: exit %d %q %q", code, out, errb)
	}
	if strings.Join(guilds, ",") != ",3000" {
		t.Errorf("guilds asked: %q", guilds)
	}
}

// TestDiscordListUsage: an unknown --kind, or a --guild that is not decimal digits or overflows
// an id, is a usage error, exit 2, before anything is read; --expect does not compare it.
func TestDiscordListUsage(t *testing.T) {
	root, _ := listScratch(t)
	listFn = func(context.Context, string, string) (discord.ListResult, error) {
		t.Error("listFn called on a usage error")
		return discord.ListResult{}, nil
	}
	for _, args := range [][]string{
		{"--kind", "nope"},
		{"--kind", "bot,nope"},
		{"--guild", "abc"},
		{"--guild", "-1"},
		{"--guild", "99999999999999999999999"},
		{"--kind", "nope", "--expect", "usage"},
	} {
		if code, out, errb := runList(root, args...); code != ExitUsage || out != "" || !strings.HasPrefix(errb, "error: usage: discord list: ") {
			t.Errorf("%v: exit %d %q %q", args, code, out, errb)
		}
	}
}
