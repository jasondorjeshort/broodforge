// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
)

// The start (decisions/0027-setup-guided.md, The start; ADR 0027, Amendments 2026-11-25 (e)):
// the step between check and next that starts the bot in the background on a live root, through
// the installed service when there is one, else as a detached `serve`, then waits for it to
// answer. `setup start` runs it alone and binds nothing.

// RestartDelay is serve --restart's default wait before a failed start is tried again
// (decisions/0027-setup-boot.md, the loop). The start's first bound is that long: started through
// a boot start whose loop is between restarts, the bot comes up by the loop's own hand within it
// (the companion, What start sees).
const RestartDelay = 60 * time.Second

// The wait's pace and its two bounds: the bot's own start is bounded at more than a minute (the
// gateway's open alone has 60 s), so 60 s to the first answer of any kind, never less than the
// loop's delay, and, while `starting` keeps answering and the child lives, 180 s overall.
const (
	startPoll    = 200 * time.Millisecond
	startFirst   = RestartDelay
	startOverall = 180 * time.Second
	// startAsk bounds one status request (wall time, not the run's clock).
	startAsk = 2 * time.Second
)

// serveLogName is the detached bot's output under the root's data/.
const serveLogName = "serve.out.log"

// serveLog is root's detached bot output, slash form.
func serveLog(root string) string { return filepath.ToSlash(filepath.Join(root, "data", serveLogName)) }

// stepStart is the companion's table, row by row in its order.
func stepStart(ctx context.Context, s *State) (Line, error) {
	const step = "start"
	addr, err := control.Address(s.root, s.instance)
	if err != nil {
		return Line{}, control.NewError("bad-args", err.Error())
	}
	switch {
	case s.check:
		// Asks, changes nothing, never fix.
		switch perr := probe(ctx, addr); {
		case perr == nil:
			return skip(step, "not running"), nil
		case codeOf(perr) == CodeRunning:
			s.started = true
			return skip(step, "serving"), nil
		case codeOf(perr) == CodeSetupRunning:
			return skip(step, "not running"), nil
		default:
			// A denied address: whatever holds it, this shell cannot tell.
			msg := perr.Error()
			var ce *control.Error
			if asControl(perr, &ce) {
				msg = ce.Message
			}
			return skip(step, msg), nil
		}
	case s.opt.DryRun:
		return skip(step, "dry-run"), nil
	case s.opt.NoStart:
		return skip(step, "--start no"), nil
	}
	if s.alone {
		// No bind: a bot that answers, starting included, is left alone; another setup is
		// setup-running, a denied address needs-elevation.
		if perr := probe(ctx, addr); perr != nil {
			if codeOf(perr) == CodeRunning {
				return skip(step, "serving  "+addr), nil
			}
			return Line{}, perr
		}
	}
	if s.env.Start == nil && s.env.ServiceStart == nil {
		return skip(step, "no starter"), nil
	}
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	if inst == nil {
		return s.noConfig(step)
	}
	if inst.String("discord", "mode") != config.DiscordLive {
		return skip(step, "dry-run"), nil
	}
	service, installed := "", false
	if s.env.ServiceInstalled != nil {
		service, installed = s.env.ServiceInstalled(s.root, s.instance)
	}
	// Never a detached bot in place of the service: the task restarts the bot, a detached one
	// would run without those restarts.
	if installed && s.env.ServiceStart == nil || !installed && s.env.Start == nil {
		return skip(step, "no starter"), nil
	}
	if s.proseOn() {
		s.liveNames(ctx, inst) // before the release: a read of the store while setup holds it
	}
	if s.alone {
		// setup start holds nothing; it logs from here (decisions/0027-setup-guided.md, The guided run).
		if err := s.log.open(s.root); err != nil {
			return Line{}, err
		}
	}
	s.release()
	if installed {
		return s.startService(ctx, step, addr, service)
	}
	return s.startDetached(ctx, step, addr)
}

// codeOf is err's control code, "" for none.
func codeOf(err error) string {
	var ce *control.Error
	if asControl(err, &ce) {
		return ce.Code
	}
	return ""
}

// startService starts the installed service and waits.
func (s *State) startService(ctx context.Context, step, addr, name string) (Line, error) {
	logFile := serveLog(s.root)
	var from int64
	if st, err := os.Stat(filepath.FromSlash(logFile)); err == nil {
		from = st.Size() // the loop appends: this start's lines come after
	}
	if err := s.env.ServiceStart(name); err != nil {
		msg := strings.TrimSuffix(control.OneLine(err.Error()), ".") + "; start the task from an elevated shell"
		return fix(step, msg), refused(step, msg)
	}
	w, err := s.waitServing(ctx, addr, nil)
	if err != nil {
		return Line{}, err
	}
	if w.failed != "" {
		if !s.bootOwnLog(name) {
			// Another form's output is its own (dev-task.ps1's serve-<stamp>.log), not
			// data/serve.out.log.
			return fix(step, w.failed), control.NewError(w.code, w.failed)
		}
		// The boot start's loop writes data/serve.out.log (decisions/0027-setup-boot.md): the
		// failure reads as the detached start's, S9.failed naming the log.
		why := w.failed
		if line := errorLineAfter(logFile, from); line != "" {
			why = line
		}
		msg := "the bot did not start: " + why + "; its output is " + logFile
		l := fix(step, msg)
		if s.proseOn() {
			s.covered = true
			l.After = func() error {
				s.title(11)
				s.sayWrapped(fmt.Sprintf(textStartFailed, strings.TrimSuffix(why, "."), logFile))
				return nil
			}
		}
		return l, control.NewError(w.code, msg)
	}
	s.started = true
	l := ok(step, name+"  "+addr)
	l.After = func() error {
		s.title(11)
		s.sayWrapped(s.liveLine())
		s.say("")
		host := HostCommand(s.root)
		s.say(fmt.Sprintf(textStartTask, host, host))
		s.say("")
		s.sayWrapped(fmt.Sprintf(textStartTaskRuns, name))
		return nil
	}
	return l, nil
}

// startDetached starts `serve` on this root as a detached process, its output appended to
// data/serve.out.log, and waits.
func (s *State) startDetached(ctx context.Context, step, addr string) (Line, error) {
	logFile := serveLog(s.root)
	exe, err := os.Executable()
	if err != nil {
		msg := "the bot did not start: " + control.OneLine(err.Error())
		return fix(step, msg), refused(step, msg)
	}
	var from int64
	if st, err := os.Stat(filepath.FromSlash(logFile)); err == nil {
		from = st.Size() // the log is appended to: this start's lines come after
	}
	d, err := s.env.Start(exe, []string{"--root", s.root, "serve"}, filepath.FromSlash(logFile))
	if err != nil {
		msg := "the bot did not start: " + control.OneLine(err.Error()) + "; its output is " + logFile
		return fix(step, msg), refused(step, msg)
	}
	w, err := s.waitServing(ctx, addr, d)
	if err != nil {
		return Line{}, err
	}
	if w.failed != "" || w.exited != nil {
		why := w.failed
		if w.failed != "" {
			// A bound passed: the child is ended, so "the bot did not start" holds and a rerun
			// is not refused running by a bot that answers later.
			why += endChild(d)
		}
		if w.exited != nil {
			why = firstErrorLine(logFile, from, w.exited)
		}
		msg := "the bot did not start: " + why + "; its output is " + logFile
		l := fix(step, msg)
		code := w.code
		if code == "" {
			code = "refused-" + step
		}
		if s.proseOn() {
			s.covered = true
			l.After = func() error {
				s.title(11)
				s.sayWrapped(fmt.Sprintf(textStartFailed, strings.TrimSuffix(why, "."), logFile))
				return nil
			}
		}
		return l, control.NewError(code, msg)
	}
	s.started = true
	l := ok(step, "serving  "+addr+"  pid "+strconv.Itoa(d.Pid)+"  "+logFile)
	l.After = func() error {
		if d.InStartersJob && s.env.Stderr != nil && !s.opt.JSON {
			fmt.Fprintln(s.env.Stderr, "warning: "+textStartJob)
		}
		s.title(11)
		s.sayWrapped(s.liveLine())
		s.say("")
		host := HostCommand(s.root)
		s.say(fmt.Sprintf(textStartCommands, host, host, logFile))
		s.say("")
		if d.InStartersJob {
			s.say(textStartHeld)
		} else {
			s.say(textStartBackground)
		}
		return nil
	}
	return l, nil
}

// endWait bounds the wait for a killed child's exit (wall time; the kill is immediate).
const endWait = 10 * time.Second

// endChild kills the detached child after a bound passed and waits for its exit; "" when it
// ended, else the coder's note that it may still run.
func endChild(d *spawn.Detached) string {
	if d.Kill == nil {
		return fmt.Sprintf(textStartNotEnded, d.Pid)
	}
	if err := d.Kill(); err != nil {
		select {
		case <-d.Exited: // it ended by itself in the meantime
			return ""
		default:
			return fmt.Sprintf(textStartNotEnded, d.Pid)
		}
	}
	select {
	case <-d.Exited:
		return ""
	case <-time.After(endWait):
		return fmt.Sprintf(textStartNotEnded, d.Pid)
	}
}

// waited is how the wait ended: serving (all zero), the child's exit, or a bound passing
// (failed the record's reason, code timeout-start).
type waited struct {
	exited error
	failed string
	code   string
}

// waitServing asks addr for status every startPoll on the run's clock until it answers ok or
// last-good, the child exits, or a bound passes. Any answer but not-running counts as the
// first answer; the 180 s bound runs from the start either way.
func (s *State) waitServing(ctx context.Context, addr string, d *spawn.Detached) (waited, error) {
	clock := s.env.Clock
	t0 := clock.Now()
	answered := false
	for {
		if err := ctx.Err(); err != nil {
			return waited{}, err
		}
		// The child's exit is read before the address is asked: a child that failed start-control
		// because another bot took the address in the instant after the release is refused-start,
		// never taken for that bot (the companion: "reported the same way"). A child that exits
		// milliseconds after the other bot answered still passes for it; closing that needs the
		// status reply to carry the bot's pid, which P47 does not add.
		if d != nil {
			select {
			case err := <-d.Exited:
				if err == nil {
					err = errors.New("exit status 0")
				}
				return waited{exited: err}, nil
			default:
			}
		}
		switch askStatus(ctx, addr) {
		case statusServing:
			return waited{}, nil
		case statusAnswer:
			answered = true
		case statusNone:
		}
		el := clock.Now().Sub(t0)
		if !answered && el >= startFirst {
			return waited{failed: fmt.Sprintf(textStartNoAnswer, addr, int(startFirst/time.Second)), code: "timeout-start"}, nil
		}
		if el >= startOverall {
			return waited{failed: fmt.Sprintf(textStartStillStarting, addr, int(startOverall/time.Second)), code: "timeout-start"}, nil
		}
		clock.Sleep(startPoll)
	}
}

// statusKind is one status request's outcome for the wait.
type statusKind int

const (
	statusNone    statusKind = iota // nothing answers (not-running)
	statusAnswer                    // an answer that is not serving: starting, a setup, an error
	statusServing                   // config ok or last-good
)

// askStatus asks addr for status once.
func askStatus(ctx context.Context, addr string) statusKind {
	ctx, cancel := context.WithTimeout(ctx, startAsk)
	defer cancel()
	res, err := control.Do(ctx, addr, "status", json.RawMessage(`{"wait":0}`), func(json.RawMessage) error { return nil })
	if err != nil {
		if codeOf(err) == control.CodeNotRunning {
			return statusNone
		}
		return statusAnswer
	}
	var st struct{ Config string }
	if json.Unmarshal(res, &st) == nil && (st.Config == "ok" || st.Config == "last-good") {
		return statusServing
	}
	return statusAnswer
}

// firstErrorLine is the first `error:` line the child wrote to the log after from, or, with
// none, how it exited.
func firstErrorLine(logFile string, from int64, exited error) string {
	if l := errorLineAfter(logFile, from); l != "" {
		return l
	}
	var ee *exec.ExitError
	if errors.As(exited, &ee) {
		return fmt.Sprintf(textStartExited, ee.ExitCode())
	}
	return control.OneLine(exited.Error())
}

// errorLineAfter is the first `error:` line written to the log after from, "" for none.
func errorLineAfter(logFile string, from int64) string {
	b, err := os.ReadFile(filepath.FromSlash(logFile))
	if err != nil {
		return ""
	}
	if from > int64(len(b)) {
		from = 0 // the log was replaced
	}
	sc := bufio.NewScanner(bytes.NewReader(b[from:]))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); strings.HasPrefix(l, "error:") {
			return l
		}
	}
	return ""
}

// liveNames learns the bot's and the server's names for S9.live when the run has not: one
// application and one guild call over the stored token. A miss leaves them unknown.
func (s *State) liveNames(ctx context.Context, inst *config.Doc) {
	if s.botName != "" && s.guildName != "" || s.env.Discord == nil {
		return
	}
	api, l, err := s.api("start", inst)
	if err != nil || l != nil {
		return
	}
	defer api.Close()
	if s.botName == "" {
		if app, err := api.Application(ctx); err == nil {
			s.botName = app.BotName
		}
	}
	if g := inst.String("discord", "guildId"); s.guildName == "" && g != "" {
		if sg, err := api.Guild(ctx, g); err == nil {
			s.guildName = sg.Name
		}
	}
}

// liveLine is S9.live's first paragraph, or its coder's form when a name is unknown.
func (s *State) liveLine() string {
	if s.botName == "" || s.guildName == "" {
		return textStartLiveUnnamed
	}
	return fmt.Sprintf(textStartLive, s.botName, s.guildName)
}

// release gives up the control address and the store before the bot is started: after it setup
// writes nothing more but its log.
func (s *State) release() {
	if s.hold != nil {
		s.hold.close()
		s.hold = nil
	}
	s.close()
}
