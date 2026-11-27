// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The credential commands (05-debug-interface-credentials.md, Credentials). init is (file); list
// and show are reads, answered by the bot or, without one, from the store file; add and remove
// are writes the bot serves (CredentialHandlers); login is a local command whose calls go to the
// bot (The host sign-in), since only the bot writes a credential's status. No command prints a
// stored value: init prints the new key once, and nothing else prints the key or any value.

// credentialInit is `broodforge credential init (file)`: writes the key file the instance
// names (BROODFORGE_KEY_FILE overrides it except on a scratch root) and prints `<key hex>
// <key file>`, the one time the key is printed. An existing file is key-exists, nothing written.
var credentialInit = Command{
	Name:    "credential init",
	Class:   ClassFile,
	Columns: initColumns,
	Local:   runCredentialInit,
}

// credentialAdd is `broodforge credential add --kind api-key|subscription --user <user id>
// --label <text>`, or `--instance --kind bot-token --label <text>` for the instance's own
// (user_id null): an API key's or a bot token's value is read from stdin, never an argument;
// prints the new id.
var credentialAdd = Command{
	Name:  "credential add",
	Class: ClassWrite,
	Flags: []Flag{
		{Name: "kind", Kind: FlagString, Value: "api-key|subscription|bot-token", Usage: "the credential kind"},
		{Name: "user", Kind: FlagString, Value: "<user id>", Usage: "the registered user it belongs to"},
		{Name: "instance", Kind: FlagBool, Usage: "the instance's own credential (the bot token), no user; exclusive with --user"},
		{Name: "label", Kind: FlagString, Value: "<text>", Usage: "a label for lists"},
	},
	Columns: []string{"id"},
}

// credentialList is `broodforge credential list [--user <id>]`: `<id>  <kind>  <user id>
// <label>  <status>  <last used or ->`.
var credentialList = Command{
	Name:  "credential list",
	Class: ClassRead,
	List:  true,
	Flags: []Flag{
		{Name: "user", Kind: FlagString, Value: "<id>", Usage: "one user's credentials"},
	},
	Columns: recordColumns,
	Local:   runCredentialList,
}

// credentialShow is `broodforge credential show <id>`: the list line; --json the whole record,
// which holds no store value, and its meter (null before any rate-limit event).
var credentialShow = Command{
	Name:    "credential show",
	Class:   ClassRead,
	Flags:   []Flag{{Name: "id", Kind: FlagString, Value: "<id>"}},
	Columns: recordColumns,
	Local:   runCredentialShow,
}

// credentialRemove is `broodforge credential remove <id>`: marks it removed and deletes its
// value; prints the list line.
var credentialRemove = Command{
	Name:    "credential remove",
	Class:   ClassWrite,
	Flags:   []Flag{{Name: "id", Kind: FlagString, Value: "<id>"}},
	Columns: recordColumns,
}

// credentialLogin is `broodforge credential login <id> [--done|--print]`
// (05-debug-interface-credentials.md, The host sign-in): runs the engine's own sign-in for the
// subscription's config directory in the caller's terminal, then has the bot record it usable
// and prints the list line; --done records it usable without running anything; --print runs
// nothing and prints the two bare forms, `sh  <command>` and `powershell  <command>`. The host
// has no command that starts a relayed login (ADR 0022, Amendments from the login relay's build,
// Who): a member starts their own from Discord.
var credentialLogin = Command{
	Name:  "credential login",
	Class: ClassFile,
	Flags: []Flag{
		{Name: "done", Kind: FlagBool, Usage: "the user has signed in some other way: record the credential usable"},
		{Name: "print", Kind: FlagBool, Usage: "run nothing; print the sh and PowerShell forms of the sign-in"},
		{Name: "id", Kind: FlagString, Value: "<id>"},
	},
	Columns: recordColumns,
	Local:   runCredentialLogin,
}

func init() {
	commands = append(commands, &credentialInit, &credentialAdd, &credentialList, &credentialShow,
		&credentialRemove, &credentialLogin)
	positionals[&credentialShow] = []string{"id"}
	positionals[&credentialRemove] = []string{"id"}
	positionals[&credentialLogin] = []string{"id"}
	extraArgs[&credentialAdd] = readCredentialValue
}

var initColumns = []string{"key", "keyFile"}

var recordColumns = []string{"id", "kind", "user", "label", "status", "lastUsedAt"}

// credentialRecord is a credential's one JSON form.
type credentialRecord struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Provider   string  `json:"provider"`
	User       *string `json:"user"`
	Label      string  `json:"label"`
	Status     string  `json:"status"`
	AddedAt    string  `json:"addedAt"`
	LastUsedAt *string `json:"lastUsedAt"`
	StoreRef   string  `json:"storeRef"`
}

func toRecord(r credentials.Record) credentialRecord {
	opt := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	return credentialRecord{ID: r.ID, Kind: r.Kind, Provider: r.Provider, User: opt(r.User), Label: r.Label,
		Status: r.Status, AddedAt: r.AddedAt, LastUsedAt: opt(r.LastUsedAt), StoreRef: r.StoreRef}
}

// credentialShowRecord is credential show's JSON form: the record, its meter and the relayed
// login in flight for it (05-debug-interface-credentials.md, Credentials; The login relay,
// Observe), null from the store file, which has no relay.
type credentialShowRecord struct {
	credentialRecord
	Meter *meterRecord      `json:"meter"`
	Login *relayLoginRecord `json:"login"`
}

// relayLoginRecord is a relayed login in flight as the bot's relay holds it.
type relayLoginRecord struct {
	State     string `json:"state"`
	User      string `json:"user"`
	StartedAt string `json:"startedAt"`
	ExpiresAt string `json:"expiresAt"`
}

// toLogin is the relay's state of a login's JSON form; nil stays nil.
func toLogin(s *credentials.LoginState) *relayLoginRecord {
	if s == nil {
		return nil
	}
	return &relayLoginRecord{State: s.State, User: s.User, StartedAt: store.FormatTime(s.StartedAt), ExpiresAt: store.FormatTime(s.ExpiresAt)}
}

// meterRecord is a credential's meter as credential show and usage --credential print it: the
// latest rate-limit event of a turn it paid for (ADR 0021's credential_meter). A window the
// event did not carry is null (ADR 0021, Amendments 2026-11-07).
type meterRecord struct {
	Status         string       `json:"status"`
	RateLimitType  string       `json:"rateLimitType"`
	FiveHour       *meterWindow `json:"fiveHour"`
	SevenDay       *meterWindow `json:"sevenDay"`
	OverageStatus  string       `json:"overageStatus"`
	IsUsingOverage bool         `json:"isUsingOverage"`
	SeenAt         string       `json:"seenAt"`
	Session        string       `json:"session"`
}

type meterWindow struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    int64   `json:"resetsAt"`
}

// toMeter is a store meter row's JSON form; nil stays nil.
func toMeter(m *store.MeterRow) *meterRecord {
	if m == nil {
		return nil
	}
	return &meterRecord{Status: m.Status, RateLimitType: m.RateLimitType,
		FiveHour:      toWindow(m.HasFiveHour, m.FiveHourUtilization, m.FiveHourResetsAt),
		SevenDay:      toWindow(m.HasSevenDay, m.SevenDayUtilization, m.SevenDayResetsAt),
		OverageStatus: m.OverageStatus, IsUsingOverage: m.IsUsingOverage, SeenAt: m.SeenAt, Session: m.Session}
}

// toWindow is one meter window's JSON form, nil when the event did not carry it.
func toWindow(has bool, utilization float64, resetsAt int64) *meterWindow {
	if !has {
		return nil
	}
	return &meterWindow{utilization, resetsAt}
}

type initResult struct {
	Key     string `json:"key"`
	KeyFile string `json:"keyFile"`
}

// loginCommandsResult is credential login --print's --json form.
type loginCommandsResult struct {
	Sh         string `json:"sh"`
	PowerShell string `json:"powershell"`
}

// readCredentialValue reads an API key from stdin for the request (never a flag); one trailing
// newline is dropped, so `echo` and `printf` give the same value.
func readCredentialValue(env *Env) (map[string]string, error) {
	if env.Bool("instance") && env.String("user") != "" {
		return nil, &usageError{"credential add: --instance and --user are exclusive"}
	}
	kind := env.String("kind")
	if kind != credentials.KindAPIKey && kind != credentials.KindBotToken {
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(env.Stdin, credentials.MaxValue+1))
	if err != nil {
		return nil, &usageError{"credential add: cannot read stdin: " + err.Error()}
	}
	b = bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if len(b) == 0 || len(b) > credentials.MaxValue {
		return nil, &usageError{"credential add: --kind " + kind + " reads its value from stdin, 1 to 65536 bytes"}
	}
	return map[string]string{"value": string(b)}, nil
}

func runCredentialInit(_ context.Context, env *Env) error {
	c, err := config.Load(env.Root, credentialExists)
	if err != nil {
		return configFailure(env, err)
	}
	path, err := credentials.KeyPath(env.Root, c.Instance.InstanceName, c.Instance.Credentials.KeyFile, os.LookupEnv)
	if err != nil {
		return credentialError(err)
	}
	key, err := credentials.Init(path)
	if err != nil {
		return credentialError(err)
	}
	out, err := encodeAny(initResult{key, path})
	if err != nil {
		return err
	}
	return env.Out.Result(out, initColumns)
}

func runCredentialList(_ context.Context, env *Env) error {
	r, err := openStore(env)
	if err != nil {
		return err
	}
	defer r.Close()
	recs, err := credentials.List(r, env.String("user"))
	if err != nil {
		return credentialError(err)
	}
	rows := make([]credentialRecord, len(recs))
	for i, rec := range recs {
		rows[i] = toRecord(rec)
	}
	out, err := encodeAny(rows)
	if err != nil {
		return err
	}
	return env.Out.Result(out, recordColumns)
}

func runCredentialShow(_ context.Context, env *Env) error {
	r, err := openStore(env)
	if err != nil {
		return err
	}
	defer r.Close()
	rec, err := credentials.Show(r, env.String("id"))
	if err != nil {
		return credentialError(err)
	}
	m, err := store.Meter(r, rec.ID)
	if err != nil {
		return localError(err)
	}
	out, err := encodeAny(credentialShowRecord{toRecord(rec), toMeter(m), nil})
	if err != nil {
		return err
	}
	return env.Out.Result(out, recordColumns)
}

// credentialError maps a credentials or store refusal to the CLI's error line.
func credentialError(err error) error {
	if e, ok := credentials.IsRefusal(err); ok {
		return control.NewError(e.Code, e.Message)
	}
	return localError(err)
}

// CredentialHandlers registers the bot side of the credential write and read commands on a
// control registry: `serve` (P10) and the tests' harness call it. relay is the bot's login relay,
// whose login in flight credential.show reports; nil reports none.
func CredentialHandlers(svc *credentials.Service, relay *credentials.Relay) func(*control.Registry) {
	return func(reg *control.Registry) {
		reg.Handle("credential.add", func(_ context.Context, call *control.Call) (json.RawMessage, error) {
			var a struct {
				Kind, User, Label, Value string
				Instance                 bool
			}
			if err := json.Unmarshal(call.Args, &a); err != nil {
				return nil, control.NewError(control.CodeBadArgs, err.Error())
			}
			if a.Instance {
				if a.User != "" {
					return nil, control.NewError(control.CodeBadArgs, "--instance and --user are exclusive")
				}
				rec, err := svc.AddInstance(a.Kind, a.Label, []byte(a.Value))
				return recordResult(rec, err)
			}
			rec, err := svc.Add(a.Kind, a.User, a.Label, []byte(a.Value))
			return recordResult(rec, err)
		})
		reg.Handle("credential.list", func(_ context.Context, call *control.Call) (json.RawMessage, error) {
			var a struct{ User string }
			if err := json.Unmarshal(call.Args, &a); err != nil {
				return nil, control.NewError(control.CodeBadArgs, err.Error())
			}
			recs, err := svc.List(a.User)
			if err != nil {
				return nil, credentialError(err)
			}
			rows := make([]credentialRecord, len(recs))
			for i, rec := range recs {
				rows[i] = toRecord(rec)
			}
			return encodeAny(rows)
		})
		byID := func(f func(id string, done bool) (json.RawMessage, error)) control.Handler {
			return func(_ context.Context, call *control.Call) (json.RawMessage, error) {
				var a struct {
					ID   string
					Done bool
				}
				if err := json.Unmarshal(call.Args, &a); err != nil {
					return nil, control.NewError(control.CodeBadArgs, err.Error())
				}
				return f(a.ID, a.Done)
			}
		}
		reg.Handle("credential.show", byID(func(id string, _ bool) (json.RawMessage, error) {
			rec, err := svc.Show(id)
			if err != nil {
				return recordResult(rec, err)
			}
			m, err := svc.Meter(id)
			if err != nil {
				return nil, credentialError(err)
			}
			var login *credentials.LoginState
			if relay != nil {
				login = relay.State(id)
			}
			return encodeAny(credentialShowRecord{toRecord(rec), toMeter(m), toLogin(login)})
		}))
		reg.Handle("credential.remove", byID(func(id string, _ bool) (json.RawMessage, error) {
			return recordResult(svc.Remove(id))
		}))
		// credential.login takes done alone: the sign-in itself runs in the CLI, in the caller's
		// terminal (credential login <id>), which then sends done.
		reg.Handle("credential.login", byID(func(id string, done bool) (json.RawMessage, error) {
			if !done {
				return nil, control.NewError(control.CodeBadArgs, "credential.login takes done; the sign-in runs in the CLI: credential login "+id)
			}
			return recordResult(svc.LoginDone(id))
		}))
	}
}

func recordResult(rec credentials.Record, err error) (json.RawMessage, error) {
	if err != nil {
		var ce *control.Error
		if errors.As(err, &ce) {
			return nil, ce
		}
		return nil, credentialError(err)
	}
	return encodeAny(toRecord(rec))
}

// The host sign-in's own refusals (05-debug-interface-credentials.md, The host sign-in).
const (
	CodeLoginBackend     = "login-backend"
	CodeLoginAccount     = "login-account"
	CodeNoEngine         = "no-engine"
	CodeLoginFailed      = "login-failed"
	CodeLoginUnconfirmed = "login-unconfirmed"
)

// ownsDir is spawn.OwnsDir; a test replaces it (SetOwnsDir) to reach login-account.
var ownsDir = spawn.OwnsDir

// runCredentialLogin is credential login, in the pass's order: every refusal before the engine
// starts has started nothing. The sign-in asks the bot first and must have its answer, since
// only the bot writes the status; --print reads the record as credential show does.
func runCredentialLogin(ctx context.Context, env *Env) error {
	id, done, printOnly := env.String("id"), env.Bool("done"), env.Bool("print")
	if done && printOnly {
		return &usageError{"credential login: --done and --print are exclusive"}
	}
	if done {
		return recordLogin(ctx, env, id, false)
	}
	rec, err := loginRecord(ctx, env, id, printOnly)
	if err != nil {
		return err
	}
	if err := credentials.CheckSubscription(rec); err != nil {
		return credentialError(err)
	}
	c, err := config.Load(env.Root, credentialExists)
	if err != nil {
		return configFailure(env, err)
	}
	engine, dir := c.Instance.Engine.Path, rec.StoreRef
	if printOnly {
		return printLoginCommands(env, dir, engine)
	}
	if b := c.Instance.Spawn.Backend; b != spawn.NameSameAccount {
		return control.NewError(CodeLoginBackend, id+" is signed in by setup login on the "+b+" backend")
	}
	switch owned, err := ownsDir(dir); {
	case err != nil:
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		// Windows' messages end in a full stop, which would sit before the semicolon.
		return control.NewError(CodeLoginAccount, dir+": "+strings.TrimSuffix(control.OneLine(err.Error()), ".")+"; run setup login "+id)
	case !owned:
		return control.NewError(CodeLoginAccount, dir+" belongs to another account; run setup login "+id)
	}
	if fi, err := os.Stat(engine); engine == "" || err != nil || !fi.Mode().IsRegular() {
		shown := engine
		if shown == "" {
			shown = "unset"
		}
		return control.NewError(CodeNoEngine, "engine.path is unset or not a file ("+shown+"); run setup engine")
	}
	// The child owns the terminal: a Ctrl-C reaches it, and this process catches its own and
	// discards it while it waits (never signal.Ignore, which a child inherits on Unix).
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	code, err := spawn.EngineLoginConsole(ctx, engine, dir)
	signal.Stop(interrupts)
	if err != nil {
		return control.NewError(CodeLoginFailed, "the engine's sign-in could not start ("+control.OneLine(err.Error())+"); "+id+" is still "+rec.Status)
	}
	if code != 0 {
		return control.NewError(CodeLoginFailed, "the engine's sign-in exited "+exitCodeText(code)+"; "+id+" is still "+rec.Status)
	}
	if err := spawn.EngineLoginStatus(engine, dir); err != nil {
		return control.NewError(CodeLoginUnconfirmed, "the engine exited 0 but reports no sign-in; "+id+" is still "+rec.Status)
	}
	return recordLogin(ctx, env, id, true)
}

// exitCodeText is an exit code as login-failed prints it: decimal, or above 255 in hex, the form
// Windows' NTSTATUS codes are known by (0xC000013A, the console closed or Ctrl-C).
func exitCodeText(code int) string {
	if code > 255 {
		return "0x" + strings.ToUpper(strconv.FormatUint(uint64(code), 16))
	}
	return strconv.Itoa(code)
}

// loginRecord is the credential's record: from the bot, or with fallback (--print) from the
// store file when no bot answers it, as credential show reads it.
func loginRecord(ctx context.Context, env *Env, id string, fallback bool) (credentials.Record, error) {
	args, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		return credentials.Record{}, err
	}
	raw, err := callBot(ctx, env.Root, "credential.show", args, nil)
	var ce *control.Error
	if err != nil && fallback && errors.As(err, &ce) && (ce.Code == control.CodeNotRunning ||
		ce.Code == control.CodeUnknownCommand || ce.Code == control.CodeStarting) {
		r, oerr := openStore(env)
		if oerr != nil {
			return credentials.Record{}, oerr
		}
		defer r.Close()
		rec, serr := credentials.Show(r, id)
		if serr != nil {
			return rec, credentialError(serr)
		}
		return rec, nil
	}
	if err != nil {
		return credentials.Record{}, err
	}
	var w credentialRecord
	if err := json.Unmarshal(raw, &w); err != nil {
		return credentials.Record{}, err
	}
	rec := credentials.Record{ID: w.ID, Kind: w.Kind, Provider: w.Provider, Label: w.Label, Status: w.Status,
		AddedAt: w.AddedAt, StoreRef: w.StoreRef}
	if w.User != nil {
		rec.User = *w.User
	}
	if w.LastUsedAt != nil {
		rec.LastUsedAt = *w.LastUsedAt
	}
	return rec, nil
}

// recordLogin has the bot record the credential usable (credential.login with done) and prints
// the list line. signedIn: the engine's sign-in has just succeeded, so a bot that stopped
// answering since says what is left to do.
func recordLogin(ctx context.Context, env *Env, id string, signedIn bool) error {
	args, err := json.Marshal(struct {
		ID   string `json:"id"`
		Done bool   `json:"done"`
	}{id, true})
	if err != nil {
		return err
	}
	raw, err := callBot(ctx, env.Root, "credential.login", args, nil)
	if signedIn && isNotRunning(err) {
		return control.NewError(control.CodeNotRunning, "signed in but not recorded; start the bot, then run credential login "+id+" --done")
	}
	if err != nil {
		return err
	}
	return env.Out.Result(raw, recordColumns)
}

// printLoginCommands is --print: `sh  <command>` and `powershell  <command>`, or with --json
// one object of the two.
func printLoginCommands(env *Env, dir, engine string) error {
	sh, ps := credentials.LoginCommands(dir, engine)
	if env.JSON {
		out, err := encodeAny(loginCommandsResult{sh, ps})
		if err != nil {
			return err
		}
		return env.Out.Result(out, nil)
	}
	cols := []string{"shell", "command"}
	for _, row := range [][2]string{{"sh", sh}, {"powershell", ps}} {
		out, err := json.Marshal(map[string]string{"shell": row[0], "command": row[1]})
		if err != nil {
			return err
		}
		if err := env.Out.Record(out, cols); err != nil {
			return err
		}
	}
	return nil
}
