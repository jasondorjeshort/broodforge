// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jasondorjeshort/broodforge/internal/session"
)

// The login relay's Discord half (05-debug-interface-credentials.md, The login relay;
// 05-debug-interface-discord-live.md, The login relay's interactions; ADR 0022, Amendments from
// the login relay's build): with relay.loginByDirectMessage on, a member's own /credential login
// starts the relay's login (serve's Credentials adapter over credentials.Relay), the link goes to
// the member by direct message with an Enter code button, the button opens a form only the bot
// receives, and the form's code goes to the relay. Each later update edits that one message.
//
// The link and the code are kept nowhere: the link is in the update's string until the direct
// message is sent; the outbox records a relay post by its text's name and true length, with no
// body and no payload; the code goes from the form's submission to the relay. No refusal here
// quotes what was typed or the engine's words, since a refusal is audited with its text.

// The relay's custom ids and the form's one field.
const (
	// LoginButtonPrefix starts the direct message's button: `bfl:<credential id>:<nonce>`.
	LoginButtonPrefix = "bfl:"
	// LoginModalPrefix starts the form's custom id: `bfm:login-code:<credential id>:<nonce>`.
	LoginModalPrefix = "bfm:login-code:"
	// LoginCodeField is the form's one text input; MaxLoginCode its bound, in characters.
	LoginCodeField = "code"
	MaxLoginCode   = 1024
)

// The relay's refusal codes, as the credentials relay names them, and the adapter's own.
const (
	CodeRelayOff     = "relay-off"         // the key is off (a reload raced the command)
	CodeShuttingDown = "shutting-down"     // the bot is stopping
	CodeRelayBusy    = "relay-busy"        // four others are in flight
	CodeRelayEnded   = "relay-ended"       // a click or a form for a login that has ended
	CodeRelayFailed  = "relay-failed"      // the login ended before its link was out
	CodeDMRefused    = "dm-refused"        // Discord refused the direct message (50007)
	CodeBackendHeld  = "preflight-backend" // the spawn backend runs no login yet
	codeSpawnFailed  = "spawn-failed"      // the engine's login could not start (no engine.path)
)

// LoginUpdateKind is what one LoginUpdate tells.
type LoginUpdateKind string

const (
	// LoginLink carries the sign-in link, once per login: the adapter sends it by direct message.
	LoginLink LoginUpdateKind = "link"
	// LoginDone: the relay recorded the credential usable.
	LoginDone LoginUpdateKind = "done"
	// LoginFailed carries the reason the login ended, and for exit the engine's last line.
	LoginFailed LoginUpdateKind = "failed"
)

// LoginUpdate is one change of a relayed login, as serve hands credentials.Relay's on: Nonce on
// every update, Link on LoginLink alone, Reason and EngineLine on LoginFailed (the engine's last
// line for the reason exit only, unmasked: the adapter masks it before it shows it).
type LoginUpdate struct {
	Kind       LoginUpdateKind
	Nonce      string
	Link       string
	Reason     string
	EngineLine string
}

// The relay's failure reasons (credentials.Reason*), the ones the adapter tells apart.
const (
	ReasonDMRefused = "dm-refused"
	reasonNoLink    = "no-link"
	reasonNoCode    = "no-code"
	reasonExit      = "exit"
	reasonStatus    = "status"
	reasonRecord    = "record"
	reasonTimeout   = "timeout"
	reasonReplaced  = "replaced"
	reasonRelayOff  = "relay-off"
	reasonShutdown  = "shutdown"
)

// The relay posts' text names: the outbox's first column for a relay post, in place of its body.
const (
	relayLinkName     = "relay-link"
	relayCheckingName = "relay-checking"
	relayDoneName     = "relay-done"
	relayFailedName   = "relay-failed"
	relayExpiredName  = "relay-expired"
	relayReplacedName = "relay-replaced"
	relayOffName      = "relay-off"
	relayEndedName    = "relay-ended"
)

// firstWait bounds how long /credential login waits for the link to be out: past the relay's
// own thirty seconds, after which it has failed no-link.
const firstWait = 45 * time.Second

// relayDM is a relay post's channel in the outbox: `dm:<user id>`.
func relayDM(user string) string { return "dm:" + user }

// relayLogin is one relayed login as the adapter follows it, from its start to its last edit.
// mu orders the edits of its message: the form's checking line before the outcome's.
type relayLogin struct {
	mu          sync.Mutex
	user, id    string
	nonce       string
	msg         string // the direct message's adapter id, "" until it was sent
	dmFailed    bool   // the direct message could not be sent; dm50007 when Discord said 50007
	dm50007     bool
	first       chan relayFirst // the command's answer, sent once
	firstSent   bool
	checkingOut bool
}

// relayFirst is how the login's start went, for the command's answer.
type relayFirst struct {
	sent   bool   // the link is out by direct message
	reason string // else the failure reason
	line   string // with reason exit, the engine's last line, masked
}

// key is the login's key in Adapter.logins, the custom ids' `<credential id>:<nonce>`.
func (l *relayLogin) key() string { return l.id + ":" + l.nonce }

func (l *relayLogin) signal(f relayFirst) {
	if l.firstSent {
		return
	}
	l.firstSent = true
	l.first <- f
}

// relayOn reports whether relay.loginByDirectMessage is on as the configuration says now.
func (a *Adapter) relayOn() bool {
	if a.cfg.Config == nil {
		return false
	}
	c := a.cfg.Config()
	return c != nil && c.Instance.Relay.LoginByDirectMessage
}

// loginCommand is /credential login id:<id> with the key on, for the caller's own subscription
// (the caller checks both): the relay's start, then the answer once the link is out by direct
// message (04's Check your direct messages line) or the start has failed. The relay's off, the
// held backend and a backend that cannot start the engine (no engine.path) answer the host route,
// host.
func (a *Adapter) loginCommand(in Inbound, id, host string) (Reply, error) {
	l := &relayLogin{user: in.User, id: id, first: make(chan relayFirst, 1)}
	nonce, err := a.cfg.Credentials.StartLogin(in.User, id, func(u LoginUpdate) { a.loginUpdate(l, u) })
	if err != nil {
		var se *session.Error
		if !errors.As(err, &se) {
			return Reply{}, err
		}
		switch se.Code {
		case CodeRelayOff, CodeBackendHeld, codeSpawnFailed:
			return ephemeral(host), nil
		case CodeShuttingDown:
			return Reply{}, a.refuse(in, "command", se.Code, relayStoppingText)
		case CodeRelayBusy:
			return Reply{}, a.refuse(in, "command", se.Code, relayBusyText)
		}
		return Reply{}, a.credentialRefusal(in, err)
	}
	l.mu.Lock()
	if l.nonce == "" {
		l.nonce = nonce
	}
	l.mu.Unlock()
	var f relayFirst
	select {
	case f = <-l.first:
	case <-time.After(firstWait):
		f = relayFirst{reason: reasonNoLink}
	}
	if f.sent {
		return ephemeral(checkDMText), nil
	}
	l.mu.Lock()
	dmFailed, dm50007 := l.dmFailed, l.dm50007
	l.mu.Unlock()
	switch {
	case f.reason == ReasonDMRefused && dm50007:
		return Reply{}, a.refuse(in, "command", CodeDMRefused, dmRefusedText)
	case f.reason == ReasonDMRefused && dmFailed:
		return Reply{}, a.refuse(in, "command", CodeRelayFailed, relayNoAnswerText)
	case f.reason == reasonRelayOff:
		return Reply{}, a.refuse(in, "command", CodeRelayOff, relayOffText(id))
	case f.reason == reasonShutdown:
		return Reply{}, a.refuse(in, "command", CodeShuttingDown, relayStoppingText)
	case f.reason == reasonReplaced:
		return Reply{}, a.refuse(in, "command", CodeRelayFailed, relayReplacedText)
	case f.reason == reasonExit:
		// The engine exited before its link: 04's failed-exit line with its masked last line goes
		// to the member (the owner, 2026-11-27) as an ephemeral answer, not a refusal, since a
		// refusal is audited with its text and the engine's words go nowhere else.
		return ephemeral(relayExitText(f.line)), nil
	}
	// Every other end before the link (no link) is 04's did-not-answer line.
	return Reply{}, a.refuse(in, "command", CodeRelayFailed, relayNoAnswerText)
}

// loginUpdate is the relay's notify: the link goes out by direct message, and every later update
// edits that message; on the relay's goroutine, possibly before StartLogin has returned.
func (a *Adapter) loginUpdate(l *relayLogin, u LoginUpdate) {
	// The direct message could not be sent: the login is ended dm-refused once l.mu is released,
	// since a relay may answer the cancel with its failed update at once, which takes l.mu.
	if cancel := a.loginUpdateLocked(l, u); cancel {
		a.cfg.Credentials.CancelLogin(l.id, u.Nonce, ReasonDMRefused)
	}
}

// loginUpdateLocked is loginUpdate under l.mu; true when the link's direct message failed and the
// login is to be cancelled, its failed update then answering the command.
func (a *Adapter) loginUpdateLocked(l *relayLogin, u LoginUpdate) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.nonce == "" {
		l.nonce = u.Nonce
	}
	switch u.Kind {
	case LoginLink:
		msg := a.newID()
		button := Button{Label: relayButtonLabel, CustomID: LoginButtonPrefix + l.id + ":" + l.nonce, Style: StylePrimary}
		if err := a.relayPost(OpCreate, l.user, msg, relayLinkName, relayLinkText(u.Link), []Button{button}, false); err != nil {
			l.dmFailed = true
			var re *relayRESTError
			l.dm50007 = errors.As(err, &re) && re.code == 50007
			a.warn("the sign-in message to "+l.user, err)
			return true
		}
		l.msg = msg
		a.mu.Lock()
		a.logins[l.key()] = l
		a.mu.Unlock()
		l.signal(relayFirst{sent: true})
	case LoginDone:
		a.forgetLogin(l)
		if l.msg != "" {
			a.warn("the sign-in message to "+l.user, a.relayPost(OpEdit, l.user, l.msg, relayDoneName, relayDoneText(l.id), nil, true))
		}
		l.signal(relayFirst{sent: true})
	case LoginFailed:
		a.forgetLogin(l)
		if l.msg != "" {
			name, text := relayEndText(l.id, u.Reason, u.EngineLine)
			a.warn("the sign-in message to "+l.user, a.relayPost(OpEdit, l.user, l.msg, name, text, nil, true))
		}
		f := relayFirst{reason: u.Reason}
		if u.Reason == reasonExit {
			f.line = Mask(u.EngineLine)
		}
		l.signal(f)
	}
	return false
}

// forgetLogin drops a login that has ended: its button and form answer relay-ended from then on.
func (a *Adapter) forgetLogin(l *relayLogin) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logins[l.key()] == l {
		delete(a.logins, l.key())
	}
}

// loginOf is the login in flight that a custom id names, nil when it has ended or never was.
func (a *Adapter) loginOf(id, nonce string) *relayLogin {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logins[id+":"+nonce]
}

// relayEndText is a login's last edit by its reason: the name the outbox shows and the text.
func relayEndText(id, reason, engineLine string) (string, string) {
	switch reason {
	case reasonNoCode:
		return relayExpiredName, relayNoCodeText
	case reasonExit:
		return relayFailedName, relayExitText(Mask(engineLine))
	case reasonStatus:
		return relayFailedName, relayNotConfirmedText
	case reasonRecord:
		return relayFailedName, relayNotRecordedText
	case reasonNoLink, reasonTimeout:
		return relayFailedName, relayNoAnswerText
	case reasonReplaced:
		return relayReplacedName, relayReplacedText
	case reasonRelayOff:
		return relayOffName, relayOffText(id)
	case reasonShutdown:
		return relayEndedName, relayStoppingText
	}
	return relayEndedName, relayEndedText // any other end
}

// relayRESTError is a relay post's REST failure without the response body, which may quote the
// message (and so the link): Discord's JSON code and message, or the HTTP status.
type relayRESTError struct {
	code int
	text string
}

func (e *relayRESTError) Error() string { return e.text }

// relayPost records one relay post in the outbox, `dm:<user>`, its text's name and true length in
// place of the body, the buttons kept, no payload; on a live instance it is sent first, past the
// mask and the coalescer, with embeds suppressed (Gateway.sendRelay). A create that fails is not
// recorded and its error returned. last marks the login's last edit, after which the gateway
// forgets the message.
func (a *Adapter) relayPost(op Op, user, msg, name, body string, buttons []Button, last bool) error {
	p := Post{Op: op, Channel: relayDM(user), MessageID: msg, Length: utf8.RuneCountInString(body), First: name, Buttons: buttons}
	if g := a.live.Load(); g != nil {
		if err := g.sendRelay(user, p, body, last); err != nil {
			if op == OpCreate {
				return err
			}
			a.warn("the sign-in message to "+user, err)
		}
	}
	a.Outbox.add(a.cfg.Clock.Now(), p)
	return nil
}

// IsLoginButton reports whether a custom id is the relay's Enter code button, `bfl:...`.
func IsLoginButton(customID string) bool { return strings.HasPrefix(customID, LoginButtonPrefix) }

// IsLoginModal reports whether a custom id is the relay's sign-in form, `bfm:login-code:...`; the
// gateway admits a guild-less form submission only when it is.
func IsLoginModal(customID string) bool { return strings.HasPrefix(customID, LoginModalPrefix) }

// loginIDs reads `<credential id>:<nonce>` after a prefix.
func loginIDs(customID, prefix string) (id, nonce string, ok bool) {
	rest, ok := strings.CutPrefix(customID, prefix)
	if !ok {
		return "", "", false
	}
	id, nonce, ok = strings.Cut(rest, ":")
	return id, nonce, ok && id != "" && nonce != "" && !strings.Contains(nonce, ":")
}

// loginClick is the direct message's Enter code: the form, for the member whose login it is, a
// login still in flight while the key is on; relay-ended or not-yours otherwise. Off is off: with
// the key off the button opens nothing, even in the moment before a reload's cancel lands.
func (a *Adapter) loginClick(in Inbound) (Reply, error) {
	id, nonce, ok := loginIDs(in.CustomID, LoginButtonPrefix)
	if !ok {
		return Reply{}, a.refuse(in, actionClick, CodeBadArgs, notLoginButtonText)
	}
	l := a.loginOf(id, nonce)
	if l == nil || !a.relayOn() {
		return Reply{}, a.refuse(in, actionClick, CodeRelayEnded, relayEndedText)
	}
	if l.user != in.User {
		return Reply{}, a.refuse(in, actionClick, CodeNotYours, relayNotYoursText)
	}
	return Reply{Reply: ReplyModal, Text: LoginModalPrefix + id + ":" + nonce}, nil
}

// loginCodeSubmitted is the form's submission: the code to the relay, then the message edited to
// 04's checking line with the button gone. A refusal is a fixed sentence: relay-ended (the
// login ended, or the key is off), not-yours, or the relay's bad-args for a code it will not write.
func (a *Adapter) loginCodeSubmitted(in Inbound, code string) (Reply, error) {
	id, nonce, ok := loginIDs(in.CustomID, LoginModalPrefix)
	if !ok {
		return Reply{}, a.refuse(in, "modal", CodeBadArgs, notLoginFormText)
	}
	if a.cfg.Credentials == nil {
		return Reply{}, a.refuse(in, "modal", CodeNotBuilt, "/credential is not built in the dry-run adapter yet")
	}
	l := a.loginOf(id, nonce)
	if l == nil || !a.relayOn() {
		return Reply{}, a.refuse(in, "modal", CodeRelayEnded, relayEndedText)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := a.cfg.Credentials.SubmitCode(in.User, id, nonce, code); err != nil {
		var se *session.Error
		if !errors.As(err, &se) {
			return Reply{}, err
		}
		switch se.Code {
		case CodeRelayEnded:
			return Reply{}, a.refuse(in, "modal", se.Code, relayEndedText)
		case CodeNotYours:
			return Reply{}, a.refuse(in, "modal", se.Code, relayNotYoursText)
		}
		// bad-args: the relay's message is a fixed sentence that never quotes the code.
		return Reply{}, a.refuse(in, "modal", se.Code, se.Message)
	}
	if l.msg != "" && !l.checkingOut {
		l.checkingOut = true
		a.warn("the sign-in message to "+l.user, a.relayPost(OpEdit, l.user, l.msg, relayCheckingName, relayCheckingText, nil, false))
	}
	return none("login finishing"), nil
}

// Modal is `discord inject modal`: a form's submission, its one field's value given, for every
// form the adapter knows (the API-key form, the sign-in form). Refused on a live instance.
func (a *Adapter) Modal(in Inbound, value string) (Reply, error) {
	if !a.cfg.DryRun {
		return Reply{}, a.refuse(in, "modal", CodeLiveInstance, "discord inject is for a dry-run instance")
	}
	switch {
	case IsAPIKeyModal(in.CustomID):
		return a.apiKeySubmitted(in, value)
	case IsLoginModal(in.CustomID):
		return a.loginCodeSubmitted(in, value)
	}
	return Reply{}, a.refuse(in, "modal", CodeBadArgs, "a custom id of "+strconv.Itoa(len(in.CustomID))+" bytes starting "+
		strconv.Quote(idPrefix(in.CustomID))+" is no form this bot sent") // not 04
}
