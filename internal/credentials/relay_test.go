// SPDX-License-Identifier: GPL-3.0-or-later

package credentials

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The relay's login half (08-implementation-plan-credential-login.md, P51, first half) against the
// login stand-in (internal/tools/loginstandin) and a stepped clock. Nothing here prints the
// stand-in's link or a code: a failure names lengths and states only.

var (
	relayStandinOnce sync.Once
	relayStandinPath string
	relayStandinErr  error
)

func relayStandin(t *testing.T) string {
	t.Helper()
	relayStandinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "broodforge-loginstandin-")
		if err != nil {
			relayStandinErr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "github.com/jasondorjeshort/broodforge/internal/tools/loginstandin")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			relayStandinErr = errors.New(err.Error() + ": " + string(out))
			return
		}
		// loginstandin, or loginstandin.exe on Windows: the one file go build wrote.
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			relayStandinErr = errors.New("expected one file in " + dir)
			return
		}
		relayStandinPath = filepath.Join(dir, entries[0].Name())
	})
	if relayStandinErr != nil {
		t.Fatalf("build the login stand-in: %v", relayStandinErr)
	}
	return relayStandinPath
}

// steppedClock moves only when told; Advance runs the timers due, in time order.
type steppedClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*steppedTimer
}

type steppedTimer struct {
	c       *steppedClock
	at      time.Time
	f       func()
	stopped bool
}

func (c *steppedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *steppedClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &steppedTimer{c: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *steppedTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

func (c *steppedClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*steppedTimer
	keep := c.timers[:0]
	for _, t := range c.timers {
		switch {
		case t.stopped:
		case !t.at.After(c.now):
			t.stopped = true
			due = append(due, t)
		default:
			keep = append(keep, t)
		}
	}
	c.timers = keep
	c.mu.Unlock()
	sort.SliceStable(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })
	for _, t := range due {
		t.f()
	}
}

// relayWorld is one test's relay: the service over a fresh store with members 1001 to 1005, the
// same-account backend running the stand-in, and the stepped clock.
type relayWorld struct {
	t     *testing.T
	svc   *Service
	st    *store.Store
	relay *Relay
	clock *steppedClock
}

func newRelayWorld(t *testing.T) *relayWorld {
	t.Helper()
	svc, st, _ := newService(t)
	for _, u := range []string{"1002", "1003", "1004", "1005"} {
		if err := st.Write(func(tx *store.Tx) error {
			_, err := tx.Exec(`INSERT INTO registration (user_id, git_name, git_email, display_name, registered_at)
VALUES (?, 'B', 'b@example.com', 'B', '2026-10-16T00:00:00Z')`, store.Text(u))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := spawn.NewSameAccount(spawn.Config{Backend: spawn.NameSameAccount, EnginePath: relayStandin(t)})
	if err != nil {
		t.Fatal(err)
	}
	clock := &steppedClock{now: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)}
	w := &relayWorld{t: t, svc: svc, st: st, relay: NewRelay(svc, b, clock), clock: clock}
	w.relay.SetEnabled(true)
	t.Cleanup(func() {
		w.relay.CancelAll(ReasonShutdown)
		w.noLeak()
	})
	return w
}

// sub adds a subscription credential for user.
func (w *relayWorld) sub(user string) Record {
	w.t.Helper()
	r, err := w.svc.Add(KindSubscription, user, "s", nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// updates is a notify that queues every update.
type updates chan LoginUpdate

func newUpdates() updates { return make(updates, 16) }

func (u updates) notify(up LoginUpdate) { u <- up }

// next is the next update, failing after twenty seconds of real time.
func (u updates) next(t *testing.T) LoginUpdate {
	t.Helper()
	select {
	case up := <-u:
		return up
	case <-time.After(20 * time.Second):
		t.Fatal("no update from the relay")
	}
	return LoginUpdate{}
}

// link waits for the link update, checks its shape without printing it, and returns the nonce
// the update carries.
func (u updates) link(t *testing.T) string {
	t.Helper()
	up := u.next(t)
	if up.Kind != UpdateLink || !strings.HasPrefix(up.Link, "https://example.invalid/authorize?") || strings.ContainsAny(up.Link, " \n") ||
		len(up.Nonce) != 16 {
		t.Fatalf("want the link: kind %s, link of %d bytes, nonce of %d, reason %q", up.Kind, len(up.Link), len(up.Nonce), up.Reason)
	}
	return up.Nonce
}

// failed waits for a failed update with reason.
func (u updates) failed(t *testing.T, reason string) LoginUpdate {
	t.Helper()
	up := u.next(t)
	if up.Kind != UpdateFailed || up.Reason != reason || up.Link != "" || len(up.Nonce) != 16 {
		t.Fatalf("want failed %s: kind %s reason %q link of %d bytes, nonce of %d", reason, up.Kind, up.Reason, len(up.Link), len(up.Nonce))
	}
	return up
}

// waitPending waits until the one pending timer is the bound d from now on the clock.
func (w *relayWorld) waitPending(d time.Duration) {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		w.clock.mu.Lock()
		var live []time.Time
		for _, t := range w.clock.timers {
			if !t.stopped {
				live = append(live, t.at)
			}
		}
		want := w.clock.now.Add(d)
		w.clock.mu.Unlock()
		if len(live) == 1 && live[0].Equal(want) {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("pending timers %v, want one at %v", live, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitRunning waits until n engine children are alive.
func (w *relayWorld) waitRunning(n int32) {
	w.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for w.relay.running.Load() != n {
		if time.Now().After(deadline) {
			w.t.Fatalf("children alive %d, want %d", w.relay.running.Load(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *relayWorld) state(id string) string {
	if s := w.relay.State(id); s != nil {
		return s.State
	}
	return ""
}

func (w *relayWorld) status(id string) string {
	w.t.Helper()
	r, err := Show(w.st, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return r.Status
}

// rows is the credential-login rows as `<phase> <actor> <reason>`.
func (w *relayWorld) rows() []string {
	w.t.Helper()
	evs, err := audit.Query(w.st, audit.Filter{Kinds: []audit.Kind{audit.KindCredentialLogin}})
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		var d map[string]string
		if err := json.Unmarshal(e.Details, &d); err != nil {
			w.t.Fatal(err)
		}
		if d["route"] != "relay" || d["id"] == "" {
			w.t.Errorf("row details %s", e.Details)
		}
		out = append(out, strings.TrimSpace(string(e.Phase)+" "+e.Actor+" "+d["reason"]))
	}
	return out
}

func (w *relayWorld) wantRows(want ...string) {
	w.t.Helper()
	if got := w.rows(); strings.Join(got, "; ") != strings.Join(want, "; ") {
		w.t.Errorf("credential-login rows %q, want %q", got, want)
	}
}

// noLeak: no audit row of any kind, the action-refused rows included, holds the link's host, a
// code or the engine's words.
func (w *relayWorld) noLeak() {
	w.t.Helper()
	evs, err := audit.Query(w.st, audit.Filter{})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, e := range evs {
		line, _ := e.MarshalJSON()
		for _, bad := range []string{"example.invalid", "good-code", "bad-code", "Invalid code", "zz-distinct-bad-code-zz", "https://"} {
			if strings.Contains(string(line), bad) {
				w.t.Errorf("audit row %d (%s) holds %q", e.Seq, e.Kind, bad)
			}
		}
	}
}

func touch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestRelayHappyPath: starting, waiting-code, finishing, then none; the credential usable; the
// rows attempted then done, the member the actor.
func TestRelayHappyPath(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	u := newUpdates()
	nonce, err := w.relay.Start("1001", r.ID, u.notify)
	if err != nil || len(nonce) != 16 {
		t.Fatalf("Start: nonce of %d bytes, %v", len(nonce), err)
	}
	if s := w.state(r.ID); s != StateStarting && s != StateWaitingCode {
		t.Errorf("after Start: state %q", s)
	}
	if got := u.link(t); got != nonce {
		t.Error("the link update's nonce is not Start's")
	}
	s := w.relay.State(r.ID)
	if s == nil || s.State != StateWaitingCode || s.User != "1001" || !s.ExpiresAt.Equal(w.clock.Now().Add(CodeTimeout)) {
		t.Fatalf("waiting: %+v", s)
	}
	if err := w.relay.Submit("1001", r.ID, nonce, "good-code"); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if s := w.state(r.ID); s != StateFinishing && s != "" {
		t.Errorf("after Submit: state %q", s)
	}
	if up := u.next(t); up.Kind != UpdateDone {
		t.Fatalf("want done: %s %q", up.Kind, up.Reason)
	}
	if s := w.state(r.ID); s != "" {
		t.Errorf("after done: state %q", s)
	}
	if got := w.status(r.ID); got != StatusUsable {
		t.Errorf("status %s", got)
	}
	w.wantRows("attempted 1001", "done 1001")
	if err := w.relay.Submit("1001", r.ID, nonce, "good-code"); code(err) != CodeRelayEnded {
		t.Errorf("a second Submit: %v", err)
	}
	w.waitRunning(0)
}

// TestRelayFailures: bad-code (exit, the engine's line), an exit 0 without the marker (status),
// hang (timeout at sixty seconds, the child gone), no link (no-link at thirty), no code (no-code
// at ten minutes); each leaves the status needs-login and writes attempted then failed.
func TestRelayFailures(t *testing.T) {
	t.Run("bad-code", func(t *testing.T) {
		w := newRelayWorld(t)
		r := w.sub("1001")
		u := newUpdates()
		nonce, err := w.relay.Start("1001", r.ID, u.notify)
		if err != nil {
			t.Fatal(err)
		}
		u.link(t)
		if err := w.relay.Submit("1001", r.ID, nonce, "bad-code"); err != nil {
			t.Fatal(err)
		}
		if up := u.failed(t, ReasonExit); up.EngineLine != "Invalid code" {
			t.Errorf("engine line of %d bytes", len(up.EngineLine))
		}
		if w.status(r.ID) != StatusNeedsLogin {
			t.Error("bad-code changed the status")
		}
		w.wantRows("attempted 1001", "failed 1001 exit")
	})
	t.Run("status", func(t *testing.T) {
		w := newRelayWorld(t)
		r := w.sub("1001")
		touch(t, r.StoreRef, "standin-no-marker")
		u := newUpdates()
		nonce, err := w.relay.Start("1001", r.ID, u.notify)
		if err != nil {
			t.Fatal(err)
		}
		u.link(t)
		if err := w.relay.Submit("1001", r.ID, nonce, "good-code"); err != nil {
			t.Fatal(err)
		}
		if up := u.failed(t, ReasonStatus); up.EngineLine != "" {
			t.Errorf("status failure carries an engine line of %d bytes", len(up.EngineLine))
		}
		if w.status(r.ID) != StatusNeedsLogin {
			t.Error("an unconfirmed exit changed the status")
		}
		w.wantRows("attempted 1001", "failed 1001 status")
	})
	t.Run("timeout", func(t *testing.T) {
		w := newRelayWorld(t)
		r := w.sub("1001")
		u := newUpdates()
		nonce, err := w.relay.Start("1001", r.ID, u.notify)
		if err != nil {
			t.Fatal(err)
		}
		u.link(t)
		if err := w.relay.Submit("1001", r.ID, nonce, "hang"); err != nil {
			t.Fatal(err)
		}
		w.waitPending(ExitTimeout)
		w.clock.Advance(ExitTimeout - time.Second)
		if w.state(r.ID) != StateFinishing {
			t.Errorf("before sixty seconds: state %q", w.state(r.ID))
		}
		w.clock.Advance(time.Second)
		u.failed(t, ReasonTimeout)
		w.waitRunning(0)
		w.wantRows("attempted 1001", "failed 1001 timeout")
	})
	t.Run("no-link", func(t *testing.T) {
		w := newRelayWorld(t)
		r := w.sub("1001")
		touch(t, r.StoreRef, "standin-no-link")
		u := newUpdates()
		if _, err := w.relay.Start("1001", r.ID, u.notify); err != nil {
			t.Fatal(err)
		}
		if s := w.relay.State(r.ID); s == nil || s.State != StateStarting || !s.ExpiresAt.Equal(w.clock.Now().Add(LinkTimeout)) {
			t.Fatalf("starting: %+v", s)
		}
		w.waitPending(LinkTimeout)
		w.clock.Advance(LinkTimeout)
		u.failed(t, ReasonNoLink)
		w.waitRunning(0)
		w.wantRows("attempted 1001", "failed 1001 no-link")
	})
	t.Run("no-code", func(t *testing.T) {
		w := newRelayWorld(t)
		r := w.sub("1001")
		u := newUpdates()
		if _, err := w.relay.Start("1001", r.ID, u.notify); err != nil {
			t.Fatal(err)
		}
		u.link(t)
		w.waitPending(CodeTimeout)
		w.clock.Advance(CodeTimeout - time.Second)
		if w.state(r.ID) != StateWaitingCode {
			t.Errorf("before ten minutes: state %q", w.state(r.ID))
		}
		w.clock.Advance(time.Second)
		u.failed(t, ReasonNoCode)
		w.waitRunning(0)
		if w.status(r.ID) != StatusNeedsLogin {
			t.Error("no-code changed the status")
		}
		w.wantRows("attempted 1001", "failed 1001 no-code")
	})
}

// TestRelayCodes: a code with a newline is bad-args and writes nothing to the child, which keeps
// waiting; the distinctive bad code then fails exit; a stale nonce and another member's Submit
// are refused, and no refusal's text quotes what was typed.
func TestRelayCodes(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	u := newUpdates()
	nonce, err := w.relay.Start("1001", r.ID, u.notify)
	if err != nil {
		t.Fatal(err)
	}
	u.link(t)
	for _, c := range []string{"zz-distinct\nbad", "", "   ", strings.Repeat("x", MaxCode+1), "a\x00b"} {
		err := w.relay.Submit("1001", r.ID, nonce, c)
		if code(err) != CodeBadArgs || (len(c) > 2 && strings.Contains(err.Error(), c[:3])) {
			t.Errorf("code of %d bytes: %v", len(c), err)
		}
	}
	if w.state(r.ID) != StateWaitingCode {
		t.Errorf("after bad-args: state %q", w.state(r.ID))
	}
	if err := w.relay.Submit("1001", r.ID, "0000000000000000", "zz-distinct-bad-code-zz"); code(err) != CodeRelayEnded {
		t.Errorf("stale nonce: %v", err)
	}
	if err := w.relay.Submit("1002", r.ID, nonce, "zz-distinct-bad-code-zz"); code(err) != CodeNotYours {
		t.Errorf("another member: %v", err)
	}
	if err := w.relay.Submit("1001", r.ID, nonce, "zz-distinct-bad-code-zz"); err != nil {
		t.Fatal(err)
	}
	u.failed(t, ReasonExit)
	w.wantRows("attempted 1001", "failed 1001 exit")
}

// TestRelayWho: a credential of another member is not-yours; an API key, a removed subscription
// and an unknown id are the service's refusals; none starts anything or writes a row.
func TestRelayWho(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	api, err := w.svc.Add(KindAPIKey, "1001", "k", []byte("scratch"))
	if err != nil {
		t.Fatal(err)
	}
	gone := w.sub("1001")
	if _, err := w.svc.Remove(gone.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ user, id, code string }{
		{"1002", r.ID, CodeNotYours}, {"1001", api.ID, CodeNotSubscription}, {"1001", gone.ID, CodeRemoved},
		{"1001", "cred-nope", CodeUnknownCredential},
	} {
		if _, err := w.relay.Start(c.user, c.id, newUpdates().notify); code(err) != c.code {
			t.Errorf("Start(%s, %s): %v, want %s", c.user, c.id, err, c.code)
		}
	}
	w.wantRows()
	if w.relay.running.Load() != 0 {
		t.Error("a refused Start left a child")
	}
}

// TestRelayHeld: the held Linux backend refuses preflight-backend: held and an unset engine path
// spawn-failed, each before any row, with no update and nothing left in flight.
func TestRelayHeld(t *testing.T) {
	w := newRelayWorld(t)
	unset, err := spawn.NewSameAccount(spawn.Config{Backend: spawn.NameSameAccount})
	if err != nil {
		t.Fatal(err)
	}
	r := w.sub("1001")
	for _, c := range []struct {
		backend spawn.Backend
		code    string
	}{{spawn.LinuxSudoBwrap{}, spawn.CodeBackendHeld}, {unset, spawn.CodeSpawnFailed}} {
		w.relay.backend = c.backend
		u := newUpdates()
		if _, err := w.relay.Start("1001", r.ID, u.notify); code(err) != c.code {
			t.Fatalf("Start on %s: %v, want %s", c.backend.Name(), err, c.code)
		}
		select {
		case up := <-u:
			t.Errorf("an update after a refused Start: %s", up.Kind)
		default:
		}
		if w.relay.State(r.ID) != nil {
			t.Error("a login is left in flight")
		}
	}
	w.wantRows()
}

// TestRelayStartAfterShutdown: once CancelAll(ReasonShutdown) has run, the relay is closed for
// good: a Start is refused shutting-down, starts no child and writes no row, and SetEnabled does
// not reopen it.
func TestRelayStartAfterShutdown(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	w.relay.CancelAll(ReasonShutdown)
	if _, err := w.relay.Start("1001", r.ID, newUpdates().notify); code(err) != CodeShuttingDown {
		t.Fatalf("Start after the shutdown: %v", err)
	}
	w.relay.SetEnabled(true)
	if _, err := w.relay.Start("1001", r.ID, newUpdates().notify); code(err) != CodeShuttingDown {
		t.Errorf("Start after the shutdown and SetEnabled(true): %v", err)
	}
	if w.relay.running.Load() != 0 || w.relay.State(r.ID) != nil {
		t.Error("a Start after the shutdown left a child or a login")
	}
	w.wantRows()
}

// TestRelayOff: off (SetEnabled(false), or CancelAll(ReasonRelayOff) at a reload), a Start is
// refused relay-off and starts nothing; on again, it starts.
func TestRelayOff(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	w.relay.SetEnabled(false)
	if _, err := w.relay.Start("1001", r.ID, newUpdates().notify); code(err) != CodeRelayOff {
		t.Errorf("Start while off: %v", err)
	}
	w.relay.SetEnabled(true)
	w.relay.CancelAll(ReasonRelayOff)
	if _, err := w.relay.Start("1001", r.ID, newUpdates().notify); code(err) != CodeRelayOff {
		t.Errorf("Start after CancelAll(relay-off): %v", err)
	}
	if w.relay.running.Load() != 0 {
		t.Error("a refused Start left a child")
	}
	w.wantRows()
	w.relay.SetEnabled(true)
	u := newUpdates()
	if _, err := w.relay.Start("1001", r.ID, u.notify); err != nil {
		t.Fatalf("Start on again: %v", err)
	}
	u.link(t)
}

// TestRelayRecord: a sign-in auth status confirms but that cannot be recorded (the credential
// removed meanwhile) fails with its own reason, record, the recording's error in the row.
func TestRelayRecord(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	u := newUpdates()
	nonce, err := w.relay.Start("1001", r.ID, u.notify)
	if err != nil {
		t.Fatal(err)
	}
	u.link(t)
	if _, err := w.svc.Remove(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.relay.Submit("1001", r.ID, nonce, "good-code"); err != nil {
		t.Fatal(err)
	}
	u.failed(t, ReasonRecord)
	w.wantRows("attempted 1001", "failed 1001 record")
	evs, err := audit.Query(w.st, audit.Filter{Kinds: []audit.Kind{audit.KindCredentialLogin}})
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]string
	if err := json.Unmarshal(evs[len(evs)-1].Details, &d); err != nil || d["error"] != "removed: "+r.ID+" is removed" {
		t.Errorf("the record row's details: %s", evs[len(evs)-1].Details)
	}
}

// TestRelayCodeLength: the bound counts characters, so 1024 two-byte characters are taken (and
// the stand-in refuses them, exit) while 1025 are bad-args.
func TestRelayCodeLength(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	u := newUpdates()
	nonce, err := w.relay.Start("1001", r.ID, u.notify)
	if err != nil {
		t.Fatal(err)
	}
	u.link(t)
	if err := w.relay.Submit("1001", r.ID, nonce, strings.Repeat("é", MaxCode+1)); code(err) != CodeBadArgs {
		t.Errorf("1025 characters: %v", err)
	}
	if err := w.relay.Submit("1001", r.ID, nonce, strings.Repeat("é", MaxCode)); err != nil {
		t.Errorf("1024 characters of 2048 bytes: %v", err)
	}
	u.failed(t, ReasonExit)
}

// TestRelayReplacedAndBusy: a second Start by the same member replaces the first, whose child is
// gone; a member who is one of four in flight replaces their own, not relay-busy; a fifth member
// is relay-busy; CancelAll ends the rest with its reason.
func TestRelayReplacedAndBusy(t *testing.T) {
	w := newRelayWorld(t)
	first := w.sub("1001")
	u1 := newUpdates()
	nonce1, err := w.relay.Start("1001", first.ID, u1.notify)
	if err != nil {
		t.Fatal(err)
	}
	u1.link(t)
	second := w.sub("1001")
	u2 := newUpdates()
	if _, err := w.relay.Start("1001", second.ID, u2.notify); err != nil {
		t.Fatal(err)
	}
	u1.failed(t, ReasonReplaced)
	if w.relay.State(first.ID) != nil {
		t.Error("the replaced login is still in flight")
	}
	if err := w.relay.Submit("1001", first.ID, nonce1, "good-code"); code(err) != CodeRelayEnded {
		t.Errorf("Submit to the replaced login: %v", err)
	}
	u2.link(t)
	w.waitRunning(1)

	ups := map[string]updates{"1001": u2}
	for _, user := range []string{"1002", "1003", "1004"} {
		ups[user] = newUpdates()
		if _, err := w.relay.Start(user, w.sub(user).ID, ups[user].notify); err != nil {
			t.Fatalf("Start for %s: %v", user, err)
		}
		ups[user].link(t)
	}
	w.waitRunning(4)
	u3 := newUpdates()
	if _, err := w.relay.Start("1001", second.ID, u3.notify); err != nil {
		t.Fatalf("one of four replacing their own: %v", err)
	}
	u2.failed(t, ReasonReplaced)
	ups["1001"] = u3
	u3.link(t)
	if _, err := w.relay.Start("1005", w.sub("1005").ID, newUpdates().notify); code(err) != CodeRelayBusy {
		t.Errorf("a fifth member: %v", err)
	}
	w.waitRunning(4)

	w.relay.CancelAll(ReasonRelayOff)
	for _, user := range []string{"1001", "1002", "1003", "1004"} {
		ups[user].failed(t, ReasonRelayOff)
	}
	w.waitRunning(0)
	got := w.rows()
	attempted, failed := 0, map[string]int{}
	for _, r := range got {
		f := strings.Fields(r)
		switch f[0] {
		case "attempted":
			attempted++
		case "failed":
			failed[f[2]]++
		}
	}
	if attempted != 6 || failed["replaced"] != 2 || failed["relay-off"] != 4 || len(got) != 12 {
		t.Errorf("rows %q", got)
	}
}

// TestRelayCancel: the caller's Cancel ends the login it names (dm-refused); another nonce is
// nothing.
func TestRelayCancel(t *testing.T) {
	w := newRelayWorld(t)
	r := w.sub("1001")
	u := newUpdates()
	nonce, err := w.relay.Start("1001", r.ID, u.notify)
	if err != nil {
		t.Fatal(err)
	}
	u.link(t)
	w.relay.Cancel(r.ID, "0000000000000000", ReasonDMRefused)
	if w.state(r.ID) != StateWaitingCode {
		t.Fatalf("another nonce cancelled it: %q", w.state(r.ID))
	}
	w.relay.Cancel(r.ID, nonce, ReasonDMRefused)
	u.failed(t, ReasonDMRefused)
	w.waitRunning(0)
	w.wantRows("attempted 1001", "failed 1001 dm-refused")
}

// TestRelayLineSink: the first https:// token is the link, sent once; the last line is the last
// non-empty one holding no URL, its control sequences gone, cut to MaxEngineLine bytes.
func TestRelayLineSink(t *testing.T) {
	s := &lineSink{link: make(chan string, 1)}
	_, _ = s.Write([]byte("Welcome\r\n\x1b[1mOpen\x1b[0m: https://example.invalid/a?b=c\nhttps://example.invalid/second\n"))
	if got := <-s.link; got != "https://example.invalid/a?b=c" {
		t.Errorf("link of %d bytes", len(got))
	}
	select {
	case <-s.link:
		t.Error("a second link")
	default:
	}
	if got := s.lastLine(); got != "Welcome" {
		t.Errorf("last line %q", got)
	}
	_, _ = s.Write([]byte("progress 1\rprogress 2\n\n  \nError: \x1b[31mbad\x1b[0m"))
	s.flush()
	if got := s.lastLine(); got != "Error: bad" {
		t.Errorf("last line %q", got)
	}
	_, _ = s.Write([]byte(strings.Repeat("é", 150) + "\n"))
	if got := s.lastLine(); len(got) != MaxEngineLine || got != strings.Repeat("é", 100) {
		t.Errorf("cut line of %d bytes", len(got))
	}
}
