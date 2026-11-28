// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/setup"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
)

// The start step (decisions/0027-setup-guided.md, The start): one case per row of the
// companion's table, then the wait's ends, all on an injectable clock and a stand-in bot, an
// in-process control server at the root's address that answers status as the test scripts it
// by the clock. No process is started, no task read or run.

// syncClock is fakeClock safe for the stand-in's handler, which reads it on its own goroutine.
type syncClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *syncClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *syncClock) Sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// standBot is a bot at the root's address: answer is its status reply after el on the clock since
// it was started, a config value ("ok") or, with code set, an error code ("starting").
type standBot struct {
	t      *testing.T
	addr   string
	clock  setup.Clock
	t0     time.Time
	answer func(el time.Duration) (config, code string)
	srv    *control.Server
}

func newStandin(t *testing.T, f *fixture, clock setup.Clock, answer func(time.Duration) (string, string)) *standBot {
	t.Helper()
	addr, err := control.Address(f.root, f.instance)
	if err != nil {
		t.Fatal(err)
	}
	return &standBot{t: t, addr: addr, clock: clock, answer: answer}
}

// listen starts answering at the address, now on the clock being its time zero.
func (b *standBot) listen() error {
	b.t0 = b.clock.Now()
	reg := control.NewRegistry()
	reg.Handle("status", func(context.Context, *control.Call) (json.RawMessage, error) {
		cfg, code := b.answer(b.clock.Now().Sub(b.t0))
		if code != "" {
			return nil, control.NewError(code, "the bot at "+b.addr+" is still starting")
		}
		return json.Marshal(map[string]string{"config": cfg})
	})
	srv, err := control.Listen(b.addr, reg)
	if err != nil {
		return err
	}
	b.srv = srv
	go func() { _ = srv.Serve() }()
	b.t.Cleanup(func() { _ = srv.Close() })
	return nil
}

func serving(time.Duration) (string, string) { return "ok", "" }

// startingFor answers starting for d, then ok.
func startingFor(d time.Duration) func(time.Duration) (string, string) {
	return func(el time.Duration) (string, string) {
		if el < d {
			return "", control.CodeStarting
		}
		return "ok", ""
	}
}

// starter is a scripted Env.Start: it records its call, writes log lines the way the bot's
// output would land, starts the stand-in (nil: nothing ever answers) and returns a Detached
// whose exit the test sends.
type starter struct {
	mu      sync.Mutex
	calls   int
	path    string
	args    []string
	logPath string
	write   string // appended to the log at the start
	bot     *standBot
	exit    chan error
	inJob   bool
	kills   int
}

func newStarter(bot *standBot) *starter { return &starter{bot: bot, exit: make(chan error, 1)} }

func (st *starter) start(path string, args []string, logPath string) (*spawn.Detached, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.calls++
	st.path, st.args, st.logPath = path, args, logPath
	if st.write != "" {
		fh, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		_, _ = fh.WriteString(st.write)
		_ = fh.Close()
	}
	if st.bot != nil {
		if err := st.bot.listen(); err != nil {
			return nil, err
		}
	}
	return &spawn.Detached{Pid: 4242, Exited: st.exit, InStartersJob: st.inJob, Kill: st.kill}, nil
}

// kill is the child's Kill: it is ended, the stand-in with it, and its exit is sent.
func (st *starter) kill() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.kills++
	if st.bot != nil && st.bot.srv != nil {
		_ = st.bot.srv.Close()
	}
	select {
	case st.exit <- errors.New("exit status 1"):
	default:
	}
	return nil
}

func (st *starter) killed() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.kills
}

func (st *starter) count() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.calls
}

// liveRoot is a fixture whose first run, with no starter, made a live root (the scripted
// Discord of these tests is not marked FakeDiscord, so discord.mode goes live) whose bot and
// server have names.
func liveRoot(t *testing.T) *fixture {
	t.Helper()
	s := fresh()
	s.Application.Name, s.Application.BotName = "Forge", "Forgebot"
	f := withFake(newFixture(t), s)
	out, c := f.run(tokA + "\n")
	if c != "" || !strings.Contains(out, "skip  start  no starter\n") {
		t.Fatalf("the first run refused %s:\n%s", c, out)
	}
	inst, err := os.ReadFile(filepath.Join(f.root, "config", "instance.json"))
	if err != nil || !strings.Contains(string(inst), `"mode": "live"`) {
		t.Fatalf("the root is not live: %v", err)
	}
	return f
}

// startRun runs setup with env changed by mod and returns stdout, stderr and the code.
func startRun(f *fixture, clock setup.Clock, mod func(*setup.Env), opts ...func(*setup.Options)) (string, string, string) {
	f.t.Helper()
	return startRunIn(f, "", clock, mod, opts...)
}

// startRunIn is startRun with stdin.
func startRunIn(f *fixture, stdin string, clock setup.Clock, mod func(*setup.Env), opts ...func(*setup.Options)) (string, string, string) {
	f.t.Helper()
	var out, errOut syncBuffer
	env := f.env(strings.NewReader(stdin), &out)
	env.Stderr, env.Clock = &errOut, clock
	if mod != nil {
		mod(&env)
	}
	err := setup.Run(context.Background(), f.opts(opts...), env)
	return out.String(), errOut.String(), code(err)
}

func alone(o *setup.Options) { o.Step = "start" }

func logFile(f *fixture) string {
	return filepath.ToSlash(filepath.Join(f.root, "data", "serve.out.log"))
}

// TestStartRows: one case per row of the companion's table.
func TestStartRows(t *testing.T) {
	f := liveRoot(t)
	clk := &syncClock{now: time.Unix(0, 0)}
	addr, _ := control.Address(f.root, f.instance)
	never := newStarter(nil)
	withStarter := func(e *setup.Env) { e.Start = never.start }

	t.Run("check, nothing answering", func(t *testing.T) {
		out, _, c := startRun(f, clk, withStarter, func(o *setup.Options) { o.Check = true })
		if c != "" || !strings.Contains(out, "skip  start  not running\n") || !strings.Contains(out, "Nothing is running yet") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("check, a bot serving", func(t *testing.T) {
		bot := newStandin(t, f, clk, serving)
		if err := bot.listen(); err != nil {
			t.Fatal(err)
		}
		out, _, c := startRun(f, clk, withStarter, func(o *setup.Options) { o.Check = true })
		if c != "" || !strings.Contains(out, "skip  start  serving\n") || !strings.Contains(out, "ok  next  the bot is running. ") {
			t.Errorf("code %q:\n%s", c, out)
		}
		_ = bot.srv.Close()
	})
	t.Run("discord dry-run", func(t *testing.T) {
		g := withFixtures(newFixture(t))
		out, _, c := startRun(g, clk, func(e *setup.Env) { e.Start = never.start }, dryRun)
		if c != "" || !strings.Contains(out, "skip  start  dry-run\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("start no", func(t *testing.T) {
		out, _, c := startRun(f, clk, withStarter, func(o *setup.Options) { o.NoStart = true })
		if c != "" || !strings.Contains(out, "skip  start  --start no\n") ||
			!strings.Contains(out, "ok  next  Setup done. Nothing is running yet: ") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("setup start, a bot answers", func(t *testing.T) {
		bot := newStandin(t, f, clk, serving)
		if err := bot.listen(); err != nil {
			t.Fatal(err)
		}
		out, _, c := startRun(f, clk, withStarter, alone)
		if c != "" || out != "skip  start  serving  "+addr+"\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		_ = bot.srv.Close()
	})
	t.Run("mode not live", func(t *testing.T) {
		// The scripted Discord, marked so, leaves discord.mode dry-run.
		g := withFake(newFixture(t), fresh())
		out, _, c := startRunIn(g, tokA+"\n", clk, func(e *setup.Env) { e.Start, e.FakeDiscord = never.start, true })
		if c != "" || !strings.Contains(out, "skip  start  dry-run\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("no starter", func(t *testing.T) {
		out, _, c := startRun(f, clk, nil, alone)
		if c != "" || out != "skip  start  no starter\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	if n := never.count(); n != 0 {
		t.Fatalf("a row that starts nothing called Start %d times", n)
	}
	t.Run("a service installed", func(t *testing.T) {
		bot := newStandin(t, f, clk, serving)
		var asked []string
		var started string
		out, _, c := startRun(f, clk, func(e *setup.Env) {
			e.Start = never.start
			e.ServiceInstalled = func(root, instance string) (string, bool) {
				asked = append(asked, root, instance)
				return "Broodforge-" + instance, true
			}
			e.ServiceStart = func(name string) error { started = name; return bot.listen() }
		})
		want := "ok  start  Broodforge-" + f.instance + "  " + addr + "\n"
		if c != "" || !strings.Contains(out, want) || !strings.Contains(out, "ok  next  the bot is running. ") {
			t.Errorf("code %q:\n%s\nwant %q", c, out, want)
		}
		if started != "Broodforge-"+f.instance || strings.Join(asked, " ") != f.root+" "+f.instance || never.count() != 0 {
			t.Errorf("started %q, asked %q, detached starts %d", started, asked, never.count())
		}
		_ = bot.srv.Close()
	})
	t.Run("otherwise, detached", func(t *testing.T) {
		bot := newStandin(t, f, clk, serving)
		st := newStarter(bot)
		out, _, c := startRun(f, clk, func(e *setup.Env) {
			e.Start = st.start
			e.ServiceInstalled = func(string, string) (string, bool) { return "", false }
			e.ServiceStart = func(string) error { t.Error("ServiceStart called with no service"); return nil }
		})
		want := "ok  start  serving  " + addr + "  pid 4242  " + logFile(f) + "\n"
		if c != "" || !strings.Contains(out, want) || !strings.HasSuffix(out, want+"ok  next  the bot is running. In Discord: /register, then /credential add kind:subscription; then here: broodforge setup login <credential id>\n") {
			t.Errorf("code %q:\n%s\nwant %q", c, out, want)
		}
		exe, _ := os.Executable()
		if st.path != exe || strings.Join(st.args, " ") != "--root "+f.root+" serve" || st.logPath != filepath.FromSlash(logFile(f)) {
			t.Errorf("Start(%q, %q, %q)", st.path, st.args, st.logPath)
		}
		// The record is setup's log's too, appended after the hold was released.
		b, _ := os.ReadFile(filepath.Join(f.root, "data", "setup.log"))
		if !strings.Contains(string(b), "  ok  start  serving  "+addr+"  pid 4242  ") {
			t.Errorf("data/setup.log lacks the start record:\n%s", b)
		}
		_ = bot.srv.Close()
	})
}

// TestStartWait: the wait's ends on the clock: a child that exits, one that never answers, one
// that answers starting for 65 s and then ok, one still starting past 180 s; and a service the
// host refuses to start.
func TestStartWait(t *testing.T) {
	f := liveRoot(t)
	if err := os.WriteFile(filepath.Join(f.root, "data", "serve.out.log"), []byte("error: an older run's line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("the child exits", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(nil)
		st.write = "serve: starting\nerror: start-control: the address is taken\n"
		st.exit <- errors.New("exit status 1")
		out, errOut, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone,
			func(o *setup.Options) { o.Yes, o.Guided = false, true })
		want := "fix  start  the bot did not start: error: start-control: the address is taken; its output is " + logFile(f) + "\n"
		if c != "refused-start" || out != want {
			t.Errorf("code %q:\n%s\nwant %q", c, out, want)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.Texts["S9.failed"], "error: start-control: the address is taken", logFile(f))))
		if strings.Contains(errOut, setup.Texts["S0.failed"][:10]) {
			t.Errorf("S0.failed after S9.failed:\n%s", errOut)
		}
	})
	t.Run("never answers", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(nil)
		out, _, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
		addr, _ := control.Address(f.root, f.instance)
		if c != "timeout-start" || !strings.Contains(out, "fix  start  the bot did not start: no answer at "+addr+" within 60 s; its output is ") {
			t.Errorf("code %q:\n%s", c, out)
		}
		if st.killed() != 1 {
			t.Errorf("the child was killed %d times after the 60 s bound, want once", st.killed())
		}
		if el := clk.Now().Sub(time.Unix(0, 0)); el < 60*time.Second || el > 61*time.Second {
			t.Errorf("gave up after %v, want 60 s", el)
		}
	})
	t.Run("starting for 65 s, then ok", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, f, clk, startingFor(65*time.Second)))
		out, _, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
		if c != "" || !strings.HasPrefix(out, "ok  start  serving  ") {
			t.Errorf("code %q:\n%s", c, out)
		}
		if el := clk.Now().Sub(time.Unix(0, 0)); el < 65*time.Second || el > 66*time.Second {
			t.Errorf("served after %v, want 65 s", el)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("starting past 180 s", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, f, clk, startingFor(time.Hour)))
		out, _, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
		if c != "timeout-start" || !strings.Contains(out, "fix  start  the bot did not start: still starting at ") ||
			!strings.Contains(out, " after 180 s; its output is ") {
			t.Errorf("code %q:\n%s", c, out)
		}
		if st.killed() != 1 {
			t.Errorf("the child was killed %d times after the 180 s bound, want once", st.killed())
		}
		// The killed stand-in no longer answers: a rerun is not refused running.
		if out, _, c := startRun(f, clk, nil, alone); c != "" || out != "skip  start  no starter\n" {
			t.Errorf("the rerun after the kill: code %q:\n%s", c, out)
		}
		if el := clk.Now().Sub(time.Unix(0, 0)); el < 180*time.Second || el > 181*time.Second {
			t.Errorf("gave up after %v, want 180 s", el)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("the host refuses the task", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		out, _, c := startRun(f, clk, func(e *setup.Env) {
			e.ServiceInstalled = func(string, string) (string, bool) { return "Broodforge", true }
			e.ServiceStart = func(string) error { return errors.New("ERROR: Access is denied.") }
		}, alone)
		if c != "refused-start" || out != "fix  start  ERROR: Access is denied; start the task from an elevated shell\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
}

// TestStartAnotherBotAnswers: after the hold is released another bot takes the address, so our
// child exits start-control; the wait must not take the other bot's answer for ours
// (decisions/0027-setup-guided.md, The start: "reported the same way").
func TestStartAnotherBotAnswers(t *testing.T) {
	f := liveRoot(t)
	clk := &syncClock{now: time.Unix(0, 0)}
	st := newStarter(newStandin(t, f, clk, serving)) // the stand-in plays the other bot
	st.write = "error: start-control: the address is taken\n"
	st.exit <- errors.New("exit status 1")
	out, _, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
	if c != "refused-start" || !strings.HasPrefix(out, "fix  start  the bot did not start: error: start-control: the address is taken; ") {
		t.Errorf("code %q:\n%s", c, out)
	}
	_ = st.bot.srv.Close()
}

// TestStartGuided:S9.live after the record with the bot's and the server's names; S9.held and
// the S9.job warning when the window's job holds the bot; S9.task after a service's start.
func TestStartGuided(t *testing.T) {
	f := liveRoot(t)
	host := setup.HostCommand(f.root)
	guided := func(o *setup.Options) { o.Yes, o.Guided = false, true }
	t.Run("detached", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, f, clk, serving))
		_, errOut, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone, guided)
		if c != "" {
			t.Fatalf("code %q:\n%s", c, errOut)
		}
		has(t, "stderr", errOut, "Step 11 of 12. Start the bot",
			setup.Wrap(fmt.Sprintf(setup.Texts["S9.live"], "Forgebot", "Test")),
			fmt.Sprintf(setup.Texts["S9.commands"], host, host, logFile(f)),
			setup.Texts["S9.background"])
		if strings.Contains(errOut, "warning: ") || strings.Contains(errOut, setup.Texts["S9.held"]) {
			t.Errorf("a warning or S9.held with no job holding the bot:\n%s", errOut)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("held by the window's job", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, f, clk, serving))
		st.inJob = true
		_, errOut, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone, guided)
		if c != "" {
			t.Fatalf("code %q:\n%s", c, errOut)
		}
		has(t, "stderr", errOut, "warning: "+setup.Texts["S9.job"]+"\n", setup.Texts["S9.held"])
		if strings.Contains(errOut, setup.Texts["S9.background"]) {
			t.Errorf("S9.live's last paragraph beside S9.held:\n%s", errOut)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("the warning off a guided run", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, f, clk, serving))
		st.inJob = true
		_, errOut, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
		if c != "" || errOut != "warning: "+setup.Texts["S9.job"]+"\n" {
			t.Errorf("code %q, stderr %q", c, errOut)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("a service", func(t *testing.T) {
		clk := &syncClock{now: time.Unix(0, 0)}
		bot := newStandin(t, f, clk, serving)
		_, errOut, c := startRun(f, clk, func(e *setup.Env) {
			e.ServiceInstalled = func(string, string) (string, bool) { return "Broodforge-x", true }
			e.ServiceStart = func(string) error { return bot.listen() }
		}, alone, guided)
		if c != "" {
			t.Fatalf("code %q:\n%s", c, errOut)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.Texts["S9.live"], "Forgebot", "Test")), fmt.Sprintf(setup.Texts["S9.task"], host, host),
			setup.Wrap(fmt.Sprintf(setup.Texts["S9.task-runs"], "Broodforge-x")))
		if strings.Contains(errOut, "Its output:") || strings.Contains(errOut, setup.Texts["S9.background"]) {
			t.Errorf("S9.live's last two paragraphs beside S9.task:\n%s", errOut)
		}
		_ = bot.srv.Close()
	})
}

// TestStartAloneWithABot: `setup start` on a root whose bot answers, ok or starting, prints
// `skip  start  serving  <address>`, exits 0, starts nothing and binds nothing: the stand-in
// keeps the address and setup writes no log.
func TestStartAloneWithABot(t *testing.T) {
	f := liveRoot(t)
	addr, _ := control.Address(f.root, f.instance)
	logBefore, _ := os.ReadFile(filepath.Join(f.root, "data", "setup.log"))
	for _, answer := range []struct {
		name string
		fn   func(time.Duration) (string, string)
	}{{"ok", serving}, {"starting", startingFor(time.Hour)}} {
		t.Run(answer.name, func(t *testing.T) {
			clk := &syncClock{now: time.Unix(0, 0)}
			bot := newStandin(t, f, clk, answer.fn)
			if err := bot.listen(); err != nil {
				t.Fatal(err)
			}
			st := newStarter(nil)
			out, _, c := startRun(f, clk, func(e *setup.Env) { e.Start = st.start }, alone)
			if c != "" || out != "skip  start  serving  "+addr+"\n" || st.count() != 0 {
				t.Errorf("code %q, starts %d:\n%s", c, st.count(), out)
			}
			// The stand-in still answers: setup never listened there.
			res, err := control.Do(context.Background(), addr, "control.echo", json.RawMessage(`{"text":"x"}`), nil)
			if err != nil {
				t.Errorf("the stand-in lost its address: %v %s", err, res)
			}
			_ = bot.srv.Close()
		})
	}
	if b, _ := os.ReadFile(filepath.Join(f.root, "data", "setup.log")); string(b) != string(logBefore) {
		t.Errorf("setup start beside a bot wrote its log")
	}
}
