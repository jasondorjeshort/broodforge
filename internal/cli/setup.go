// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/setup"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
)

// setupCmd is `broodforge setup [<step>] [--root <path>] [--instance <name>] [--repo <url>]
// [--project <id>] [--guild <id>] [--channels yes|no] [--project-channel <id>] [--notice-channel
// <id>] [--category <id>] [--ended-category <id>] [--create-role yes|no] [--role <name>]
// [--role-id <id>] [--engine-path <path>] [--from <export>] [--discord live|dry-run] [--guided]
// [--boot yes|no] [--start yes|no] [--check] [--yes] [--wait <seconds>] [--json]` (ADR 0027; the companions decisions/0027-setup-commands.md and
// 0027-setup-guided.md; 05-debug-interface-setup.md): one `ok`, `skip` or `fix`
// line per step, exit 0, 1 (one stderr `error: <code>: ...` line) or 2. It is standalone: with
// no --root and no BROODFORGE_ROOT the default root applies (05-cli-conventions.md, the
// exception to the missing-root rule). Not --check, it binds the control address until its start
// step releases it, a listener beside serve; --check is (file), and `setup start` binds nothing.
// `setup token` is this command with the step `token`: lookup tries two words first and finds no
// `setup token`.
var setupCmd = Command{
	Name:  "setup",
	Class: ClassStandalone,
	Flags: []Flag{
		{Name: "instance", Kind: FlagString, Value: "<name>", Usage: "the instance name (default: the root's, else main)"},
		{Name: "repo", Kind: FlagString, Value: "<url>", Usage: "the project's repository, its canonical"},
		{Name: "project", Kind: FlagString, Value: "<id>", Usage: "the project id, when the one derived from the repository is invalid"},
		{Name: "guild", Kind: FlagString, Value: "<id>", Usage: "the guild, when the bot is in several"},
		{Name: "channels", Kind: FlagString, Value: "yes|no", Usage: "create channels in a guild that has some (default no)"},
		{Name: "project-channel", Kind: FlagString, Value: "<id>", Usage: "the project channel (the lobby), a text channel of the guild"},
		{Name: "notice-channel", Kind: FlagString, Value: "<id>", Usage: "the notice channel, a text channel of the guild"},
		{Name: "category", Kind: FlagString, Value: "<id>", Usage: "the sessions category, a category of the guild"},
		{Name: "ended-category", Kind: FlagString, Value: "<id>", Usage: "the ended-sessions category, another category of the guild"},
		{Name: "create-role", Kind: FlagString, Value: "yes|no", Usage: "let setup create the role (default yes)"},
		{Name: "role", Kind: FlagString, Default: "Trusted", Value: "<name>", Usage: "the role setup looks up or creates"},
		{Name: "role-id", Kind: FlagString, Value: "<id>", Usage: "a role of the guild to use as it is, given to nobody"},
		{Name: "engine-path", Kind: FlagString, Value: "<path>", Usage: "the engine program, judged and not searched past"},
		{Name: "from", Kind: FlagString, Value: "<export>", Usage: "a config export to start from"},
		{Name: "discord", Kind: FlagString, Default: "live", Value: "live|dry-run", Usage: "dry-run calls no Discord and writes the development placeholders"},
		{Name: "guided", Kind: FlagBool, Usage: "print the guided texts and read the answers from stdin, terminal or not"},
		{Name: "boot", Kind: FlagString, Value: "yes|no", Usage: "install the boot start (yes) or leave it (no); asked in a guided run"},
		{Name: "start", Kind: FlagString, Default: "yes", Value: "yes|no", Usage: "start the bot in the background at the end on a live root"},
		{Name: "check", Kind: FlagBool, Usage: "report every step; change, bind and poll nothing"},
		{Name: "yes", Kind: FlagBool, Usage: "take every shown default; refuse where there is none"},
		{Name: "wait", Kind: FlagInt, Default: "900", Value: "<seconds>", Usage: "the bound on every poll; 0 is unbounded"},
		{Name: "step", Kind: FlagString, Value: "<step>"},
	},
	Local: runSetup,
}

// setupLogin is `broodforge setup login [<credential id>] [--print] [--guided]`
// (decisions/0027-setup-guided.md, The sign-in on a same-account root; 05-debug-interface-setup.md,
// `setup login`): on a same-account root a client of the running bot that walks 04's Step 12, the
// registration, the credential and the engine's own sign-in, guided only; records `login
// done|kept|skipped|refused  <credential id or ->  <user id or ->`. On another backend `fix  login
// held` until P25 adds its service form. Standalone like setup: the default root applies.
var setupLogin = Command{
	Name:  "setup login",
	Class: ClassStandalone,
	Flags: []Flag{
		{Name: "print", Kind: FlagBool, Usage: "run nothing; print the sh and PowerShell forms of the credential's sign-in"},
		{Name: "guided", Kind: FlagBool, Usage: "read the answers from stdin, terminal or not"},
		{Name: "credential", Kind: FlagString, Value: "<credential id>"},
	},
	Local: runSetupLogin,
}

// setupBoot is `broodforge setup boot [--by task|systemd|cron] [--elevate yes|no] [--status |
// --remove | --print | --register]` (decisions/0027-setup-boot.md, The commands;
// 05-debug-interface-setup-boot.md): the boot start of a live same-account root,
// installed or replaced, the command itself being the yes; it binds nothing and starts nothing.
// It needs --root as every command but setup does.
var setupBoot = Command{
	Name:  "setup boot",
	Class: ClassFile,
	Flags: []Flag{
		{Name: "by", Kind: FlagString, Value: "task|systemd|cron", Usage: "the mechanism (default: the host's)"},
		{Name: "elevate", Kind: FlagString, Default: "yes", Value: "yes|no", Usage: "raise the administrator prompt or sudo on a terminal"},
		{Name: "status", Kind: FlagBool, Usage: "print the boot start, its copy, its log and status; change nothing"},
		{Name: "remove", Kind: FlagBool, Usage: "unregister the boot start; stop nothing, keep the copy"},
		{Name: "print", Kind: FlagBool, Usage: "print what would be registered and copied; register and copy nothing"},
		{Name: "register", Kind: FlagBool, Usage: "the elevated half on Windows: register data/boot-task.xml after its checks"},
	},
	Local: runSetupBoot,
}

func init() {
	commands = append(commands, &setupCmd, &setupLogin, &setupBoot)
	positionals[&setupCmd] = []string{"step"}
	optional[&setupCmd] = true
	positionals[&setupLogin] = []string{"credential"}
	optional[&setupLogin] = true
}

func runSetupLogin(ctx context.Context, env *Env) error {
	id, printOnly, guided := env.String("credential"), env.Bool("print"), env.Bool("guided")
	switch {
	case env.JSON:
		return &usageError{"setup login: --json is not offered; the step is guided"}
	case printOnly && guided:
		return &usageError{"setup login: --print and --guided exclude each other"}
	case printOnly && id == "":
		return &usageError{"setup login: --print needs a <credential id>"}
	}
	tty, echoOff := false, func() func() { return nil }
	if f, ok := env.Stdin.(*os.File); ok && f == os.Stdin {
		tty, echoOff = setup.StdinTerminal()
	}
	se := setup.Env{Stdin: env.Stdin, Stdout: env.Out.w, Stderr: env.Stderr, TTY: tty, EchoOff: echoOff, LookupEnv: os.LookupEnv}
	// Ctrl-C ends the step through its context: a prompt returns and the engine's sign-in, in a
	// process group of its own, is ended (S0.stopped); a second Ctrl-C is the default one.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()
	err := setup.Login(ctx, setup.LoginOptions{Root: env.Root, Credential: id, Print: printOnly, Guided: guided}, se)
	if text := setup.AfterError(err); text != "" {
		e := toWire(err)
		fmt.Fprintf(env.Stderr, "error: %s: %s\n%s\n", e.Code, e.Message, text)
		return &exitError{ExitFailure}
	}
	return err
}

func runSetupBoot(ctx context.Context, env *Env) error {
	n := 0
	for _, f := range []string{"status", "remove", "print", "register"} {
		if env.Bool(f) {
			n++
		}
	}
	if n > 1 {
		return &usageError{"setup boot: --status, --remove, --print and --register exclude each other"}
	}
	switch v := env.String("by"); v {
	case "", setup.MechTask, setup.MechSystemd, setup.MechCron:
	default:
		return &usageError{"setup boot: --by " + strconv.Quote(v) + ": want task, systemd or cron"}
	}
	if v := env.String("elevate"); v != "yes" && v != "no" {
		return &usageError{"setup boot: --elevate " + strconv.Quote(v) + ": want yes or no"}
	}
	tty := false
	if f, ok := env.Stdin.(*os.File); ok && f == os.Stdin {
		tty, _ = setup.StdinTerminal()
	}
	se := setup.Env{Stdin: env.Stdin, Stdout: env.Out.w, Stderr: env.Stderr, TTY: tty, LookupEnv: os.LookupEnv, Boot: hostBoot()}
	return setup.Boot(ctx, setup.BootOptions{Root: env.Root, By: env.String("by"), Elevate: env.String("elevate"),
		Status: env.Bool("status"), Remove: env.Bool("remove"), Print: env.Bool("print"), Register: env.Bool("register"),
		JSON: env.JSON}, se)
}

// hostBoot is the host's boot functions with status run in process.
func hostBoot() *setup.BootHost {
	b := setup.HostBoot()
	b.Status = bootStatus
	return b
}

// bootStatus is `status` on root, run in process: its lines, and whether a bot answers serving
// (exit 0, not a setup's reply).
func bootStatus(_ context.Context, root string) ([]string, bool) {
	var out, errOut bytes.Buffer
	code := Run([]string{"--root", root, "status"}, strings.NewReader(""), &out, &errOut)
	var lines []string
	serving := code == ExitOK
	for _, b := range []*bytes.Buffer{&out, &errOut} {
		sc := bufio.NewScanner(b)
		for sc.Scan() {
			if l := strings.TrimRight(sc.Text(), " "); l != "" {
				lines = append(lines, l)
				if strings.HasPrefix(l, "config: "+setup.StatusSetup) {
					serving = false
				}
			}
		}
	}
	return lines, serving
}

func runSetup(ctx context.Context, env *Env) error {
	for _, f := range []string{"channels", "create-role", "start", "boot"} {
		if v := env.String(f); v != "" && v != "yes" && v != "no" {
			return &usageError{"setup: --" + f + " " + strconv.Quote(v) + ": want yes or no"}
		}
	}
	dryRun := false
	switch v := env.String("discord"); v {
	case config.DiscordLive, "":
	case config.DiscordDryRun:
		dryRun = true
	default:
		return &usageError{"setup: --discord " + strconv.Quote(v) + ": want live or dry-run"}
	}
	if env.Int("wait") < 0 {
		return &usageError{"setup: --wait must be 0 or more"}
	}
	if env.Bool("guided") {
		for _, f := range []string{"yes", "check"} {
			if env.Bool(f) {
				return &usageError{"setup: --guided and --" + f + " exclude each other"}
			}
		}
		if env.JSON {
			return &usageError{"setup: --guided and --json exclude each other"}
		}
	}
	step := env.String("step")
	if step != "" && !contains(setup.StepNames(), step) {
		return &usageError{"setup: unknown step " + strconv.Quote(step) + "; want one of " + strings.Join(setup.StepNames(), ", ")}
	}
	tty, echoOff := false, func() func() { return nil }
	if f, ok := env.Stdin.(*os.File); ok && f == os.Stdin {
		tty, echoOff = setup.StdinTerminal()
	}
	o := setup.Options{Root: env.Root, Instance: env.String("instance"), Repo: env.String("repo"),
		Project: env.String("project"), Step: step, Check: env.Bool("check"), Yes: env.Bool("yes"), JSON: env.JSON,
		Wait: time.Duration(env.Int("wait")) * time.Second, Guild: env.String("guild"), Channels: env.String("channels"),
		CreateRole: env.String("create-role"), Role: env.String("role"), From: env.String("from"), DryRun: dryRun,
		Guided: env.Bool("guided"), ProjectChannel: env.String("project-channel"), NoticeChannel: env.String("notice-channel"),
		Category: env.String("category"), EndedCategory: env.String("ended-category"), RoleID: env.String("role-id"),
		EnginePath: env.String("engine-path"), NoStart: env.String("start") == "no", Boot: env.String("boot")}
	// paths.install is written empty: the binary's parent directory, as the template says, never
	// a checkout or temporary directory the binary happened to run from.
	se := setup.Env{Stdin: env.Stdin, Stdout: env.Out.w, Stderr: env.Stderr, TTY: tty, EchoOff: echoOff,
		LookupEnv: os.LookupEnv, LookPath: exec.LookPath, Checks: setupChecks, Discord: discord.NewSetupAPI,
		// The start (decisions/0027-setup-guided.md, The start): the host's service, else a
		// detached serve.
		ServiceInstalled: setup.ServiceInstalled, ServiceStart: setup.ServiceStart, Start: spawn.StartDetached,
		// The boot start (decisions/0027-setup-boot.md), the step before the start.
		Boot: hostBoot()}
	// The scripted Discord for the repro script and the Proof (05-debug-interface-setup.md):
	// setup refuses it live-instance on a live root. --discord dry-run calls no Discord, so the
	// script is not read (dry-run wins).
	if dryRun {
		se.Discord = nil
	} else if script := os.Getenv(FakeDiscordEnv); script != "" {
		fake, err := discord.LoadFakeSetup(script)
		if err != nil {
			return control.NewError("bad-args", FakeDiscordEnv+": "+control.OneLine(err.Error()))
		}
		se.Discord, se.FakeDiscord = fake.API, true
	}
	// Ctrl-C ends the run through its context, so a prompt or a poll returns and the bind and the
	// log are closed (S0.stopped); a second Ctrl-C is the default one.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()
	err := setup.Run(ctx, o, se)
	if text := setup.AfterError(err); text != "" {
		// A guided run's closing text follows its error line (S0.failed, S0.stopped).
		e := toWire(err)
		fmt.Fprintf(env.Stderr, "error: %s: %s\n%s\n", e.Code, e.Message, text)
		return &exitError{ExitFailure}
	}
	return err
}

// FakeDiscordEnv names a scripted Discord (discord.FakeScript, JSON) the Discord steps call in
// place of Discord; the script file is rewritten with every change.
const FakeDiscordEnv = "BROODFORGE_SETUP_FAKE_DISCORD"

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// setupChecks is the check step's `config check` and `spawn preflight`, run in process on root
// with their own output captured: each stdout line echoed as ok, each stderr line and the
// command's error line as a failure, every line prefixed with the command's name.
func setupChecks(ctx context.Context, root string) []setup.Echo {
	var out []setup.Echo
	for _, c := range []*Command{&configCheck, &spawnPreflight} {
		var stdout, stderr bytes.Buffer
		env := &Env{Root: root, Stdin: strings.NewReader(""), Stderr: &stderr, Out: NewPrinter(&stdout, false, -1),
			values: map[string]*flagValue{}}
		err := c.Local(ctx, env)
		lines := func(b *bytes.Buffer, ok bool) {
			sc := bufio.NewScanner(b)
			for sc.Scan() {
				if t := strings.TrimSpace(sc.Text()); t != "" {
					out = append(out, setup.Echo{OK: ok && !strings.HasPrefix(t, "error: "), Text: c.Name + "  " + t})
				}
			}
		}
		lines(&stdout, true)
		lines(&stderr, false)
		if err != nil {
			e := toWire(err)
			out = append(out, setup.Echo{Text: c.Name + "  error: " + e.Code + ": " + e.Message})
		}
	}
	return out
}
