// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/session"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The login relay's Discord half (08-implementation-plan-credential-login.md, P51, second half)
// against a scripted relay: the adapter's command, button, form and edits in a dry run and on the
// live gateway's fake REST. The relay itself (the engine's child, the bounds, the rows) is
// internal/credentials' TestRelay; the two meet in internal/cli's TestRelayReload and the repro.
// Nothing here prints a link or a code: failures name lengths and names.

// testLink is the scripted relay's link: the stand-in's shape, long parameters the outbound mask
// would cut, so a body that carries it whole proves the link went past the mask.
const testLink = "https://example.invalid/authorize?code_challenge=AbCdEfGhIjKlMnOpQrStUvWxYzAbCdEfGhIjKlMnOpQrStUvWxYz0123456789ab&state=ZyXwVuTsRqPoNmLkJiHgFeDcBa012345"

// distinctCode is the distinctive bad code no record may hold.
const distinctCode = "zz-distinct-bad-code-zz"

// scriptRelay is the Credentials' login half as a script: StartLogin hands out nonces n1, n2, ...
// and, unless held, sends the link before it returns (as the relay may); SubmitCode records the
// code; CancelLogin ends the login with the reason's failed update, as the relay does. A nil
// scriptRelay refuses every start relay-off.
type scriptRelay struct {
	mu       sync.Mutex
	n        int
	logins   map[string]*scriptLogin // by nonce
	startErr error                   // the next StartLogin's refusal
	noLink   string                  // a failure reason sent at the start in place of the link
	noLinkLn string                  // with noLink, the engine line it carries
	holdLink bool                    // send nothing at the start; the test calls link
	starts   int
	codes    []string
	cancels  []string
}

type scriptLogin struct {
	user, id, nonce string
	notify          func(LoginUpdate)
}

func newScriptRelay() *scriptRelay { return &scriptRelay{logins: map[string]*scriptLogin{}} }

func (r *scriptRelay) StartLogin(user, id string, notify func(LoginUpdate)) (string, error) {
	if r == nil {
		return "", &session.Error{Code: CodeRelayOff, Message: "no relay in this test"}
	}
	r.mu.Lock()
	r.starts++
	if err := r.startErr; err != nil {
		r.startErr = nil
		r.mu.Unlock()
		return "", err
	}
	r.n++
	l := &scriptLogin{user: user, id: id, nonce: "n" + string(rune('0'+r.n)), notify: notify}
	r.logins[l.nonce] = l
	noLink, noLinkLn, hold := r.noLink, r.noLinkLn, r.holdLink
	r.mu.Unlock()
	switch {
	case noLink != "":
		r.end(l.nonce, LoginUpdate{Kind: LoginFailed, Reason: noLink, EngineLine: noLinkLn})
	case !hold:
		notify(LoginUpdate{Kind: LoginLink, Nonce: l.nonce, Link: testLink})
	}
	return l.nonce, nil
}

func (r *scriptRelay) SubmitCode(user, id, nonce, code string) error {
	if r == nil {
		return &session.Error{Code: CodeRelayEnded, Message: "this sign-in has ended"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.logins[nonce]
	switch {
	case l == nil || l.id != id:
		return &session.Error{Code: CodeRelayEnded, Message: "this sign-in has ended"}
	case l.user != user:
		return &session.Error{Code: CodeNotYours, Message: "this sign-in is another member's"}
	case strings.ContainsAny(code, "\r\n") || code == "":
		return &session.Error{Code: CodeBadArgs, Message: "the code is 1 to 1024 characters on one line"}
	}
	r.codes = append(r.codes, code)
	return nil
}

func (r *scriptRelay) CancelLogin(id, nonce, reason string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.cancels = append(r.cancels, reason)
	r.mu.Unlock()
	r.end(nonce, LoginUpdate{Kind: LoginFailed, Reason: reason})
}

// end sends a login's last update and forgets it.
func (r *scriptRelay) end(nonce string, u LoginUpdate) {
	r.mu.Lock()
	l := r.logins[nonce]
	delete(r.logins, nonce)
	r.mu.Unlock()
	if l != nil {
		u.Nonce = nonce
		l.notify(u)
	}
}

// link sends a held login's link.
func (r *scriptRelay) link(nonce string) {
	r.mu.Lock()
	l := r.logins[nonce]
	r.mu.Unlock()
	l.notify(LoginUpdate{Kind: LoginLink, Nonce: nonce, Link: testLink})
}

// relayConfig is the text harness's configuration with the relay key set.
func relayConfig(on bool) *config.Config {
	return &config.Config{Instance: config.Instance{InstanceName: "test", RoleGroups: map[string][]string{"trusted": {"10"}},
		Relay:    config.Relay{LoginByDirectMessage: on},
		Discord:  config.Discord{Mode: config.DiscordDryRun, NoticeChannelID: "300"},
		Defaults: config.Defaults{Mode: config.ModePolicy, Harness: config.HarnessFake, IdleTimeoutMinutes: 60, PromptTimeoutMinutes: 5}}}
}

// relayPosts is the outbox's posts to dm:<user>.
func relayPosts(a *Adapter, user string) []Post { return a.Outbox.Channel(relayDM(user)) }

// names is each post's op and text name.
func names(posts []Post) string {
	var out []string
	for _, p := range posts {
		out = append(out, string(p.Op)+" "+p.First)
	}
	return strings.Join(out, ", ")
}

// noSecret fails when any audit row, any outbox post (its JSON whole) or the log holds the link,
// its host, a code or the engine's words.
func noSecret(t *testing.T, st *store.Store, a *Adapter, logs ...string) {
	t.Helper()
	bad := []string{"example.invalid", "code_challenge", "good-code", distinctCode, "Invalid code"}
	evs, err := audit.Query(st, audit.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		line, _ := e.MarshalJSON()
		for _, b := range bad {
			if strings.Contains(string(line), b) {
				t.Errorf("audit row %d (%s) holds %q", e.Seq, e.Kind, b)
			}
		}
	}
	all, _ := json.Marshal(a.Outbox.Posts("", 0))
	for _, b := range bad {
		if bytes.Contains(all, []byte(b)) {
			t.Errorf("the outbox holds %q", b)
		}
	}
	for _, l := range logs {
		for _, b := range bad {
			if strings.Contains(l, b) {
				t.Errorf("a log holds %q", b)
			}
		}
	}
}

// TestLoginRelayDryRun: with the key on, /credential add answers 04's relay form; /credential
// login sends the link by direct message (the outbox's relay-link, its true length, no body or
// payload, the button) and answers Check your direct messages; the button opens the form; the
// form's code reaches the relay and the message becomes relay-checking, then relay-done; nothing
// holds the link or the code.
func TestLoginRelayDryRun(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }

	got, err := h.command("1001", "/credential add kind:subscription label:mine")
	if want := "cred-1 is added. Sign it in with /credential login id:cred-1; Broodforge sends you the link by direct message. It is your default."; err != nil || got != want {
		t.Errorf("add with the relay on: %q %v\nwant %q", got, err, want)
	}
	got, err = h.command("1001", "/credential login id:cred-1")
	if err != nil || got != checkDMText {
		t.Fatalf("login: %q %v", got, err)
	}
	posts := relayPosts(h.a, "1001")
	if len(posts) != 1 {
		t.Fatalf("relay posts: %s", names(posts))
	}
	p := posts[0]
	wantLen := utf8.RuneCountInString(relayLinkText(testLink))
	if p.Op != OpCreate || p.First != relayLinkName || p.Length != wantLen || p.Body != "" || p.Payload != nil ||
		len(p.Buttons) != 1 || p.Buttons[0].CustomID != "bfl:cred-1:n1" || p.Buttons[0].Label != "Enter code" {
		t.Errorf("the relay-link post: %+v (want length %d)", p, wantLen)
	}

	// The button: the form for its member; another member's click is not-yours.
	rep, err := h.a.Click(context.Background(), Inbound{User: "1001", CustomID: "bfl:cred-1:n1"})
	if err != nil || rep.Reply != ReplyModal || rep.Text != "bfm:login-code:cred-1:n1" {
		t.Errorf("click: %+v %v", rep, err)
	}
	if _, err := h.a.Click(context.Background(), Inbound{User: "1002", CustomID: "bfl:cred-1:n1"}); msgOf(err) != relayNotYoursText {
		t.Errorf("another member's click: %v", err)
	}
	// A code the relay refuses: its fixed sentence, the login waiting still.
	if _, err := h.a.Modal(Inbound{User: "1001", CustomID: "bfm:login-code:cred-1:n1"}, distinctCode+"\nx"); msgOf(err) != "the code is 1 to 1024 characters on one line" {
		t.Errorf("a refused code: %v", err)
	}
	rep, err = h.a.Modal(Inbound{User: "1001", CustomID: "bfm:login-code:cred-1:n1"}, "good-code")
	if err != nil || rep.Reply != "none" || rep.Text != "login finishing" {
		t.Errorf("form: %+v %v", rep, err)
	}
	if len(relay.codes) != 1 || relay.codes[0] != "good-code" {
		t.Errorf("the relay got %d codes", len(relay.codes))
	}
	relay.end("n1", LoginUpdate{Kind: LoginDone})
	if got := names(relayPosts(h.a, "1001")); got != "create relay-link, edit relay-checking, edit relay-done" {
		t.Errorf("relay posts: %s", got)
	}
	for _, p := range relayPosts(h.a, "1001")[1:] {
		if len(p.Buttons) != 0 || p.Body != "" {
			t.Errorf("an edit keeps its button or a body: %+v", p)
		}
	}
	// The login has ended: its button and form answer relay-ended.
	if _, err := h.a.Click(context.Background(), Inbound{User: "1001", CustomID: "bfl:cred-1:n1"}); msgOf(err) != relayEndedText {
		t.Errorf("click after the end: %v", err)
	}
	if _, err := h.a.Modal(Inbound{User: "1001", CustomID: "bfm:login-code:cred-1:n1"}, "good-code"); msgOf(err) != relayEndedText {
		t.Errorf("form after the end: %v", err)
	}
	noSecret(t, h.st, h.a)
}

// TestLoginRelayOff: with the key off, /credential login answers the host route and starts
// nothing, the relay present or not; with it on, the relay's relay-off and the held backend answer
// the host route too, and its other refusals are 04's lines.
func TestLoginRelayOff(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	if _, err := h.command("1001", "/credential add kind:subscription label:mine"); err != nil {
		t.Fatal(err)
	}
	host := loginOnHostText("cred-1", true, testHost) // 1001 is the owner here
	h.a.cfg.Config = func() *config.Config { return relayConfig(false) }
	if got, err := h.command("1001", "/credential login id:cred-1"); err != nil || got != host {
		t.Errorf("key off: %q %v", got, err)
	}
	if relay.starts != 0 || len(relayPosts(h.a, "1001")) != 0 {
		t.Errorf("key off started %d logins, %d relay posts", relay.starts, len(relayPosts(h.a, "1001")))
	}
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }
	for _, c := range []struct {
		err       error
		want      string
		isRefusal bool
	}{
		{&session.Error{Code: CodeRelayOff, Message: "off"}, host, false},
		{&session.Error{Code: CodeBackendHeld, Message: "held"}, host, false},
		{&session.Error{Code: CodeRelayBusy, Message: "busy"}, relayBusyText, true},
		{&session.Error{Code: CodeShuttingDown, Message: "stopping"}, relayStoppingText, true},
		{&session.Error{Code: codeSpawnFailed, Message: "no engine"}, host, false},
	} {
		relay.startErr = c.err
		got, err := h.command("1001", "/credential login id:cred-1")
		if c.isRefusal {
			got = msgOf(err)
		}
		if got != c.want {
			t.Errorf("start refused %v: %q %v, want %q", c.err, got, err, c.want)
		}
	}
	if len(relayPosts(h.a, "1001")) != 0 {
		t.Errorf("a refused start posted: %s", names(relayPosts(h.a, "1001")))
	}
}

// TestLoginRelayLateLink: a link that arrives after StartLogin has returned (the real relay's
// usual order) is waited for, and answers the command as one sent before it.
func TestLoginRelayLateLink(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	relay.holdLink = true
	h.creds.scriptRelay = relay
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }
	if _, err := h.command("1001", "/credential add kind:subscription label:mine"); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		text string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		text, err := h.command("1001", "/credential login id:cred-1")
		done <- answer{text, err}
	}()
	for {
		relay.mu.Lock()
		started := relay.logins["n1"] != nil
		relay.mu.Unlock()
		if started {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	relay.link("n1")
	if got := <-done; got.err != nil || got.text != checkDMText {
		t.Errorf("late link: %q %v", got.text, got.err)
	}
	if got := names(relayPosts(h.a, "1001")); got != "create relay-link" {
		t.Errorf("relay posts: %s", got)
	}
}

// TestLoginRelayFailures: a login that fails before its link answers the command relay-failed
// with 04's did-not-answer line and posts nothing; after the link, each reason's edit by name,
// and the engine's line masked in a failed exit's text.
func TestLoginRelayFailures(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }
	if _, err := h.command("1001", "/credential add kind:subscription label:mine"); err != nil {
		t.Fatal(err)
	}
	relay.noLink = reasonNoLink
	_, err := h.command("1001", "/credential login id:cred-1")
	var se *session.Error
	if !errors.As(err, &se) || se.Code != CodeRelayFailed || se.Message != relayNoAnswerText {
		t.Errorf("no link: %v", err)
	}
	relay.noLink = ""
	if n := len(relayPosts(h.a, "1001")); n != 0 {
		t.Errorf("no link posted %d", n)
	}
	for i, c := range []struct{ reason, name string }{
		{reasonNoCode, relayExpiredName}, {reasonExit, relayFailedName}, {reasonStatus, relayFailedName},
		{reasonRecord, relayFailedName}, {reasonTimeout, relayFailedName}, {reasonReplaced, relayReplacedName},
		{reasonRelayOff, relayOffName}, {reasonShutdown, relayEndedName},
	} {
		if _, err := h.command("1001", "/credential login id:cred-1"); err != nil {
			t.Fatal(err)
		}
		nonce := "n" + string(rune('0'+i+2))
		relay.end(nonce, LoginUpdate{Kind: LoginFailed, Reason: c.reason, EngineLine: "Invalid code"})
		posts := relayPosts(h.a, "1001")
		if last := posts[len(posts)-1]; last.Op != OpEdit || last.First != c.name || len(last.Buttons) != 0 {
			t.Errorf("%s: last post %+v", c.reason, last)
		}
	}
	for _, c := range []struct{ reason, line, want string }{
		{reasonExit, "Invalid code", "Login failed: Invalid code."},
		{reasonExit, "", relayExitBareText},
		{reasonExit, "token sk-ant-api03-abcdefghijklmnop leaked.", "Login failed: token [masked] leaked."},
		{reasonNoCode, "x", relayNoCodeText},
		{reasonStatus, "x", relayNotConfirmedText},
		{reasonRelayOff, "x", relayOffText("cred-1")},
		{reasonShutdown, "x", relayStoppingText},
		{reasonRecord, "x", relayNotRecordedText},
		{"other", "x", relayEndedText},
	} {
		if _, text := relayEndText("cred-1", c.reason, c.line); text != c.want {
			t.Errorf("%s %q: %q, want %q", c.reason, c.line, text, c.want)
		}
	}
	noSecret(t, h.st, h.a)
}

// TestLoginRelayLive: on the live gateway's fake REST, the direct message carries the whole link
// unmasked with the suppress-embeds flag and the button; a guild-less click with the relay's id
// gets the form at once; the guild-less submission is acknowledged with a deferred update and
// the message edited twice; a guild-less click with another custom id is dropped as another
// guild's; Discord's 50007 cancels the login dm-refused and answers 04's line.
func TestLoginRelayLive(t *testing.T) {
	h := newLiveHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	base := h.a.cfg.Config()
	on := *base
	on.Instance.Relay.LoginByDirectMessage = true
	h.a.cfg.Config = func() *config.Config { return &on }
	if _, _, err := h.svc.Register("1001", "Ada Example", "ada@example.com", "1001"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.creds.Add("1001", kindSubscription, "mine", nil); err != nil {
		t.Fatal(err)
	}
	login := `{"id":"1","name":"credential","type":1,"options":[{"name":"login","type":1,"options":[{"name":"id","type":3,"value":"cred-1"}]}]}`
	h.g.onInteraction(interaction(t, slashJSON("41", testLobby, login)))
	dm, ok := h.rest.find("CreateMessage", func(c restCall) bool { return c.args[0] == "6000" })
	var body struct {
		Content    string
		Flags      int
		Components []struct {
			Components []struct {
				CustomID string `json:"custom_id"`
				Label    string
			}
		}
	}
	if !ok || json.Unmarshal([]byte(dm.body), &body) != nil || body.Content != relayLinkText(testLink) || body.Flags != 4 ||
		len(body.Components) != 1 || len(body.Components[0].Components) != 1 || body.Components[0].Components[0].CustomID != "bfl:cred-1:n1" {
		t.Fatalf("the direct message: found %v, %d bytes, flags %d\n", ok, len(body.Content), body.Flags)
	}
	if c, ok := h.rest.find("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-41" }); !ok || content(c) != checkDMText {
		t.Errorf("the command's answer: %+v", c)
	}

	// The guild-less click: the form at once, its custom id and 04's title and label.
	click := `{"id":"42","application_id":"` + testApp + `","type":3,"token":"tok-42","version":1,` +
		`"channel":{"id":"6000","type":1},"user":{"id":"1001","username":"ada"},` +
		`"message":{"id":"8001","channel_id":"6000","content":"","author":{"id":"` + testBot + `","username":"bf"}},` +
		`"data":{"custom_id":"bfl:cred-1:n1","component_type":2}}`
	h.g.onInteraction(interaction(t, click))
	c, ok := h.rest.find("CreateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-42" })
	if !ok || !strings.Contains(c.body, `"type":9`) || !strings.Contains(c.body, `"custom_id":"bfm:login-code:cred-1:n1"`) ||
		!strings.Contains(c.body, `"title":"Sign-in code"`) || !strings.Contains(c.body, `"label":"Code"`) {
		t.Errorf("the click's form: %+v", c)
	}

	// The guild-less submission: a deferred update, the code to the relay, the edits.
	submit := `{"id":"43","application_id":"` + testApp + `","type":5,"token":"tok-43","version":1,` +
		`"channel":{"id":"6000","type":1},"user":{"id":"1001","username":"ada"},` +
		`"data":{"custom_id":"bfm:login-code:cred-1:n1","components":[{"type":18,"component":{"type":4,"custom_id":"code","value":"good-code"}}]}}`
	h.g.onInteraction(interaction(t, submit))
	if c, ok := h.rest.find("CreateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-43" }); !ok || c.body != `{"type":6}` {
		t.Errorf("the submission's acknowledgement: %+v", c)
	}
	if len(relay.codes) != 1 || relay.codes[0] != "good-code" {
		t.Fatalf("the relay got %d codes", len(relay.codes))
	}
	relay.end("n1", LoginUpdate{Kind: LoginDone})
	var edits []string
	for _, c := range h.rest.calls {
		if c.name == "UpdateMessage" && c.args[0] == "6000" {
			edits = append(edits, content(c))
			if !strings.Contains(c.body, `"flags":4`) || !strings.Contains(c.body, `"components":[]`) {
				t.Errorf("an edit without the flag or with its button: %s", c.body)
			}
		}
	}
	if len(edits) != 2 || edits[0] != relayCheckingText || edits[1] != relayDoneText("cred-1") {
		t.Errorf("the edits: %q", edits)
	}

	// A guild-less click with another custom id: answered and dropped, as another guild's.
	other := strings.Replace(strings.Replace(click, "bfl:cred-1:n1", "bf:s0001:end", 1), `"id":"42"`, `"id":"44"`, 1)
	other = strings.Replace(other, "tok-42", "tok-44", 1)
	h.g.onInteraction(interaction(t, other))
	if c, ok := h.rest.find("CreateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-44" }); !ok || content(dataOf(c)) != otherGuildText {
		t.Errorf("another guild-less click: %+v", c)
	}

	// 50007: the login is cancelled dm-refused and the command answers 04's line.
	h.rest.noDM = true
	h.g.onInteraction(interaction(t, slashJSON("45", testLobby, login)))
	if c, ok := h.rest.find("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-45" }); !ok || content(c) != dmRefusedText {
		t.Errorf("50007's answer: %+v", c)
	}
	if len(relay.cancels) != 1 || relay.cancels[0] != ReasonDMRefused {
		t.Errorf("cancels %v", relay.cancels)
	}
	noSecret(t, h.st, h.a, h.log.String())
	for _, call := range h.rest.calls {
		if call.name != "CreateMessage" && strings.Contains(call.body, "example.invalid") {
			t.Errorf("%s carries the link", call.name)
		}
	}
}

// dataOf is an interaction response's data as a call, for content.
func dataOf(c restCall) restCall {
	var r struct{ Data json.RawMessage }
	_ = json.Unmarshal([]byte(c.body), &r)
	return restCall{body: string(r.Data)}
}

// TestLogDropsBody: the gateway's logger prints a record without its body attribute, at Error
// and through With, the other attributes kept.
func TestLogDropsBody(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(dropBody{slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelWarn})})
	logger.Error("error unmarshalling response body", slog.String("endpoint", "/channels/6000/messages"), slog.String("code", "400"),
		slog.String("body", `{"content":"Sign in at `+testLink+`"}`))
	logger.With(slog.String("body", testLink), slog.String("route", "r")).Warn("rate limit exceeded", slog.Int("retry_after", 2))
	logger.Debug("new request", slog.String("body", testLink)) // under the level: nothing
	got := out.String()
	if strings.Contains(got, "example.invalid") || strings.Contains(got, "body=") {
		t.Errorf("the log keeps the body:\n%s", got)
	}
	if !strings.Contains(got, "endpoint=/channels/6000/messages") || !strings.Contains(got, "code=400") ||
		!strings.Contains(got, "route=r") || !strings.Contains(got, "retry_after=2") || strings.Count(got, "\n") != 2 {
		t.Errorf("the log lost a record or another attribute:\n%s", got)
	}
}

// TestLoginRelayEarlyExit: an engine that exits before its link answers the command with 04's
// failed-exit line and its masked last line, as an ephemeral answer, not a refusal, so no audit
// row holds the engine's words; with no line, the bare form.
func TestLoginRelayEarlyExit(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }
	if _, err := h.command("1001", "/credential add kind:subscription label:mine"); err != nil {
		t.Fatal(err)
	}
	relay.noLink, relay.noLinkLn = reasonExit, "Invalid code"
	if got, err := h.command("1001", "/credential login id:cred-1"); err != nil || got != "Login failed: Invalid code." {
		t.Errorf("an early exit: %q %v", got, err)
	}
	relay.noLinkLn = "token sk-ant-api03-abcdefghijklmnop leaked"
	if got, err := h.command("1001", "/credential login id:cred-1"); err != nil || got != "Login failed: token [masked] leaked." {
		t.Errorf("an early exit, masked: %q %v", got, err)
	}
	relay.noLinkLn = ""
	if got, err := h.command("1001", "/credential login id:cred-1"); err != nil || got != relayExitBareText {
		t.Errorf("an early exit with no line: %q %v", got, err)
	}
	if n := len(relayPosts(h.a, "1001")); n != 0 {
		t.Errorf("an early exit posted %d", n)
	}
	evs, err := audit.Query(h.st, audit.Filter{Kinds: []audit.Kind{audit.KindActionRefused}})
	if err != nil || len(evs) != 0 {
		t.Errorf("an early exit wrote %d action-refused rows (%v)", len(evs), err)
	}
	noSecret(t, h.st, h.a)
}

// TestLoginRelayClickAfterKeyOff: off is off at the button and the form. A login started with
// the key on, the configuration then switched to the key off before any cancel lands: the button
// opens no form and the form takes no code, each answering relay-ended.
func TestLoginRelayClickAfterKeyOff(t *testing.T) {
	h := newTextHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	h.a.cfg.Config = func() *config.Config { return relayConfig(true) }
	if _, err := h.command("1001", "/credential add kind:subscription label:mine"); err != nil {
		t.Fatal(err)
	}
	if got, err := h.command("1001", "/credential login id:cred-1"); err != nil || got != checkDMText {
		t.Fatalf("login: %q %v", got, err)
	}
	h.a.cfg.Config = func() *config.Config { return relayConfig(false) }
	rep, err := h.a.Click(context.Background(), Inbound{User: "1001", CustomID: "bfl:cred-1:n1"})
	if rep.Reply == ReplyModal || msgOf(err) != relayEndedText {
		t.Errorf("a click with the key off: %+v %v", rep, err)
	}
	if _, err := h.a.Modal(Inbound{User: "1001", CustomID: "bfm:login-code:cred-1:n1"}, "good-code"); msgOf(err) != relayEndedText {
		t.Errorf("a form with the key off: %v", err)
	}
	if len(relay.codes) != 0 {
		t.Errorf("a code reached the relay with the key off")
	}
}

// TestLoginRelayGuildlessForged: guild-less forged clicks and submissions on the live gateway (the
// login another member's, a forged nonce, a malformed id, an extra segment, the API-key form
// without a guild): no code reaches the relay, no click gets the form (type 9), and the API-key
// form gets the other-guild answer. A regression guard.
func TestLoginRelayGuildlessForged(t *testing.T) {
	h := newLiveHarness(t)
	relay := newScriptRelay()
	h.creds.scriptRelay = relay
	on := *h.a.cfg.Config()
	on.Instance.Relay.LoginByDirectMessage = true
	h.a.cfg.Config = func() *config.Config { return &on }
	if _, _, err := h.svc.Register("1001", "Ada Example", "ada@example.com", "1001"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.creds.Add("1001", kindSubscription, "mine", nil); err != nil {
		t.Fatal(err)
	}
	login := `{"id":"1","name":"credential","type":1,"options":[{"name":"login","type":1,"options":[{"name":"id","type":3,"value":"cred-1"}]}]}`
	h.g.onInteraction(interaction(t, slashJSON("50", testLobby, login)))
	if c, ok := h.rest.find("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-50" }); !ok || content(c) != checkDMText {
		t.Fatalf("the login did not start: %+v", c)
	}
	dmInteraction := func(id, user, typ, data string) string {
		return `{"id":"` + id + `","application_id":"` + testApp + `","type":` + typ + `,"token":"tok-` + id + `","version":1,` +
			`"channel":{"id":"6000","type":1},"user":{"id":"` + user + `","username":"u"},` +
			`"message":{"id":"8001","channel_id":"6000","content":"","author":{"id":"` + testBot + `","username":"bf"}},"data":` + data + `}`
	}
	click := func(customID string) string { return `{"custom_id":"` + customID + `","component_type":2}` }
	submit := func(customID string) string {
		return `{"custom_id":"` + customID + `","components":[{"type":18,"component":{"type":4,"custom_id":"code","value":"` + distinctCode + `"}}]}`
	}
	n := 60
	next := func() string { n++; return strconv.Itoa(n) }
	for _, c := range []struct{ user, customID string }{
		{"1002", "bfl:cred-1:n1"},       // another member
		{"1001", "bfl:cred-1:forged"},   // a forged nonce
		{"1001", "bfl:cred-1"},          // malformed
		{"1001", "bfl:cred-1:n1:extra"}, // an extra segment
		{"1001", "bfl:cred-9:n1"},       // another credential
	} {
		id := next()
		h.g.onInteraction(interaction(t, dmInteraction(id, c.user, "3", click(c.customID))))
		if r, ok := h.rest.find("CreateInteractionResponse", func(r restCall) bool { return r.args[1] == "tok-"+id }); !ok || strings.Contains(r.body, `"type":9`) {
			t.Errorf("click %q by %s: %+v", c.customID, c.user, r)
		}
	}
	for _, c := range []struct{ user, customID string }{
		{"1002", "bfm:login-code:cred-1:n1"},
		{"1001", "bfm:login-code:cred-1:forged"},
		{"1001", "bfm:login-code:cred-1"},
		{"1001", "bfm:login-code:cred-1:n1:extra"},
	} {
		h.g.onInteraction(interaction(t, dmInteraction(next(), c.user, "5", submit(c.customID))))
	}
	if len(relay.codes) != 0 {
		t.Errorf("%d forged codes reached the relay", len(relay.codes))
	}
	id := next()
	h.g.onInteraction(interaction(t, dmInteraction(id, "1001", "5", `{"custom_id":"bfm:api-key:mine","components":[{"type":18,"component":{"type":4,"custom_id":"key","value":"sk-ant-api03-abcdefghijklmnopqrstuv"}}]}`)))
	if r, ok := h.rest.find("CreateInteractionResponse", func(r restCall) bool { return r.args[1] == "tok-"+id }); !ok || content(dataOf(r)) != otherGuildText {
		t.Errorf("the guild-less API-key form: %+v", r)
	}
	noSecret(t, h.st, h.a, h.log.String())
}

// TestLoginRelayAnswerContext: the deferred answer to /credential login goes out on a context of
// its own, live although the interaction's ran out while the command waited for the link.
func TestLoginRelayAnswerContext(t *testing.T) {
	h := newLiveHarness(t)
	relay := newScriptRelay()
	relay.holdLink = true
	h.creds.scriptRelay = relay
	on := *h.a.cfg.Config()
	on.Instance.Relay.LoginByDirectMessage = true
	h.a.cfg.Config = func() *config.Config { return &on }
	if _, _, err := h.svc.Register("1001", "Ada Example", "ada@example.com", "1001"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.creds.Add("1001", kindSubscription, "mine", nil); err != nil {
		t.Fatal(err)
	}
	h.g.callTimeout = 100 * time.Millisecond
	var mu sync.Mutex
	var seen []error
	h.g.answerHook = func(ctx context.Context) {
		mu.Lock()
		seen = append(seen, ctx.Err())
		mu.Unlock()
	}
	login := `{"id":"1","name":"credential","type":1,"options":[{"name":"login","type":1,"options":[{"name":"id","type":3,"value":"cred-1"}]}]}`
	done := make(chan struct{})
	go func() {
		h.g.onInteraction(interaction(t, slashJSON("70", testLobby, login)))
		close(done)
	}()
	for {
		relay.mu.Lock()
		started := relay.logins["n1"] != nil
		relay.mu.Unlock()
		if started {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(3 * h.g.callTimeout) // the interaction's own context has run out
	relay.link("n1")
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0] != nil {
		t.Errorf("the answer's context: %v", seen)
	}
	if c, ok := h.rest.find("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-70" }); !ok || content(c) != checkDMText {
		t.Errorf("the answer: %+v", c)
	}
}
