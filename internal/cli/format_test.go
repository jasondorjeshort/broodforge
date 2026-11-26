// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/discord"
)

func rows(n int) json.RawMessage {
	var parts []string
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf(`{"id":"s%04d","n":%d}`, i, i))
	}
	return json.RawMessage("[" + strings.Join(parts, ",") + "]")
}

func TestListLimit(t *testing.T) {
	for _, tc := range []struct {
		limit, want int
	}{{0, DefaultLimit}, {5, 5}, {-1, 25}} {
		var b bytes.Buffer
		p := NewPrinter(&b, false, tc.limit)
		if err := p.Result(rows(25), []string{"id", "n"}); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
		if len(lines) != tc.want || lines[0] != "s0001  1" || p.Token() != "s0001" {
			t.Errorf("limit %d: %d lines, first %q, token %q", tc.limit, len(lines), lines[0], p.Token())
		}
	}
}

func TestJSONModeIsJSONL(t *testing.T) {
	var b bytes.Buffer
	p := NewPrinter(&b, true, 0)
	if err := p.Result(json.RawMessage(`[ {"id": "a"}, {"id": "b"} ]`), []string{"id"}); err != nil {
		t.Fatal(err)
	}
	if b.String() != "{\"id\":\"a\"}\n{\"id\":\"b\"}\n" || p.Token() != "a" {
		t.Errorf("got %q token %q", b.String(), p.Token())
	}
}

func TestTextValues(t *testing.T) {
	var b bytes.Buffer
	p := NewPrinter(&b, false, 0)
	rec := json.RawMessage(`{"s":"a\nb\\c","e":"","z":null,"o":{"k": [1, 2]},"t":true,"f":1.5}`)
	if err := p.Record(rec, []string{"s", "e", "z", "missing", "o", "t", "f"}); err != nil {
		t.Fatal(err)
	}
	want := `a\nb\\c  ""  -  -  {"k":[1,2]}  true  1.5` + "\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
	b.Reset()
	if err := p.Result(json.RawMessage(`"scalar"`), []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Result(json.RawMessage(`null`), []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Record(json.RawMessage(`{"a":1}`), nil); err != nil {
		t.Fatal(err)
	}
	if b.String() != "scalar\n{\"a\":1}\n" {
		t.Errorf("got %q", b.String())
	}
}

func TestFormatTime(t *testing.T) {
	at := time.Date(2026, 10, 16, 12, 30, 5, 999, time.FixedZone("x", 2*3600))
	if got := FormatTime(at); got != "2026-10-16T10:30:05Z" {
		t.Errorf("FormatTime = %s", got)
	}
}

// TestDiscordListPrinting: `discord list`'s rows as text and as JSON, --kind filtering before
// the limit, and the outcome token `bot` whatever is printed.
func TestDiscordListPrinting(t *testing.T) {
	parent, name, venue := "900", "sessions", "pc:s0001"
	res := discord.ListResult{
		Bot:        discord.ListBot{Kind: "bot", ID: "5000", Name: "forge-bot", ApplicationID: "4000", ApplicationName: "Forge <App>", MessageContent: true},
		Guilds:     []discord.ListGuild{{Kind: "guild", ID: "3000", Name: "Test"}},
		Categories: []discord.ListCategory{{Kind: "category", ID: "900", Name: "sessions", Position: 2, Sessions: "perms:ok"}},
		Channels: []discord.ListChannel{
			{Kind: "channel", ID: "100", Name: "lobby", Project: "perms:ok", Notice: "perms:ok"},
			{Kind: "channel", ID: "201", Name: "s0001-ada", Parent: &parent, ParentName: &name, Position: 1, Project: "missing:view", Notice: "missing:view", Venue: &venue},
		},
		Roles: []discord.ListRole{{Kind: "role", ID: "3000", Name: "@everyone", Use: "everyone"}},
	}
	show := func(res discord.ListResult, jsonMode bool, limit int, kinds ...string) (string, string) {
		var b bytes.Buffer
		p := NewPrinter(&b, jsonMode, limit)
		keep := map[string]bool{}
		for _, k := range kinds {
			keep[k] = true
		}
		if err := printListing(p, res, jsonMode, keep); err != nil {
			t.Fatal(err)
		}
		return b.String(), p.Token()
	}
	text, token := show(res, false, 0)
	want := "bot  5000  forge-bot  4000  Forge <App>  message-content:on\n" +
		"guild  3000  Test\n" +
		"category  900  sessions  perms:ok\n" +
		"channel  100  lobby  -  perms:ok  perms:ok  -\n" +
		"channel  201  s0001-ada  900  missing:view  missing:view  pc:s0001\n" +
		"role  3000  @everyone  everyone\n"
	if text != want || token != "bot" {
		t.Errorf("text (token %s)\n got %s\nwant %s", token, text, want)
	}
	// --kind channel --limit 2: the bot row is filtered out before the limit counts.
	text, token = show(res, true, 2, "channel")
	want = `{"kind":"channel","id":"100","name":"lobby","parent":null,"parentName":null,"position":0,"project":"perms:ok","notice":"perms:ok","venue":null}` + "\n" +
		`{"kind":"channel","id":"201","name":"s0001-ada","parent":"900","parentName":"sessions","position":1,"project":"missing:view","notice":"missing:view","venue":"pc:s0001"}` + "\n"
	if text != want || token != "bot" {
		t.Errorf("--json --kind channel --limit 2 (token %s)\n got %s\nwant %s", token, text, want)
	}
	if text, _ = show(res, true, 1, "bot"); text != `{"kind":"bot","id":"5000","name":"forge-bot","applicationId":"4000","applicationName":"Forge <App>","messageContent":true}`+"\n" {
		t.Errorf("--json bot row: %s", text)
	}
	// The limit counts the bot row; --all (negative) prints every row.
	if text, _ = show(res, false, 3); strings.Count(text, "\n") != 3 {
		t.Errorf("--limit 3 printed:\n%s", text)
	}
	if text, _ = show(res, false, -1); strings.Count(text, "\n") != 6 {
		t.Errorf("--all printed:\n%s", text)
	}
	// A bot in no guild: its row alone, message-content off.
	alone := discord.ListResult{Bot: discord.ListBot{Kind: "bot", ID: "5000", Name: "b", ApplicationID: "4000", ApplicationName: "a"}}
	if text, token = show(alone, false, 0); text != "bot  5000  b  4000  a  message-content:off\n" || token != "bot" {
		t.Errorf("no guild: %q %s", text, token)
	}
}
