// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/spawn"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The sign-in on a same-account root (decisions/0027-setup-guided.md, The sign-in on a
// same-account root; ADR 0027, Amendments 2026-11-25 (g); 04's Step 12): `setup login
// [<credential id>] [--print] [--guided]`, and the part of a guided `setup` after `next` when its
// start step started the bot. A client of the running bot: the credentials through
// credential.list and credential.show, the sign-in recorded by credential.login with done, the
// default by register.set-default; the registrations read from the store file read-only, once
// after each Enter, nothing polled. It holds nothing and writes nothing itself but its log and
// the engine's own login directory. The engine's sign-in is spawn.EngineLogin on three pipes
// (spike claim C25's shape): what it prints goes to stderr as it comes and nowhere else, and the
// code typed at S10.code goes to its stdin and nowhere else. Neither the link, the code, the
// engine's output nor a person's name or email is logged or printed on stdout: a person is a user
// id in the records.

// LoginOptions are setup login's flags.
type LoginOptions struct {
	Root       string // --root or BROODFORGE_ROOT; "" is the default root
	Credential string // the credential to start at; "" walks from the person
	Print      bool   // print the two shell forms of the credential's sign-in; run nothing
	Guided     bool   // --guided: the answers from stdin, terminal or not
}

// CodeNeedsInputLogin is setup login off a terminal without --guided; CodeLoginAccount a
// credential directory another account owns (credential login's code).
const (
	CodeNeedsInputLogin = "needs-input-login"
	CodeLoginAccount    = spawn.CodeLoginAccount
)

// ownsDir is spawn.OwnsDir; a test replaces it (SetOwnsDir) to reach login-account.
var ownsDir = spawn.OwnsDir

// The sign-in's bounds: the code prompt after a line holding https:// or this long, the child
// ended after ten minutes without an exit; loginPoll is how often the wait for the link looks.
const (
	loginCodeWait = 15 * time.Second
	loginBound    = 10 * time.Minute
	loginPoll     = 100 * time.Millisecond
)

// The records' second column (the companion: `login  done|kept|skipped|refused  <credential id
// or ->  <user id or ->`).
const (
	loginDone    = "done"
	loginKept    = "kept"
	loginSkipped = "skipped"
	loginRefused = "refused"
)

// Login is `setup login` run alone: the root resolved without a question (--root, else the
// default root), then on another backend than same-account `fix  login  held` until P25 adds
// the service form; --print the two shell forms; off a terminal without --guided
// needs-input-login; then the walk against the bot (not-running without one).
func Login(ctx context.Context, o LoginOptions, env Env) error {
	if env.Clock == nil {
		env.Clock = RealClock
	}
	if env.Home == nil {
		env.Home = os.UserHomeDir
	}
	if env.LookupEnv == nil {
		env.LookupEnv = os.LookupEnv
	}
	s := &State{opt: Options{Guided: o.Guided}, env: env, alone: true, log: &runLog{clock: env.Clock},
		guided: o.Guided || env.TTY, current: "login"}
	p := &prompter{ctx: ctx, in: newLineReader(env.Stdin), out: env.Stderr, tty: env.TTY || o.Guided}
	if env.TTY {
		p.echoOff = env.EchoOff
	}
	s.prompt = p
	defer s.log.close()
	err := s.loginAlone(ctx, o)
	if err != nil && ctx.Err() != nil {
		err = control.NewError(CodeStopped, "Ctrl-C at the login step")
	}
	s.log.refusal(err)
	return s.after(err)
}

// loginAlone resolves the root and instance from the root's own file and runs the form the
// backend has.
func (s *State) loginAlone(ctx context.Context, o LoginOptions) error {
	root := expandHome(o.Root, s.env.Home)
	if tildeLeft(root) {
		return control.NewError("bad-args", "--root "+root+": "+fmt.Sprintf(recordTilde, "it"))
	}
	if root == "" {
		root = DefaultRoot(s.env.LookupEnv, DefaultInstance)
	}
	abs, err := filepath.Abs(filepath.FromSlash(root))
	if err != nil {
		return err
	}
	s.root = filepath.ToSlash(abs)
	inst, err := s.instanceDoc()
	if err != nil {
		return toControl(err)
	}
	if inst == nil {
		_, err := s.noConfig("login")
		return err
	}
	s.instance = inst.String("instanceName")
	if !config.ValidInstanceName(s.instance) {
		return mismatch("config", "instanceName "+quote(s.instance), "no name that can name the control pipe")
	}
	if b := inst.String("spawn", "backend"); b != "" && b != config.BackendSameAccount {
		// The service backends' form (decisions/0027-setup-commands.md, `setup login`) is P25's.
		if err := s.emit(fix("login", "held")); err != nil {
			return err
		}
		return refused("login", "held")
	}
	if o.Print {
		return s.loginPrint(inst, o.Credential)
	}
	if !s.guided {
		return control.NewError(CodeNeedsInputLogin, "run setup login at a terminal")
	}
	return s.login(ctx, o.Credential)
}

// loginPrint is --print: the credential's record from the store file, then `sh  <command>` and
// `powershell  <command>`, as `credential login <id> --print` prints them; no bot is needed and
// nothing runs or is logged.
func (s *State) loginPrint(inst *config.Doc, id string) error {
	if id == "" {
		return control.NewError("bad-args", "--print needs a <credential id>")
	}
	r, err := store.OpenReadOnly(s.root)
	if err != nil {
		return storeError(err)
	}
	defer r.Close()
	rec, err := credentials.Show(r, id)
	if err != nil {
		return toControl(err)
	}
	if err := credentials.CheckSubscription(rec); err != nil {
		return toControl(err)
	}
	sh, ps := credentials.LoginCommands(rec.StoreRef, inst.String("engine", "path"))
	_, err = fmt.Fprintf(s.env.Stdout, "sh  %s\npowershell  %s\n", sh, ps)
	return err
}

// storeError maps a store refusal (no-store, a schema mismatch) to its control error.
func storeError(err error) error {
	var se *store.Error
	if errors.As(err, &se) {
		return control.NewError(se.Code, se.Message)
	}
	return toControl(err)
}

// loginPerson is one registration as the walk reads it from the store file; the name is
// printed on stderr only, never logged.
type loginPerson struct {
	user, name, def string
}

// loginCred is one credential as the bot lists it.
type loginCred struct {
	ID, Kind, User, Label, Status, StoreRef string
}

// signIn is one walk of Step 12.
type signIn struct {
	s      *State
	ctx    context.Context
	addr   string
	engine string
	// The project channel S10.done and S10.later name: its name (the project id, the name setup
	// makes it with) and its id.
	lobbyName, lobbyID string
	// The ids of the person and credential last chosen, for the skipped record.
	user, cred string
}

// login runs Step 12 against the bot at the root's address: with id from that credential,
// otherwise from the people who are ready, the question, the person and the credential.
func (s *State) login(ctx context.Context, id string) error {
	s.current = "login"
	addr, err := control.Address(s.root, s.instance)
	if err != nil {
		return control.NewError("bad-args", err.Error())
	}
	inst, err := s.instanceDoc()
	if err != nil {
		return toControl(err)
	}
	if inst == nil {
		_, err := s.noConfig("login")
		return err
	}
	w := &signIn{s: s, ctx: ctx, addr: addr, engine: inst.String("engine", "path")}
	w.lobbyName, w.lobbyID = s.lobby()
	// The first call is the one that finds the bot: without one it is the plain refusal.
	var start loginCred
	var creds []loginCred
	if id != "" {
		start, err = w.show(id)
	} else {
		creds, err = w.list()
	}
	if err != nil {
		return err
	}
	// setup login holds nothing; it logs from here (decisions/0027-setup-guided.md, The guided run).
	if err := s.log.open(s.root); err != nil {
		return err
	}
	if !s.alone {
		s.title(12)
	}
	if id != "" {
		return w.fromCredential(start)
	}
	regs, err := w.people()
	if err != nil {
		return err
	}
	var ready int
	for _, p := range regs {
		if c, ok := find(creds, p.def); ok && c.Status == credentials.StatusUsable {
			ready++
			s.say(fmt.Sprintf(textKept, p.name, c.ID))
			if err := s.loginRecord(loginKept, c.ID, p.user); err != nil {
				return err
			}
		}
	}
	var yes bool
	if ready == 0 {
		s.say(textLoginAsk)
		yes, err = w.yesNo(textLoginAskQuestion, true)
	} else {
		yes, err = w.yesNo(textKeptQuestion, false)
	}
	if err != nil {
		return err
	}
	if !yes {
		return w.later()
	}
	return w.choose()
}

// fromCredential is `setup login <credential id>`: that credential and its person, no question.
func (w *signIn) fromCredential(c loginCred) error {
	switch {
	case c.User == "":
		// The bot token and a project's git credential belong to no person: nothing to sign in,
		// no default to set. Refused before anything (the kind of the bot token's own refusal).
		return control.NewError(credentials.CodeBadKind, fmt.Sprintf(textInstanceCredential, c.ID))
	case c.Kind == credentials.KindAPIKey && c.Status == credentials.StatusRemoved:
		return control.NewError(credentials.CodeRemoved, c.ID+" is removed")
	case c.Kind != credentials.KindAPIKey:
		if err := credentials.CheckSubscription(credentials.Record{ID: c.ID, Kind: c.Kind, Status: c.Status}); err != nil {
			return toControl(err)
		}
	}
	regs, err := w.people()
	if err != nil {
		return err
	}
	p := loginPerson{user: c.User, name: c.User}
	if i := slices.IndexFunc(regs, func(r loginPerson) bool { return r.user == c.User }); i >= 0 {
		p = regs[i]
	}
	w.user, w.cred = p.user, c.ID
	again, err := w.finish(p, c)
	if err != nil || !again {
		return err
	}
	// After a refusal the lists are read again and the credential chosen again.
	return w.choose()
}

// choose is the walk from the person: a refusal by the bot reads the lists again and chooses
// again.
func (w *signIn) choose() error {
	for {
		p, skipped, err := w.person()
		if err != nil || skipped {
			return err
		}
		w.user, w.cred = p.user, ""
		creds, err := w.list()
		if err != nil {
			return w.callError(err)
		}
		if c, ok := find(creds, p.def); ok && c.Status == credentials.StatusUsable {
			// Ready already: the parts done are passed over without a word.
			if err := w.s.loginRecord(loginKept, c.ID, p.user); err != nil {
				return err
			}
			w.s.say("")
			w.s.say(w.doneText(p.name))
			return nil
		}
		c, skipped, err := w.credential(p)
		if err != nil || skipped {
			return err
		}
		w.cred = c.ID
		again, err := w.finish(p, c)
		if err != nil || !again {
			return err
		}
	}
}

// person is the one signing in: nobody registered waits at 10a (then S10.noreg), one is
// confirmed (on no, 10a again), several are picked from.
func (w *signIn) person() (loginPerson, bool, error) {
	s := w.s
	regs, err := w.people()
	if err != nil {
		return loginPerson{}, false, err
	}
	asked := false
	for {
		switch len(regs) {
		case 0:
			prompt := textRegisterPrompt
			if asked {
				prompt = wrap(textNoReg)
			} else {
				s.say("")
				s.say(textRegisterHead + "\n")
				s.sayWrapped(fmt.Sprintf(textRegister, w.server()))
				s.say("")
			}
			asked = true
			if skip, err := w.wait(prompt); err != nil || skip {
				return loginPerson{}, skip, w.skipped(err, skip)
			}
		case 1:
			yes, err := w.yesNo(wrap(fmt.Sprintf(textOne, regs[0].name, regs[0].user)), true)
			if err != nil || yes {
				return regs[0], false, err
			}
			s.say("")
			s.say(textRegisterHead + "\n")
			s.sayWrapped(fmt.Sprintf(textRegister, w.server()))
			s.say("")
			asked = true
			if skip, err := w.wait(textRegisterPrompt); err != nil || skip {
				return loginPerson{}, skip, w.skipped(err, skip)
			}
		default:
			s.say(textWhoHead)
			for i, r := range regs {
				s.say(fmt.Sprintf("  %d. "+textWhoEntry, i+1, r.name, r.user))
			}
			s.say(textReadAgain)
			n, err := w.pick(textWhoPrompt, len(regs))
			if err != nil {
				return loginPerson{}, false, err
			}
			if n > 0 {
				return regs[n-1], false, nil
			}
		}
		if regs, err = w.people(); err != nil {
			return loginPerson{}, false, err
		}
	}
}

// credential is the person's credential that could serve, usable or waiting for its sign-in:
// none waits at 10b (then S10.nocred), one is taken, several are picked from.
func (w *signIn) credential(p loginPerson) (loginCred, bool, error) {
	s := w.s
	asked := false
	for {
		all, err := w.list()
		if err != nil {
			return loginCred{}, false, w.callError(err)
		}
		var cs []loginCred
		for _, c := range all {
			if c.User == p.user && (c.Kind == credentials.KindAPIKey || c.Kind == credentials.KindSubscription) &&
				(c.Status == credentials.StatusUsable || c.Status == credentials.StatusNeedsLogin) {
				cs = append(cs, c)
			}
		}
		switch len(cs) {
		case 0:
			prompt := textCredentialPrompt
			if asked {
				prompt = wrap(fmt.Sprintf(textNoCred, p.name))
			} else {
				s.say("")
				s.say(textCredential)
			}
			asked = true
			if skip, err := w.wait(prompt); err != nil || skip {
				return loginCred{}, skip, w.skipped(err, skip)
			}
		case 1:
			return cs[0], false, nil
		default:
			s.say(fmt.Sprintf(textWhichHead, p.name))
			for i, c := range cs {
				s.say(fmt.Sprintf("  %d. "+textWhichEntry, i+1, c.ID, c.Kind, c.Label, c.Status))
			}
			s.say(textReadAgain)
			n, err := w.pick(textWhichPrompt, len(cs))
			if err != nil {
				return loginCred{}, false, err
			}
			if n > 0 {
				return cs[n-1], false, nil
			}
		}
	}
}

// finish signs the credential in when it waits for its sign-in, records it, settles the default
// and prints S10.done. again: the bot refused and the owner pressed Enter to choose again.
func (w *signIn) finish(p loginPerson, c loginCred) (again bool, err error) {
	s := w.s
	if c.Kind == credentials.KindSubscription && c.Status == credentials.StatusNeedsLogin {
		skipped, err := w.signInLoop(c)
		if err != nil || skipped {
			return false, err
		}
		if _, err := callBot(w, "credential.login", idArgs{ID: c.ID, Done: true}); err != nil {
			return w.refusal(err, c.ID, p.user)
		}
		s.sayWrapped(fmt.Sprintf(textSignedIn, c.ID))
	}
	regs, err := w.people()
	if err != nil {
		return false, err
	}
	if i := slices.IndexFunc(regs, func(r loginPerson) bool { return r.user == p.user }); i >= 0 {
		p = regs[i]
	}
	creds, err := w.list()
	if err != nil {
		return false, w.callError(err)
	}
	switch d, ok := find(creds, p.def); {
	case p.def == c.ID:
	case ok && d.Status == credentials.StatusUsable:
		s.sayWrapped(fmt.Sprintf(textDefaultKept, p.name, d.ID))
	default:
		if _, err := callBot(w, "register.set-default", userArgs{User: p.user, Credential: c.ID}); err != nil {
			return w.refusal(err, c.ID, p.user)
		}
		s.sayWrapped(fmt.Sprintf(textDefault, p.name, c.ID))
	}
	if err := s.loginRecord(loginDone, c.ID, p.user); err != nil {
		return false, err
	}
	s.say("")
	s.say(w.doneText(p.name))
	return false, nil
}

// refusal is a failed call that recorded something: the bot gone is S10.gone and the run's
// error; a refusal by the bot is S10.refused, the record, and Enter to choose again or s.
func (w *signIn) refusal(err error, cred, user string) (bool, error) {
	if gone(err) {
		return false, w.gone(err)
	}
	var ce *control.Error
	if !errors.As(err, &ce) {
		return false, err
	}
	if rerr := w.s.loginRecord(loginRefused, cred, user); rerr != nil {
		return false, rerr
	}
	skip, err := w.wait(wrap(fmt.Sprintf(textLoginRefused, strings.TrimSuffix(ce.Message, "."), cred)))
	if err != nil || skip {
		return false, w.skipped(err, skip)
	}
	return true, nil
}

// signInLoop is 10c: S10.signin, the engine's sign-in, and on a failure S10.failed with Enter to
// try again or s.
func (w *signIn) signInLoop(c loginCred) (skipped bool, err error) {
	// The directory must be this account's, as credential login requires: the engine would
	// otherwise sign in as the caller into another account's directory (a same-account root
	// whose bot runs as broodforge). Refused before anything starts, by the guard credential login
	// shares, so the two say one thing.
	if err := spawn.CheckLogin(c.StoreRef, w.engine, ownsDir); err != nil {
		return false, toControl(err)
	}
	for {
		w.s.say("")
		w.s.say(textSignin)
		w.s.say("")
		failed, skip, err := w.runEngine(c.StoreRef)
		if err != nil || skip {
			return skip, w.skipped(err, skip)
		}
		if failed == "" {
			return false, nil
		}
		skip, err = w.wait(wrap(fmt.Sprintf(textSignInFailed, failed)))
		if err != nil || skip {
			return skip, w.skipped(err, skip)
		}
	}
}

// runEngine is one `<engine> auth login` for dir on three pipes: what it prints goes to stderr;
// after a line holding https://, or loginCodeWait, S10.code and one line read, written to its
// stdin (s skips and ends the child); its exit then auth status. failed is S10.failed's one line,
// "" for a sign-in that held.
func (w *signIn) runEngine(dir string) (failed string, skipped bool, err error) {
	s := w.s
	out := &loginOut{w: s.env.Stderr, seen: make(chan struct{})}
	pr, pw := io.Pipe()
	ectx, cancel := context.WithTimeout(w.ctx, loginBound)
	defer cancel()
	var exitErr error
	finished := make(chan struct{})
	go func() {
		exitErr = spawn.EngineLogin(ectx, w.engine, dir, pr, out, out)
		close(finished)
	}()
	// end ends the child and waits for it; the pipe's writer is closed after, so a copy still
	// reading it returns.
	end := func() {
		cancel()
		<-finished
		_ = pw.Close()
	}
	clock := s.env.Clock
	t0 := clock.Now()
	ended := false
link:
	for {
		select {
		case <-out.seen:
			break link
		case <-finished:
			ended = true
			break link
		default:
		}
		if w.ctx.Err() != nil {
			end()
			return "", false, w.ctx.Err()
		}
		if clock.Now().Sub(t0) >= loginCodeWait {
			break
		}
		clock.Sleep(loginPoll)
	}
	if !ended {
		if s.proseOn() {
			out.print("\n" + textCode + " ")
		}
		// The read ends when a line comes, when the child ends first (its line, if one comes
		// later, is the next prompt's), or at Ctrl-C.
		rctx, rcancel := context.WithCancel(w.ctx)
		go func() {
			select {
			case <-finished:
				rcancel()
			case <-rctx.Done():
			}
		}()
		line, rerr := s.prompt.in.line(rctx)
		rcancel()
		switch {
		case w.ctx.Err() != nil:
			end()
			return "", false, w.ctx.Err()
		case errors.Is(rerr, io.EOF):
			end()
			return "", false, endOfInput("login")
		case rerr != nil && !errors.Is(rerr, errStopped):
			end()
			return "", false, rerr
		case rerr == nil && strings.EqualFold(strings.TrimSpace(line), "s"):
			end()
			return "", true, nil
		case rerr == nil:
			// In its own goroutine: a child that has stopped reading never blocks the walk; the
			// close below ends the write.
			go func() { _, _ = pw.Write([]byte(line + "\n")) }()
		}
		select {
		case <-finished:
		case <-w.ctx.Done():
			end()
			return "", false, w.ctx.Err()
		}
	}
	end()
	if s.proseOn() {
		out.print("\n")
	}
	if w.ctx.Err() != nil {
		return "", false, w.ctx.Err()
	}
	var ee *exec.ExitError
	switch {
	case exitErr == nil:
		if spawn.EngineLoginStatus(w.engine, dir) != nil {
			return textSignInStatus, false, nil
		}
		return "", false, nil
	case errors.Is(ectx.Err(), context.DeadlineExceeded):
		return textSignInTimeout, false, nil
	case errors.As(exitErr, &ee):
		return fmt.Sprintf(textSignInExit, spawn.ExitCodeText(ee.ExitCode())), false, nil
	}
	return fmt.Sprintf(textSignInNotStart, strings.TrimSuffix(control.OneLine(exitErr.Error()), ".")), false, nil
}

// loginOut is the engine's two outputs on stderr, written whole under one lock (the two copy
// goroutines and the code prompt share it); seen is closed once a complete line holding https://
// has gone by. Nothing it receives is kept past the current line.
type loginOut struct {
	mu   sync.Mutex
	w    io.Writer
	line []byte
	seen chan struct{}
	once sync.Once
}

func (o *loginOut) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.w != nil {
		_, _ = o.w.Write(p)
	}
	o.line = append(o.line, p...)
	for {
		i := bytes.IndexByte(o.line, '\n')
		if i < 0 {
			break
		}
		if bytes.Contains(o.line[:i], []byte("https://")) {
			o.once.Do(func() { close(o.seen) })
		}
		o.line = o.line[i+1:]
	}
	if len(o.line) > 64<<10 {
		o.line = o.line[len(o.line)-16:] // a line that never ends: its tail, for a link split across writes
	}
	return len(p), nil
}

func (o *loginOut) print(text string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.w != nil {
		fmt.Fprint(o.w, text)
	}
}

// later is S10.later and the skipped record.
func (w *signIn) later() error {
	host := HostCommand(w.s.root)
	w.s.say("")
	w.s.say(fmt.Sprintf(textLoginLater, host, w.lobbyName, host, w.lobbyID))
	return w.s.loginRecord(loginSkipped, w.cred, w.user)
}

// skipped is a wait's end: its error, or on s S10.later.
func (w *signIn) skipped(err error, skip bool) error {
	if err != nil || !skip {
		return err
	}
	return w.later()
}

// gone is S10.gone after the bot stopped answering; the client's error is the run's.
func (w *signIn) gone(err error) error {
	host := HostCommand(w.s.root)
	w.s.sayWrapped(fmt.Sprintf(textLoginGone, host, host))
	w.s.covered = true
	return err
}

// callError is a read call's failure after the first: the bot gone is S10.gone; anything else
// ends the run as it is.
func (w *signIn) callError(err error) error {
	if gone(err) {
		return w.gone(err)
	}
	return err
}

// gone reports whether err says the bot no longer answers.
func gone(err error) bool {
	c := codeOf(err)
	return c == control.CodeNotRunning || c == control.CodeConnectionLost
}

// doneText is S10.done for the person.
func (w *signIn) doneText(name string) string {
	host := HostCommand(w.s.root)
	return fmt.Sprintf(textLoginDone, name, w.lobbyName, host, w.lobbyID, host)
}

// server is S10.register's server name: the run's, else the coder's stand-in.
func (w *signIn) server() string {
	if w.s.guildName != "" {
		return w.s.guildName
	}
	return textServerUnknown
}

// lobby is the project channel S10.done and S10.later name: in a guided run the one the channels
// step settled, by the name the guild gives it; otherwise in the run's project, else the first
// project file, the channel holding the entry setup writes for the lobby, else the first one, its
// name the project id, the one setup creates it with.
func (s *State) lobby() (name, id string) {
	if s.lobbyID != "" && s.lobbyName != "" {
		return s.lobbyName, s.lobbyID
	}
	project := s.project
	if project == "" {
		if ids := s.projects(); len(ids) > 0 {
			project = ids[0]
		}
	}
	if project == "" {
		return textLobbyNameUnknown, textLobbyUnknown
	}
	id = textLobbyUnknown
	if pdoc, _, err := config.ReadDoc(s.projectPath(project)); err == nil && pdoc != nil {
		entries := channelEntries(pdoc)
		keys := make([]string, 0, len(entries))
		for k := range entries {
			if !config.PlaceholderChannel(k) {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		if len(keys) > 0 {
			id = keys[0]
		}
		for _, k := range keys {
			if isLobbyEntry(entries[k]) {
				id = k
				break
			}
		}
	}
	return project, id
}

// loginRecord prints and logs `login  <result>  <credential id or ->  <user id or ->`.
func (s *State) loginRecord(result, cred, user string) error {
	line := "login  " + result + "  " + orDash(cred) + "  " + orDash(user)
	s.log.record(line)
	if s.env.Stdout == nil {
		return nil
	}
	_, err := fmt.Fprintln(s.env.Stdout, line)
	return err
}

// people reads the registrations from the store file, read-only, in the order registered.
func (w *signIn) people() ([]loginPerson, error) {
	r, err := store.OpenReadOnly(w.s.root)
	if err != nil {
		return nil, storeError(err)
	}
	defer r.Close()
	var out []loginPerson
	err = r.Query("SELECT user_id, git_name, coalesce(default_credential_id, '') FROM registration ORDER BY registered_at, rowid", nil,
		func(row *store.Row) error {
			out = append(out, loginPerson{user: row.Text(0), name: row.Text(1), def: row.Text(2)})
			return nil
		})
	if err != nil {
		return nil, storeError(err)
	}
	return out, nil
}

// wireCred is a credential as the bot's credential.list and credential.show answer it.
type wireCred struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	User     *string `json:"user"`
	Label    string  `json:"label"`
	Status   string  `json:"status"`
	StoreRef string  `json:"storeRef"`
}

func (c wireCred) cred() loginCred {
	user := ""
	if c.User != nil {
		user = *c.User
	}
	return loginCred{ID: c.ID, Kind: c.Kind, User: user, Label: c.Label, Status: c.Status, StoreRef: c.StoreRef}
}

// list is every credential, from the bot.
func (w *signIn) list() ([]loginCred, error) {
	raw, err := callBot(w, "credential.list", userArgs{})
	if err != nil {
		return nil, err
	}
	var rows []wireCred
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, control.NewError(control.CodeConnectionLost, "bad credential.list answer: "+err.Error())
	}
	out := make([]loginCred, len(rows))
	for i, r := range rows {
		out[i] = r.cred()
	}
	return out, nil
}

// show is one credential, from the bot.
func (w *signIn) show(id string) (loginCred, error) {
	raw, err := callBot(w, "credential.show", idArgs{ID: id})
	if err != nil {
		return loginCred{}, err
	}
	var row wireCred
	if err := json.Unmarshal(raw, &row); err != nil {
		return loginCred{}, control.NewError(control.CodeConnectionLost, "bad credential.show answer: "+err.Error())
	}
	return row.cred(), nil
}

// idArgs and userArgs are the requests' args: credential.show and credential.login, and
// credential.list and register.set-default.
type idArgs struct {
	ID   string `json:"id"`
	Done bool   `json:"done,omitempty"`
}

type userArgs struct {
	User       string `json:"user"`
	Credential string `json:"credential,omitempty"`
}

// callBot sends one request to the bot.
func callBot[T idArgs | userArgs](w *signIn, cmd string, args T) (json.RawMessage, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return control.Do(w.ctx, w.addr, cmd, b, nil)
}

func find(creds []loginCred, id string) (loginCred, bool) {
	if id == "" {
		return loginCred{}, false
	}
	i := slices.IndexFunc(creds, func(c loginCred) bool { return c.ID == id })
	if i < 0 {
		return loginCred{}, false
	}
	return creds[i], true
}

// line asks text and reads one answer; the end of stdin is needs-input-login.
func (w *signIn) line(text string) (string, error) {
	w.s.prompt.print(text + " ")
	l, err := w.s.prompt.read()
	if errors.Is(err, io.EOF) {
		return "", endOfInput("login")
	}
	return l, err
}

// wait is one of the step's waits: Enter goes on, s skips.
func (w *signIn) wait(text string) (skip bool, err error) {
	l, err := w.line(text)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(l), "s"), nil
}

// yesNo asks a question whose text shows its default; S0.yesno after any other answer.
func (w *signIn) yesNo(text string, def bool) (bool, error) {
	for {
		l, err := w.line(text)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(l)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		w.s.prompt.println(textYesNo)
	}
}

// pick reads a number from 1 to n, or r (0: read the list again); S0.number after any other
// answer.
func (w *signIn) pick(text string, n int) (int, error) {
	for {
		l, err := w.line(text)
		if err != nil {
			return 0, err
		}
		a := strings.ToLower(strings.TrimSpace(l))
		if a == "r" {
			return 0, nil
		}
		if v, err := strconv.Atoi(a); err == nil && v >= 1 && v <= n {
			return v, nil
		}
		w.s.prompt.println(fmt.Sprintf(textNumberR, n))
	}
}
