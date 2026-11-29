// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/setup"
)

// `serve --restart` (decisions/0027-setup-boot.md, `serve --restart`: the loop): scripts/
// dev-task.ps1's run loop in the binary, the one action every boot start runs. It does not serve:
// it runs `serve` on the same root as a child and restarts it when it fails, asks the address
// first on each turn (a setup is waited through, a bot that answers is left alone), lifts a
// changed engine.version once by `setup engine --yes`, and writes data/boot.log.

const (
	// loopMaxFails failed starts in a row end the loop; a child that ran loopHealthy resets the
	// count.
	loopMaxFails = 99
	loopHealthy  = 10 * time.Minute
	// loopSetupPoll is how often the address is asked again while a setup holds it.
	loopSetupPoll = 5 * time.Second
	// loopLogMax is the size past which serve.out.log is renamed serve.out.log.1 before a start.
	loopLogMax = 10 << 20
	// loopStopPoll is how often the stop is asked again while the child has not ended.
	loopStopPoll = time.Second
	// bootLogName is the loop's own log under the root's data/.
	bootLogName = "boot.log"
	// serveOutName is the child's output under the root's data/, as setup's start writes it.
	serveOutName = "serve.out.log"
)

// engineRefusal is the start-engine refusal of a changed engine.version as the child prints it
// (`error: start-engine: engine.version is ...`); serve builds its message from the same prefix.
const engineRefusal = stepEngine + ": " + engineChangedPrefix

// probeState is what answers at the address.
type probeState int

const (
	probeNone  probeState = iota // nothing: start the child
	probeSetup                   // a setup run: wait
	probeBot                     // a bot, starting included: leave it
)

// loopChild is one started serve: its pid and its exit code once it ends (wait's error when
// the wait itself failed).
type loopChild struct {
	pid  int
	wait func() (int, error)
}

// serveLoop is the loop with every outside call injectable: the clock, the probe of the
// address, the child's start, the engine lift and the stop over the address.
type serveLoop struct {
	root   string
	exe    string // this binary, for boot.log's first line
	delay  time.Duration
	logMax int64
	now    func() time.Time
	// sleep waits d or until ctx ends, reporting whether the whole of d passed.
	sleep func(ctx context.Context, d time.Duration) bool
	probe func(ctx context.Context) probeState
	// start starts the child with both outputs appended to out.
	start func(out *os.File) (*loopChild, error)
	// lift runs `setup engine --yes --wait 1`: its exit code and its output as one line.
	lift func(ctx context.Context) (int, string)
	// stop asks the bot over the address to stop.
	stop func(ctx context.Context) error
	// from is serve.out.log's length before the last start: that child's output follows it.
	from int64
	// release gives the signals back to their default once an interrupt has been taken, so the
	// stop asked over the address, retried while the child lives, never holds a second one.
	release func()
}

func (l *serveLoop) bootLog() string { return filepath.Join(l.root, "data", bootLogName) }
func (l *serveLoop) outLog() string  { return filepath.Join(l.root, "data", serveOutName) }

// log appends one line to data/boot.log after a UTC time; a write that fails is dropped, as
// the loop has nowhere else to say it.
func (l *serveLoop) log(msg string) {
	f, err := os.OpenFile(l.bootLog(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%s  %s\n", l.now().UTC().Format("2006-01-02T15:04:05Z"), msg)
	_ = f.Close()
}

// run is the loop; ctx ending is an interrupt or a termination signal. It returns the process's
// exit code: 0 for a clean stop, a bot left alone or an interrupt, 1 after loopMaxFails failed
// starts in a row.
func (l *serveLoop) run(ctx context.Context) int {
	_ = os.MkdirAll(filepath.Join(l.root, "data"), 0o700)
	l.log("loop started  " + filepath.ToSlash(l.exe))
	fails, lifted, setupLogged := 0, false, false
	for {
		if ctx.Err() != nil {
			return 0
		}
		switch l.probe(ctx) {
		case probeSetup:
			if !setupLogged {
				l.log(textLoopSetup)
				setupLogged = true
			}
			if !l.sleep(ctx, loopSetupPoll) {
				return 0
			}
			continue
		case probeBot:
			l.log(textLoopBot)
			return 0
		case probeNone:
		}
		setupLogged = false
		began := l.now()
		code, ran, interrupted := l.startOnce(ctx)
		switch {
		case interrupted:
			return 0
		case ran && code == 0:
			l.log("clean stop")
			return 0
		}
		if ran && !lifted && l.refusedEngine() {
			lifted = true
			c, line := l.lift(ctx)
			l.log(fmt.Sprintf("setup engine --yes  exit %d  %s", c, line))
			if c == 0 {
				continue // retried at once, not counted
			}
		}
		if l.now().Sub(began) >= loopHealthy {
			fails = 0
		}
		fails++
		if fails >= loopMaxFails {
			l.log("giving up")
			return 1
		}
		l.log(fmt.Sprintf("restart in %d s (%d of %d)", int(l.delay/time.Second), fails, loopMaxFails))
		if !l.sleep(ctx, l.delay) {
			return 0
		}
	}
}

// startOnce rotates the output log, notes its length, starts one child and waits for it: its exit
// code, whether it ran at all (false: it could not be started, logged), and whether an interrupt
// ended the wait (the bot was asked to stop and the child waited for).
func (l *serveLoop) startOnce(ctx context.Context) (code int, ran, interrupted bool) {
	out := l.outLog()
	if st, err := os.Stat(out); err == nil && st.Size() > l.logMax {
		_ = os.Rename(out, out+".1")
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		l.log(textLoopStartFailed + control.OneLine(err.Error()))
		return 0, false, false
	}
	l.from = 0
	if st, err := f.Stat(); err == nil {
		l.from = st.Size()
	}
	began := l.now()
	child, err := l.start(f)
	_ = f.Close() // the child holds its own handle
	if err != nil {
		l.log(textLoopStartFailed + control.OneLine(err.Error()))
		return 0, false, false
	}
	l.log("started  pid " + strconv.Itoa(child.pid))
	done := make(chan int, 1)
	go func() {
		c, err := child.wait()
		if err != nil && c == 0 {
			c = -1
		}
		done <- c
	}()
	select {
	case code = <-done:
	case <-ctx.Done():
		// An interrupt: the bot is asked to stop over the address until the child ends.
		l.log(textLoopInterrupted)
		if l.release != nil {
			l.release() // a second Ctrl-C or signal now ends the loop at once
		}
		code = l.stopChild(done)
		l.log(fmt.Sprintf("exited  %d  after %d s", code, int(l.now().Sub(began)/time.Second)))
		if code == 0 {
			l.log("clean stop")
		}
		return code, true, true
	}
	l.log(fmt.Sprintf("exited  %d  after %d s", code, int(l.now().Sub(began)/time.Second)))
	return code, true, false
}

// stopChild asks the bot to stop, again each loopStopPoll while it answers starting or not yet,
// until the child ends; its exit code.
func (l *serveLoop) stopChild(done <-chan int) int {
	for {
		sctx, cancel := context.WithTimeout(context.Background(), defaultStopTimeout+10*time.Second)
		_ = l.stop(sctx)
		cancel()
		select {
		case c := <-done:
			return c
		case <-time.After(loopStopPoll):
		}
	}
}

// refusedEngine reports whether the last child's own output, the bytes it added after l.from,
// holds the start-engine refusal of a changed engine.version.
func (l *serveLoop) refusedEngine() bool {
	b, err := os.ReadFile(l.outLog())
	if err != nil {
		return false
	}
	from := l.from
	if from > int64(len(b)) {
		from = 0 // the log was replaced under the child
	}
	return bytes.Contains(b[from:], []byte(engineRefusal))
}

// runServeLoop is `serve --restart`: the loop over the real clock, address, child and lift.
func runServeLoop(ctx context.Context, env *Env) error {
	delay := env.Int("restart-delay")
	if delay < 1 {
		return &usageError{"serve: --restart-delay must be 1 or more"}
	}
	root, err := filepath.Abs(env.Root)
	if err != nil {
		return control.NewError(stepRoot, err.Error())
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return control.NewError(stepRoot, filepath.ToSlash(root)+" is not a directory")
	}
	exe, err := os.Executable()
	if err != nil {
		return control.NewError(stepRoot, "this binary's path: "+err.Error())
	}
	discordMode := env.String("discord")
	l := &serveLoop{root: root, exe: exe, delay: time.Duration(delay) * time.Second, logMax: loopLogMax, now: time.Now,
		sleep: sleepCtx, probe: func(ctx context.Context) probeState { return probeAddress(ctx, root) },
		start: func(out *os.File) (*loopChild, error) {
			args := []string{"--root", filepath.ToSlash(root), "serve"}
			if discordMode != "" {
				args = append(args, "--discord", discordMode)
			}
			return startChild(exe, args, out)
		},
		lift: func(ctx context.Context) (int, string) { return liftEngine(ctx, exe, root) },
		stop: func(ctx context.Context) error { return stopAddress(ctx, root) },
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	l.release = stop
	if code := l.run(ctx); code != 0 {
		return control.NewError(CodeRestartGaveUp, fmt.Sprintf("%d failed starts in a row; see %s", loopMaxFails,
			filepath.ToSlash(l.bootLog())))
	}
	return nil
}

// sleepCtx waits d or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// startChild starts exe with args, stdin the null device (os/exec's nil), both outputs out.
func startChild(exe string, args []string, out *os.File) (*loopChild, error) {
	c := exec.Command(exe, args...)
	c.Stdout, c.Stderr = out, out
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &loopChild{pid: c.Process.Pid, wait: func() (int, error) {
		err := c.Wait()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), nil
		}
		if err != nil {
			return 0, err
		}
		return 0, nil
	}}, nil
}

// loopAddress is the root's control address, from config/instance.json's instanceName.
func loopAddress(root string) (string, error) {
	d, _, err := config.ReadDoc(config.InstancePath(filepath.ToSlash(root)))
	if err != nil {
		return "", err
	}
	if d == nil {
		return "", errors.New("no config/instance.json")
	}
	return control.Address(filepath.ToSlash(root), d.String("instanceName"))
}

// probeAddress asks the root's address for status: not-running (or no address to ask, or one
// this account may not open) is none, `config: setup` a setup, any other answer a bot.
func probeAddress(ctx context.Context, root string) probeState {
	addr, err := loopAddress(root)
	if err != nil {
		return probeNone
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := control.Do(ctx, addr, "status", json.RawMessage(`{"wait":0}`), func(json.RawMessage) error { return nil })
	if err != nil {
		var ce *control.Error
		if errors.As(err, &ce) && (ce.Code == control.CodeNotRunning || ce.Code == control.CodeConnectFailed) {
			return probeNone
		}
		if ctx.Err() != nil {
			return probeNone
		}
		return probeBot // starting, or a bot that answered with an error
	}
	var st struct{ Config string }
	if json.Unmarshal(res, &st) == nil && st.Config == setup.StatusSetup {
		return probeSetup
	}
	return probeBot
}

// stopAddress asks the root's bot to stop.
func stopAddress(ctx context.Context, root string) error {
	addr, err := loopAddress(root)
	if err != nil {
		return err
	}
	_, err = control.Do(ctx, addr, "stop", json.RawMessage(`{"timeout":30}`), func(json.RawMessage) error { return nil })
	return err
}

// liftMax bounds the lift's output line in boot.log.
const liftMax = 300

// liftEngine runs `setup engine --yes --wait 1` on root: its exit code and its output as one line.
func liftEngine(ctx context.Context, exe, root string) (int, string) {
	c := exec.CommandContext(ctx, exe, "--root", filepath.ToSlash(root), "setup", "engine", "--yes", "--wait", "1")
	var buf bytes.Buffer
	c.Stdout, c.Stderr, c.Stdin = &buf, &buf, nil
	err := c.Run()
	line := control.OneLine(buf.String())
	if len(line) > liftMax {
		line = line[:liftMax]
	}
	if line == "" {
		line = "-"
	}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		return ee.ExitCode(), line
	case err != nil:
		return -1, control.OneLine(err.Error())
	}
	return 0, line
}

// The loop's boot.log lines the companion does not give word for word, and its refusal code. not
// 04: the coder's wording (P49), pending the owner's review.
const (
	textLoopSetup = "a setup holds the address; waiting"
	// A child that could not be started: its error follows.
	textLoopStartFailed = "start failed  "
	// An interrupt or a termination signal taken while the bot runs.
	textLoopInterrupted = "interrupted; asking the bot to stop"
	// CodeRestartGaveUp is serve --restart's exit 1 after loopMaxFails failed starts in a row.
	CodeRestartGaveUp = "restart-gave-up"
)

// The companion's own boot.log line for a bot that answers.
const textLoopBot = "a bot already answers; left alone"
