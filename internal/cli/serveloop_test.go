// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// The loop of `serve --restart` (decisions/0027-setup-boot.md, the loop), each row of the
// companion's table and each end of the loop over a scripted clock, address, child and lift. No
// process is started.

// loopChildScript is one child the scripted start hands out: what it appends to the output log,
// how long it runs on the clock, its exit code; startErr makes the start fail; block makes its
// wait return only once the stop is asked.
type loopChildScript struct {
	write    string
	runFor   time.Duration
	code     int
	startErr error
	block    bool
}

type loopHarness struct {
	t        *testing.T
	root     string
	mu       sync.Mutex
	now      time.Time
	slept    []time.Duration
	probes   []probeState // consumed in order; none once used up
	children []loopChildScript
	starts   int
	lifts    int
	liftCode int
	stops    int
	release  chan int // a blocking child's exit code, sent by the stop
}

func newLoopHarness(t *testing.T) *loopHarness {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &loopHarness{t: t, root: root, now: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC), release: make(chan int, 1)}
}

func (h *loopHarness) loop() *serveLoop {
	return &serveLoop{root: h.root, exe: "C:/bf/bin/broodforge.exe", delay: 60 * time.Second, logMax: loopLogMax,
		now: func() time.Time {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.now
		},
		sleep: func(ctx context.Context, d time.Duration) bool {
			if ctx.Err() != nil {
				return false
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			h.slept = append(h.slept, d)
			h.now = h.now.Add(d)
			return true
		},
		probe: func(context.Context) probeState {
			h.mu.Lock()
			defer h.mu.Unlock()
			if len(h.probes) == 0 {
				return probeNone
			}
			p := h.probes[0]
			h.probes = h.probes[1:]
			return p
		},
		start: func(out *os.File) (*loopChild, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.starts >= len(h.children) {
				h.t.Fatalf("start %d: no child scripted", h.starts+1)
			}
			c := h.children[h.starts]
			h.starts++
			if c.startErr != nil {
				return nil, c.startErr
			}
			if _, err := out.WriteString(c.write); err != nil {
				return nil, err
			}
			h.now = h.now.Add(c.runFor)
			if c.block {
				return &loopChild{pid: 1000 + h.starts, wait: func() (int, error) { return <-h.release, nil }}, nil
			}
			return &loopChild{pid: 1000 + h.starts, wait: func() (int, error) { return c.code, nil }}, nil
		},
		lift: func(context.Context) (int, string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.lifts++
			return h.liftCode, "ok  engine  C:/claude.exe  2.1.300"
		},
		stop: func(context.Context) error {
			h.mu.Lock()
			h.stops++
			h.mu.Unlock()
			select {
			case h.release <- 0:
			default:
			}
			return nil
		},
	}
}

// bootLog is data/boot.log's lines without their time, each time checked for its form.
func (h *loopHarness) bootLog() []string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.root, "data", "boot.log"))
	if err != nil {
		h.t.Fatal(err)
	}
	stamp := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ  `)
	var out []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if !stamp.MatchString(l) {
			h.t.Errorf("boot.log line without its UTC time: %q", l)
			continue
		}
		out = append(out, stamp.ReplaceAllString(l, ""))
	}
	return out
}

func (h *loopHarness) want(got []string, want ...string) {
	h.t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		h.t.Errorf("boot.log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const engineLine = "error: start-engine: engine.version is 2.1.296, C:/claude.exe --version says 2.1.300\n"

func TestServeLoop(t *testing.T) {
	started := "loop started  C:/bf/bin/broodforge.exe"
	t.Run("a setup answering, waited through", func(t *testing.T) {
		h := newLoopHarness(t)
		h.probes = []probeState{probeSetup, probeSetup, probeNone}
		h.children = []loopChildScript{{code: 0}}
		if c := h.loop().run(context.Background()); c != 0 {
			t.Errorf("exit %d", c)
		}
		h.want(h.bootLog(), started, textLoopSetup, "started  pid 1001", "exited  0  after 0 s", "clean stop")
		if len(h.slept) != 2 || h.slept[0] != loopSetupPoll {
			t.Errorf("slept %v, want two of %v", h.slept, loopSetupPoll)
		}
	})
	t.Run("a bot answering", func(t *testing.T) {
		h := newLoopHarness(t)
		h.probes = []probeState{probeBot}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 0 {
			t.Errorf("exit %d, starts %d", c, h.starts)
		}
		h.want(h.bootLog(), started, "a bot already answers; left alone")
	})
	t.Run("exit 0 ends the loop", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{runFor: 3 * time.Hour, code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 1 || len(h.slept) != 0 {
			t.Errorf("exit %d, starts %d, slept %v", c, h.starts, h.slept)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "exited  0  after 10800 s", "clean stop")
	})
	t.Run("exit 1 restarted after the delay", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{runFor: 2 * time.Second, code: 1}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 2 {
			t.Errorf("exit %d, starts %d", c, h.starts)
		}
		if len(h.slept) != 1 || h.slept[0] != 60*time.Second {
			t.Errorf("slept %v, want one 60 s", h.slept)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "exited  1  after 2 s", "restart in 60 s (1 of 99)",
			"started  pid 1002", "exited  0  after 0 s", "clean stop")
	})
	t.Run("99 in a row give up", func(t *testing.T) {
		h := newLoopHarness(t)
		for range 99 {
			h.children = append(h.children, loopChildScript{code: 1})
		}
		if c := h.loop().run(context.Background()); c != 1 || h.starts != 99 || len(h.slept) != 98 {
			t.Errorf("exit %d, starts %d, slept %d", c, h.starts, len(h.slept))
		}
		lines := h.bootLog()
		if got := strings.Join(lines[len(lines)-4:], "|"); got != "restart in 60 s (98 of 99)|started  pid 1099|exited  1  after 0 s|giving up" {
			t.Errorf("the end of boot.log: %q", lines[len(lines)-5:])
		}
	})
	t.Run("a ten-minute run resets the count", func(t *testing.T) {
		h := newLoopHarness(t)
		for range 98 {
			h.children = append(h.children, loopChildScript{code: 1})
		}
		h.children = append(h.children, loopChildScript{runFor: 10 * time.Minute, code: 1}, loopChildScript{code: 0})
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 100 {
			t.Errorf("exit %d, starts %d", c, h.starts)
		}
		lines := h.bootLog()
		if !strings.Contains(strings.Join(lines, "|"), "restart in 60 s (98 of 99)|started  pid 1099|exited  1  after 600 s|restart in 60 s (1 of 99)|started  pid 1100") {
			t.Errorf("the count was not reset:\n%s", strings.Join(lines[len(lines)-8:], "\n"))
		}
	})
	t.Run("the engine refusal lifted once, retried at once", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{write: "serve: starting\n" + engineLine, code: 1}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 2 || h.lifts != 1 || len(h.slept) != 0 {
			t.Errorf("exit %d, starts %d, lifts %d, slept %v", c, h.starts, h.lifts, h.slept)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "exited  1  after 0 s",
			"setup engine --yes  exit 0  ok  engine  C:/claude.exe  2.1.300", "started  pid 1002", "exited  0  after 0 s", "clean stop")
	})
	t.Run("a second engine refusal counted", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{write: engineLine, code: 1}, {write: engineLine, code: 1}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 3 || h.lifts != 1 || len(h.slept) != 1 {
			t.Errorf("exit %d, starts %d, lifts %d, slept %v", c, h.starts, h.lifts, h.slept)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "exited  1  after 0 s",
			"setup engine --yes  exit 0  ok  engine  C:/claude.exe  2.1.300", "started  pid 1002", "exited  1  after 0 s",
			"restart in 60 s (1 of 99)", "started  pid 1003", "exited  0  after 0 s", "clean stop")
	})
	t.Run("a lift that fails is counted", func(t *testing.T) {
		h := newLoopHarness(t)
		h.liftCode = 1
		h.children = []loopChildScript{{write: engineLine, code: 1}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.lifts != 1 || len(h.slept) != 1 {
			t.Errorf("exit %d, lifts %d, slept %v", c, h.lifts, h.slept)
		}
	})
	t.Run("an old refusal in the log lifts nothing", func(t *testing.T) {
		h := newLoopHarness(t)
		if err := os.WriteFile(filepath.Join(h.root, "data", "serve.out.log"), []byte(engineLine), 0o600); err != nil {
			t.Fatal(err)
		}
		h.children = []loopChildScript{{write: "error: start-discord: the gateway did not open\n", code: 1}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.lifts != 0 || len(h.slept) != 1 {
			t.Errorf("exit %d, lifts %d, slept %v", c, h.lifts, h.slept)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "exited  1  after 0 s", "restart in 60 s (1 of 99)",
			"started  pid 1002", "exited  0  after 0 s", "clean stop")
	})
	t.Run("a child that cannot be started", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{startErr: errors.New("exec: file does not exist")}, {code: 0}}
		if c := h.loop().run(context.Background()); c != 0 || h.starts != 2 || len(h.slept) != 1 {
			t.Errorf("exit %d, starts %d, slept %v", c, h.starts, h.slept)
		}
		h.want(h.bootLog(), started, "start failed  exec: file does not exist", "restart in 60 s (1 of 99)",
			"started  pid 1002", "exited  0  after 0 s", "clean stop")
	})
	t.Run("an interrupt stops the bot over the address", func(t *testing.T) {
		h := newLoopHarness(t)
		h.children = []loopChildScript{{block: true}}
		ctx, cancel := context.WithCancel(context.Background())
		l := h.loop()
		inner := l.start
		l.start = func(out *os.File) (*loopChild, error) {
			c, err := inner(out)
			cancel() // the signal arrives while the bot runs
			return c, err
		}
		released := false
		l.release = func() { released = true }
		if c := l.run(ctx); c != 0 || h.stops < 1 || !released {
			t.Errorf("exit %d, stops %d, signals released %v", c, h.stops, released)
		}
		h.want(h.bootLog(), started, "started  pid 1001", "interrupted; asking the bot to stop", "exited  0  after 0 s", "clean stop")
	})
	t.Run("the log rotated", func(t *testing.T) {
		h := newLoopHarness(t)
		out := filepath.Join(h.root, "data", "serve.out.log")
		if err := os.WriteFile(out, []byte("an old run's output, past the bound\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".1", []byte("the run before\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.children = []loopChildScript{{write: "serve: this run\n", code: 0}}
		l := h.loop()
		l.logMax = 10
		if c := l.run(context.Background()); c != 0 {
			t.Errorf("exit %d", c)
		}
		if b, _ := os.ReadFile(out + ".1"); string(b) != "an old run's output, past the bound\n" {
			t.Errorf("serve.out.log.1 = %q", b)
		}
		if b, _ := os.ReadFile(out); string(b) != "serve: this run\n" {
			t.Errorf("serve.out.log = %q", b)
		}
	})
}

// TestEngineRefusalPrefix: the prefix the loop matches is what serve prints for a changed
// engine.version (`error: start-engine: engine.version is ...`).
func TestEngineRefusalPrefix(t *testing.T) {
	if engineRefusal != "start-engine: engine.version is " {
		t.Errorf("engineRefusal = %q", engineRefusal)
	}
}
