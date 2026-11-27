// SPDX-License-Identifier: GPL-3.0-or-later

package credentials

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The direct-message login relay's login half (ADR 0022, Amendments from the login relay's
// build; 05-debug-interface-credentials.md, The login relay): one Relay per bot, in memory only.
// It runs the engine's `auth login` for a member's own subscription credential on three pipes
// through the spawn backend, hands the sign-in link to its caller once (notify), writes the code
// it is given to the child's stdin, confirms the exit with `auth status`, and records the
// credential usable. The link and the code are kept nowhere: the link leaves the relay in the one
// LoginUpdate and is dropped, the code goes from Submit to the child's stdin; neither is audited,
// logged or written to a file, and no refusal here quotes what was typed. The engine's last line
// is kept only to go with a failed exit, cut to MaxEngineLine bytes, and never holds a URL.
// Whether the relay is on (relay.loginByDirectMessage) is the caller's to read when a login
// starts; the relay itself has no switch.

// The relay's refusals besides the service's.
const (
	CodeNotYours   = "not-yours"   // a credential, or a login, of another member
	CodeRelayBusy  = "relay-busy"  // MaxInFlight others are in flight
	CodeRelayEnded = "relay-ended" // no login in flight for that credential and nonce
	CodeBadArgs    = "bad-args"    // a code that is empty, too long or holds a control character
	// CodeRelayOff refuses a Start while relay.loginByDirectMessage is off; CodeShuttingDown one
	// after the stop has closed the relay.
	CodeRelayOff     = "relay-off"
	CodeShuttingDown = "shutting-down"
)

// Bounds (ADR 0022, Amendments from the login relay's build, Bounds); the status check's thirty
// seconds are spawn.EngineLoginStatus's own.
const (
	LinkTimeout = 30 * time.Second // from the start to the engine's link
	CodeTimeout = 10 * time.Minute // from the link to the code
	ExitTimeout = 60 * time.Second // from the code to the engine's exit
	MaxInFlight = 4                // logins in flight per instance
	MaxCode     = 1024             // characters of a code
	// MaxEngineLine bounds the engine's last line that goes with a failed exit.
	MaxEngineLine = 200
)

// Login states (State's), in order; a login that has ended has none.
const (
	StateStarting    = "starting"
	StateWaitingCode = "waiting-code"
	StateFinishing   = "finishing"
)

// The reasons a relayed login fails: the credential-login row's details.reason and
// LoginUpdate.Reason.
const (
	ReasonNoLink    = "no-link"    // no link within LinkTimeout
	ReasonNoCode    = "no-code"    // no code within CodeTimeout
	ReasonExit      = "exit"       // the engine exited non-zero, or before the code
	ReasonStatus    = "status"     // exit 0 that auth status did not confirm
	ReasonRecord    = "record"     // auth status confirmed it, but recording usable failed
	ReasonTimeout   = "timeout"    // no exit within ExitTimeout of the code
	ReasonReplaced  = "replaced"   // the member started a newer login
	ReasonDMRefused = "dm-refused" // the caller could not send the direct message (Discord 50007)
	ReasonRelayOff  = "relay-off"  // a reload left relay.loginByDirectMessage false
	ReasonShutdown  = "shutdown"   // the bot stopped
)

// UpdateKind is what a LoginUpdate tells.
type UpdateKind string

const (
	// UpdateLink carries the link, once per login: the one time the link leaves the relay.
	UpdateLink UpdateKind = "link"
	// UpdateDone: the credential is recorded usable.
	UpdateDone UpdateKind = "done"
	// UpdateFailed carries the reason, and for ReasonExit the engine's last line.
	UpdateFailed UpdateKind = "failed"
)

// LoginUpdate is one change of a login, given to Start's notify on the relay's own goroutine.
// Nonce is the login's, on every update (notify may run before Start has returned it). Link is
// UpdateLink's alone; Reason and EngineLine are UpdateFailed's, EngineLine only for ReasonExit
// and then possibly empty. The caller keeps the link no longer than it takes to send it, and
// masks EngineLine before it shows it.
type LoginUpdate struct {
	Kind       UpdateKind
	Nonce      string
	Link       string
	Reason     string
	EngineLine string
}

// LoginState is a login in flight as `credential show --json` shows it: its state, the member
// it belongs to, when it started and when its current bound runs out.
type LoginState struct {
	State     string
	User      string
	StartedAt time.Time
	ExpiresAt time.Time
}

// Clock is the relay's injected clock: the wall clock in the bot, a stepped one in tests.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f on its own goroutine once d has passed.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a pending AfterFunc; Stop reports whether it stopped the call.
type Timer interface {
	Stop() bool
}

type realClock struct{}

func (realClock) Now() time.Time                            { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Relay is the bot's login relay.
type Relay struct {
	svc     *Service
	backend spawn.Backend
	clock   Clock

	mu     sync.Mutex
	logins map[string]*login // by member: one login each
	// enabled is relay.loginByDirectMessage as the bot runs it (SetEnabled); closed is set by
	// CancelAll(ReasonShutdown) for good. Start admits a login only while enabled and not closed.
	enabled, closed bool
	// running counts the engine children alive, for the tests' "the child is gone".
	running atomic.Int32
}

// NewRelay is the bot's relay over its credential service and spawn backend, off until
// SetEnabled(true); a nil clock is the wall clock.
func NewRelay(svc *Service, b spawn.Backend, clock Clock) *Relay {
	if clock == nil {
		clock = realClock{}
	}
	return &Relay{svc: svc, backend: b, clock: clock, logins: map[string]*login{}}
}

// login is one relayed login. The fields after mu's comment are guarded by Relay.mu.
type login struct {
	id, user, nonce, dir string
	notify               func(LoginUpdate)
	code                 chan string   // Submit's code, buffered one
	ended                chan struct{} // closed by end: the login is over, its child to be killed
	done                 chan struct{} // closed when the login's goroutine has finished

	// Relay.mu:
	state     string
	startedAt time.Time
	expiresAt time.Time
	reason    string // why it ended; "" while in flight, and for a login that is done
	over      bool   // ended has been closed
}

// end closes the login with reason unless it is over already; the caller holds Relay.mu.
func (l *login) end(reason string) {
	if l.over {
		return
	}
	l.over, l.reason = true, reason
	close(l.ended)
}

// SetEnabled switches the relay on or off as relay.loginByDirectMessage says: serve at its start,
// config reload at each reload (off before it cancels the logins in flight). Off, Start refuses
// relay-off and starts nothing.
func (r *Relay) SetEnabled(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabled = on
}

// Start begins a relayed login of credential id for user and returns its nonce, the token a
// button and a form carry so that only this login's answers reach it. In order: the credential
// must be a subscription that is not removed (CheckSubscription's refusals, unknown-credential)
// and user's (not-yours); the relay must be on (relay-off) and not closed by the stop
// (shutting-down), checked under the lock that admits the login, so a reload or a stop that has
// begun lets no login in after it; user's earlier login is ended (replaced) and its child gone
// before the new one starts; MaxInFlight others in flight is relay-busy; then the engine's `auth
// login`, and once it runs the credential-login row, phase attempted. A child the backend
// refuses to start (a *spawn.Error: the held Linux backend's preflight-backend: held,
// spawn-failed) is returned as the backend's refusal and writes no row.
//
// notify receives every later update on the relay's goroutine, and may be called before Start
// returns: each update carries the nonce, so the caller needs nothing from Start's return inside
// it. notify may call Cancel, never Start or CancelAll.
func (r *Relay) Start(user, id string, notify func(LoginUpdate)) (string, error) {
	rec, err := Show(r.svc.st, id)
	if err != nil {
		return "", err
	}
	if err := CheckSubscription(rec); err != nil {
		return "", err
	}
	if rec.User == "" || rec.User != user {
		return "", &Error{CodeNotYours, id + " is not one of your credentials"}
	}
	nonce, err := newNonce()
	if err != nil {
		return "", err
	}
	now := r.clock.Now()
	l := &login{id: id, user: user, nonce: nonce, dir: rec.StoreRef, notify: notify, code: make(chan string, 1),
		ended: make(chan struct{}), done: make(chan struct{}), state: StateStarting, startedAt: now,
		expiresAt: now.Add(LinkTimeout)}
	r.mu.Lock()
	switch {
	case r.closed:
		r.mu.Unlock()
		return "", &Error{CodeShuttingDown, "the bot is stopping"}
	case !r.enabled:
		r.mu.Unlock()
		return "", &Error{CodeRelayOff, "sign-in by direct message is off on this host"}
	}
	old := r.logins[user]
	if old != nil {
		old.end(ReasonReplaced)
		delete(r.logins, user)
	}
	if len(r.logins) >= MaxInFlight {
		r.mu.Unlock()
		waitDone(old)
		return "", &Error{CodeRelayBusy, "too many sign-ins are running on this host"}
	}
	r.logins[user] = l
	r.mu.Unlock()
	waitDone(old)

	ctx, cancel := context.WithCancel(context.Background())
	stdinR, stdinW := io.Pipe()
	started := make(chan struct{})
	sink := &lineSink{link: make(chan string, 1)}
	exited := make(chan error, 1)
	r.running.Add(1)
	go func() {
		err := r.backend.EngineLogin(ctx, l.dir, &startSignal{r: stdinR, started: started}, sink, sink)
		r.running.Add(-1)
		exited <- err
	}()
	// abandon ends a login that never got going: nothing in flight, nothing for run to do.
	abandon := func() {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		r.mu.Lock()
		l.end(ReasonExit)
		l.state = ""
		r.mu.Unlock()
		r.forget(l)
		close(l.done)
	}
	select {
	case <-started:
	case err := <-exited:
		// The backend's refusal is a *spawn.Error; anything else is the exit of a child that
		// ran (and exited at once), for run to read.
		var se *spawn.Error
		if errors.As(err, &se) {
			abandon()
			return "", &Error{se.Code, se.Message}
		}
		exited <- err
	}
	if err := r.appendRow(l, audit.PhaseAttempted, "", ""); err != nil {
		abandon()
		<-exited // the child, killed by abandon's cancel, is gone before Start answers
		return "", err
	}
	go r.run(l, ctx, cancel, stdinR, stdinW, sink, exited)
	return nonce, nil
}

// waitDone waits for an ended login's goroutine, so its child is gone; bounded, since the
// child's kill has its own bound (spawn's WaitDelay).
func waitDone(l *login) {
	if l == nil {
		return
	}
	select {
	case <-l.done:
	case <-time.After(15 * time.Second):
	}
}

// run drives one login from its start to its end, on its own goroutine.
func (r *Relay) run(l *login, ctx context.Context, cancel context.CancelFunc, stdinR *io.PipeReader, stdinW *io.PipeWriter,
	sink *lineSink, exited <-chan error) {
	defer close(l.done)
	reason, engineLine, exitedSeen := r.drive(l, stdinW, sink, exited)
	// Every end kills the child: a done login's has exited already.
	cancel()
	_ = stdinR.Close()
	_ = stdinW.Close()
	if !exitedSeen {
		select {
		case <-exited:
		case <-time.After(15 * time.Second):
		}
	}
	r.finish(l, reason, engineLine)
}

// drive is the login's three states; it returns the reason it failed ("" for a confirmed
// sign-in), the engine's last line for ReasonExit, and whether the child's exit was seen.
func (r *Relay) drive(l *login, stdinW *io.PipeWriter, sink *lineSink, exited <-chan error) (string, string, bool) {
	// starting: the link within LinkTimeout.
	expired, t := r.after(LinkTimeout)
	var link string
	select {
	case link = <-sink.link:
		t.Stop()
	case <-exited:
		t.Stop()
		sink.flush()
		return ReasonExit, sink.lastLine(), true
	case <-expired:
		return ReasonNoLink, "", false
	case <-l.ended:
		t.Stop()
		return r.reasonOf(l), "", false
	}
	expired, t = r.after(CodeTimeout)
	r.mu.Lock()
	if l.over {
		r.mu.Unlock()
		t.Stop()
		return l.reason, "", false
	}
	l.state, l.expiresAt = StateWaitingCode, r.clock.Now().Add(CodeTimeout)
	r.mu.Unlock()
	l.notify(LoginUpdate{Kind: UpdateLink, Nonce: l.nonce, Link: link})
	link = ""

	// waiting-code: the code within CodeTimeout.
	select {
	case code := <-l.code:
		t.Stop()
		// The child's stdin stays open after the code, as C25's runs had it; a write the child
		// never reads ends when stdinR is closed at the end.
		go func() { _, _ = io.WriteString(stdinW, code+"\n") }()
	case <-exited:
		t.Stop()
		sink.flush()
		return ReasonExit, sink.lastLine(), true
	case <-expired:
		return ReasonNoCode, "", false
	case <-l.ended:
		t.Stop()
		return r.reasonOf(l), "", false
	}

	// finishing: the exit within ExitTimeout, then auth status.
	expired, t = r.after(ExitTimeout)
	select {
	case err := <-exited:
		t.Stop()
		sink.flush()
		if err != nil {
			return ReasonExit, sink.lastLine(), true
		}
	case <-expired:
		return ReasonTimeout, "", false
	case <-l.ended:
		t.Stop()
		return r.reasonOf(l), "", false
	}
	if err := r.backend.EngineLoginStatus(l.dir); err != nil {
		return ReasonStatus, "", true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if l.over { // ended while the status ran: the end stands, nothing is recorded
		return l.reason, "", true
	}
	return "", "", true
}

func (r *Relay) reasonOf(l *login) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return l.reason
}

// after is a channel closed once d has passed on the relay's clock, and its timer.
func (r *Relay) after(d time.Duration) (<-chan struct{}, Timer) {
	ch := make(chan struct{})
	var once sync.Once
	t := r.clock.AfterFunc(d, func() { once.Do(func() { close(ch) }) })
	return ch, t
}

// finish records a login's end: done (reason "") marks the credential usable with the row of
// phase done; anything else writes the row of phase failed with the reason. Then notify.
func (r *Relay) finish(l *login, reason, engineLine string) {
	r.mu.Lock()
	if reason != "" {
		l.end(reason)
	} else if !l.over {
		l.over = true
		close(l.ended)
	}
	l.state = ""
	r.mu.Unlock()
	r.forget(l)
	errText := ""
	if reason == "" {
		_, err := r.svc.loginDone(l.id, l.user, routeRelay, audit.PhaseDone)
		if err == nil {
			l.notify(LoginUpdate{Kind: UpdateDone, Nonce: l.nonce})
			return
		}
		// Signed in but not recorded (the credential removed meanwhile, the store failing): its
		// own reason, the error kept in the row. The error is the service's or the store's, about
		// the record; it holds no link, code or engine output.
		reason, errText = ReasonRecord, oneLine(err.Error())
	}
	_ = r.appendRow(l, audit.PhaseFailed, reason, errText)
	if reason != ReasonExit {
		engineLine = ""
	}
	l.notify(LoginUpdate{Kind: UpdateFailed, Nonce: l.nonce, Reason: reason, EngineLine: engineLine})
}

// oneLine is s on one line, for a row's details.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// forget drops l from the map when it is still the member's login.
func (r *Relay) forget(l *login) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logins[l.user] == l {
		delete(r.logins, l.user)
	}
}

// appendRow writes a credential-login row of the relay: actor the member, details {"id",
// "route":"relay"} and, when failed, "reason", and for ReasonRecord "error", the recording's
// error. Never the link, the code or the engine's words.
func (r *Relay) appendRow(l *login, phase audit.Phase, reason, errText string) error {
	details, err := json.Marshal(struct {
		ID     string `json:"id"`
		Route  string `json:"route"`
		Reason string `json:"reason,omitempty"`
		Error  string `json:"error,omitempty"`
	}{l.id, routeRelay, reason, errText})
	if err != nil {
		return err
	}
	return r.svc.st.Write(func(tx *store.Tx) error {
		_, err := r.svc.aud.Append(tx, audit.Event{Kind: audit.KindCredentialLogin, Phase: phase, Actor: l.user,
			Registration: l.user, Details: details})
		return err
	})
}

// Submit hands the code of the form to the login of credential id that nonce names: user must
// be its member (not-yours), and it must be waiting for the code (relay-ended otherwise, a login
// that ended or never was). A code that is empty, over MaxCode characters or holds a control character
// is bad-args, with a fixed sentence that never quotes it, and the login keeps waiting. The code
// and a newline go to the child's stdin; the state is then finishing.
func (r *Relay) Submit(user, id, nonce, code string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var l *login
	for _, c := range r.logins {
		if c.id == id {
			l = c
			break
		}
	}
	if l == nil || l.over {
		return &Error{CodeRelayEnded, "this sign-in has ended"}
	}
	if l.user != user {
		return &Error{CodeNotYours, "this sign-in is another member's"}
	}
	if l.nonce != nonce || l.state != StateWaitingCode {
		return &Error{CodeRelayEnded, "this sign-in has ended"}
	}
	code = strings.TrimSpace(code)
	if code == "" || !utf8.ValidString(code) || utf8.RuneCountInString(code) > MaxCode || strings.IndexFunc(code, unicode.IsControl) >= 0 {
		return &Error{CodeBadArgs, "the code is 1 to 1024 characters on one line"}
	}
	select {
	case l.code <- code:
	default:
		return &Error{CodeRelayEnded, "this sign-in has ended"}
	}
	l.state, l.expiresAt = StateFinishing, r.clock.Now().Add(ExitTimeout)
	return nil
}

// Cancel ends the login of credential id that nonce names with reason (the caller's
// dm-refused); it does not wait for the child, so notify may call it. Another nonce, or no login,
// is nothing.
func (r *Relay) Cancel(id, nonce, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for user, l := range r.logins {
		if l.id == id && l.nonce == nonce {
			l.end(reason)
			delete(r.logins, user)
			return
		}
	}
}

// CancelAll ends every login in flight with reason (relay-off at a reload, shutdown at the
// stop) and waits until each child is gone and its row written. Under the same lock, relay-off
// switches the relay off (as SetEnabled(false)) and shutdown closes it for good, so no Start
// admitted after it slips past the cancel.
func (r *Relay) CancelAll(reason string) {
	r.mu.Lock()
	switch reason {
	case ReasonShutdown:
		r.closed = true
	case ReasonRelayOff:
		r.enabled = false
	}
	var all []*login
	for user, l := range r.logins {
		l.end(reason)
		delete(r.logins, user)
		all = append(all, l)
	}
	r.mu.Unlock()
	for _, l := range all {
		waitDone(l)
	}
}

// State is the login in flight for credential id, nil when there is none.
func (r *Relay) State(id string) *LoginState {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.logins {
		if l.id == id && !l.over && l.state != "" {
			return &LoginState{State: l.state, User: l.user, StartedAt: l.startedAt, ExpiresAt: l.expiresAt}
		}
	}
	return nil
}

// newNonce is 64 random bits in hex.
func newNonce() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// startSignal is the child's stdin: its first Read closes started. os/exec reads a stdin that is
// not a file only from the copying goroutine it starts once the process has started, so the
// first Read tells Start the child is running; a child that cannot start is never read for.
type startSignal struct {
	r       io.Reader
	started chan struct{}
	once    sync.Once
}

func (s *startSignal) Read(p []byte) (int, error) {
	s.once.Do(func() { close(s.started) })
	return s.r.Read(p)
}

// maxLine bounds the line the sink is reading; the rest of a longer line is dropped.
const maxLine = 4096

// csi is an ANSI control sequence, which a terminal program may print around its words.
var csi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// lineSink reads the child's stdout and stderr line by line: the first whitespace-bounded token
// starting https:// is the link, sent once on link; of the rest it keeps the last non-empty line
// alone, and never one holding a URL, so the link is never kept as the engine's last line.
type lineSink struct {
	mu      sync.Mutex
	partial []byte
	last    string
	found   bool
	link    chan string
}

func (s *lineSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range p {
		if b == '\n' {
			s.line()
			continue
		}
		if len(s.partial) < maxLine {
			s.partial = append(s.partial, b)
		}
	}
	return len(p), nil
}

// flush takes a last line the child left without a newline.
func (s *lineSink) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.partial) > 0 {
		s.line()
	}
}

// line takes the partial line; the caller holds mu.
func (s *lineSink) line() {
	l := string(s.partial)
	s.partial = s.partial[:0]
	if i := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); i >= 0 {
		l = l[i+1:] // a line redrawn in place: its last form
	}
	l = csi.ReplaceAllString(l, "")
	l = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(l, ""))
	l = strings.TrimSpace(l)
	if !s.found {
		for _, f := range strings.Fields(l) {
			if strings.HasPrefix(f, "https://") {
				s.found = true
				s.link <- f // buffered one, sent once
				return
			}
		}
	}
	if l == "" || strings.Contains(l, "://") {
		return
	}
	s.last = l
}

// lastLine is the engine's last line, cut to MaxEngineLine bytes on a character's boundary.
func (s *lineSink) lastLine() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.last
	if len(l) > MaxEngineLine {
		l = l[:MaxEngineLine]
		for !utf8.ValidString(l) {
			l = l[:len(l)-1]
		}
	}
	return l
}
