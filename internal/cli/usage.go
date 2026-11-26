// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/backup"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// usageCmd is `broodforge usage [--session <id> | --user <id> | --credential <id> | --channel
// <id> | --project <id>] [--since <time>] [--by model|turn]` (05-debug-interface.md, Usage and
// audit queries). By model: one line per model, `<model>  <turns>  <input>  <output>  <cache
// read>  <cache write>  <interrupted turns>`, then the same columns for every model as the
// `total` line, printed even when there is no usage; with --credential the total is followed by
// `meter  <five-hour utilization>  <seven-day utilization>  <status>  <seen at>`, or `meter  -`
// before any rate-limit event (--json: {"meter": credential show's meter}). By turn: `<session>
// <turn>  <model>  <input>  <output>  <cache read>  <cache write>  <interrupted>  <time>`, cut at
// --limit; --json
// adds the raw reports. A read command: the bot answers when it runs, the store file otherwise.
var usageCmd = Command{
	Name:  "usage",
	Class: ClassRead,
	List:  true,
	Flags: []Flag{
		{Name: "session", Kind: FlagString, Value: "<id>", Usage: "one session's usage"},
		{Name: "user", Kind: FlagString, Value: "<id>", Usage: "the requester's usage"},
		{Name: "credential", Kind: FlagString, Value: "<id>", Usage: "the payer's usage"},
		{Name: "channel", Kind: FlagString, Value: "<id>", Usage: "one channel's usage"},
		{Name: "project", Kind: FlagString, Value: "<id>", Usage: "one project's usage"},
		{Name: "since", Kind: FlagString, Value: "<time>", Usage: "rows recorded at or after this RFC 3339 time"},
		{Name: "by", Kind: FlagString, Default: "model", Value: "model|turn", Usage: "one line per model or per turn"},
	},
	Columns: usageModelColumns,
	Local:   runUsage,
}

func init() { commands = append(commands, &usageCmd) }

var (
	usageModelColumns = []string{"model", "turns", "input", "output", "cacheRead", "cacheWrite", "interruptedTurns"}
	usageTurnColumns  = []string{"session", "turn", "model", "input", "output", "cacheRead", "cacheWrite", "interrupted", "time"}
)

func runUsage(_ context.Context, env *Env) error {
	f := store.UsageFilter{Session: env.String("session"), User: env.String("user"),
		Credential: env.String("credential"), Channel: env.String("channel"), Project: env.String("project")}
	set := 0
	for _, v := range []string{f.Session, f.User, f.Credential, f.Channel, f.Project} {
		if v != "" {
			set++
		}
	}
	if set > 1 {
		return &usageError{"usage: give at most one of --session, --user, --credential, --channel, --project"}
	}
	if s := env.String("since"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return &usageError{"usage: --since " + s + ": want an RFC 3339 time such as 2026-10-16T00:00:00Z"}
		}
		f.Since = store.FormatTime(t)
	}
	by := env.String("by")
	if by != "model" && by != "turn" {
		return &usageError{"usage: --by " + by + ": want model or turn"}
	}
	r, err := openStore(env)
	if err != nil {
		return err
	}
	defer r.Close()

	if by == "turn" {
		rows, err := store.UsageByTurn(r, f)
		if err != nil {
			return err
		}
		out, err := encode(rows)
		if err != nil {
			return err
		}
		return env.Out.Result(out, usageTurnColumns)
	}
	rows, total, err := store.UsageByModel(r, f)
	if err != nil {
		return err
	}
	for _, row := range append(rows, total) {
		line, err := encode(row)
		if err != nil {
			return err
		}
		if err := env.Out.Record(line, usageModelColumns); err != nil {
			return err
		}
	}
	if f.Credential == "" {
		return nil
	}
	m, err := store.Meter(r, f.Credential)
	if err != nil {
		return localError(err)
	}
	line, err := meterLine(toMeter(m), env.JSON)
	if err != nil {
		return err
	}
	return env.Out.Record(line, nil)
}

// meterLine is usage --credential's last line: {"meter": ...} under --json, otherwise the text
// line as one string column. A window the event did not carry prints `-` in its column.
func meterLine(m *meterRecord, jsonMode bool) (json.RawMessage, error) {
	if jsonMode {
		return encode(usageMeter{m})
	}
	text := "meter  -"
	if m != nil {
		text = strings.Join([]string{"meter", utilizationText(m.FiveHour), utilizationText(m.SevenDay),
			orDash(m.Status), orDash(m.SeenAt)}, "  ")
	}
	return json.Marshal(text)
}

// utilizationText is a meter window's utilization column, `-` when the window is absent.
func utilizationText(w *meterWindow) string {
	if w == nil {
		return "-"
	}
	return strconv.FormatFloat(w.Utilization, 'f', -1, 64)
}

// usageMeter is usage --credential --json's meter line.
type usageMeter struct {
	Meter *meterRecord `json:"meter"`
}

// openStore opens the instance's store read-only for a command running without the bot.
func openStore(env *Env) (*store.Reader, error) {
	r, err := store.OpenReadOnly(env.Root)
	if err != nil {
		return nil, localError(err)
	}
	return r, nil
}

// localError turns a store, audit or backup refusal into the CLI's error line; those packages
// do not import control.
func localError(err error) error {
	var se *store.Error
	if errors.As(err, &se) {
		return control.NewError(se.Code, se.Message)
	}
	return err
}

// needsBot is the refusal of a local form that needs the bot (reconcile without --report-only,
// audit --follow): the bot's starting answer while it starts, else not-running.
func needsBot(env *Env) error {
	if env.prior != nil && env.prior.Code == control.CodeStarting {
		return env.prior
	}
	return notRunning(env)
}

// notRunning is the write refusal for a command whose form needs the bot.
func notRunning(env *Env) error {
	addr, err := socketAddress(env.Root)
	if err != nil {
		return err
	}
	return control.NewError(control.CodeNotRunning, "no bot at "+addr)
}

// encode is json.Marshal without HTML escaping, so paths and details print as stored.
func encode[T []store.TurnUsage | store.UsageTotal | []store.Finding | backup.SnapshotResult |
	backup.VerifyResult | backup.TableRows | auditText | verifyLine | backup.RehearseResult | store.Scratch |
	scratchLine | usageMeter](v T) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

// auditExport is what a snapshot writes as backup/audit.jsonl.
var auditExport backup.Exporter = audit.Export
