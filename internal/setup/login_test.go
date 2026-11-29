// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/audit"
	"github.com/jasondorjeshort/broodforge/internal/cli"
	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/control/controltest"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/session"
	"github.com/jasondorjeshort/broodforge/internal/setup"
	"github.com/jasondorjeshort/broodforge/internal/store"
)

// The sign-in on a same-account root (P48; decisions/0027-setup-guided.md, The sign-in on a
// same-account root): setup login against a bot serving the real register and credential
// handlers on a test root, the login stand-in (internal/tools/loginstandin) as engine.path, and
// stdin a pipe the test writes between its own acts. The stand-in's link and the codes are never
// put in the test's own output: a failure prints stderr with every link replaced.

// The placeholders a person is registered with; the log and stdout must hold neither.
const (
	adaName, adaEmail     = "Ada Example", "ada@example.com"
	graceName, graceEmail = "Grace Example", "grace@example.com"
)

// loginStandin builds the login stand-in once per TestLogin into dir and returns its path.
func loginStandin(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "github.com/jasondorjeshort/broodforge/internal/tools/loginstandin")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build the login stand-in: %v: %s", err, out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one file in %s: %v", dir, err)
	}
	return filepath.ToSlash(filepath.Join(dir, entries[0].Name()))
}

// loginBot is a bot on a test root: the real register and credential handlers over the root's
// store, and status answering ok.
type loginBot struct {
	t                *testing.T
	root, name, addr string
	creds            *credentials.Service
	srv              *control.Server
	served           chan error
	st               *store.Store
	closed           bool
	keyFile          string
}

// newLoginBot is a fresh root with a complete enough instance file (engine.path, spawn.backend),
// one project whose lobby is 300, and its bot serving.
func newLoginBot(t *testing.T, engine, backend string) *loginBot {
	t.Helper()
	root, name, addr := controltest.Root(t)
	keyFile := filepath.ToSlash(filepath.Join(root, "test.key"))
	inst := fmt.Sprintf(`{ "schemaVersion": 1, "instanceName": %q,
  "credentials": { "keyFile": %q },
  "engine": { "path": %q },
  "spawn": { "backend": %q } }
`, name, keyFile, engine, backend)
	if err := os.WriteFile(filepath.Join(root, "config", "instance.json"), []byte(inst), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "config", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	proj := `{ "schemaVersion": 1, "channels": { "300": {"reach":"code","roles":{"start":["trusted"],"contribute":["trusted"],"answer":["trusted"]}} } }` + "\n"
	if err := os.WriteFile(filepath.Join(root, "config", "projects", "demo.json"), []byte(proj), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.Init(keyFile); err != nil {
		t.Fatal(err)
	}
	b := &loginBot{t: t, root: root, name: name, addr: addr, keyFile: keyFile}
	b.serve()
	return b
}

// serve opens the root's store and serves the handlers at its address until close.
func (b *loginBot) serve() {
	t := b.t
	t.Helper()
	st, err := store.Create(b.root)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := credentials.NewService(st, audit.NewWriter(nil), credentials.Config{Root: b.root, KeyFile: b.keyFile})
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New(session.Config{Root: b.root, Instance: b.name, Store: st, Audit: audit.NewWriter(nil)})
	reg := control.NewRegistry()
	cli.SessionHandlers(sess)(reg)
	cli.CredentialHandlers(svc, nil)(reg)
	reg.Handle("status", func(context.Context, *control.Call) (json.RawMessage, error) {
		return json.RawMessage(`{"config":"ok"}`), nil
	})
	srv, err := control.Listen(b.addr, reg)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	b.st, b.creds, b.srv, b.served, b.closed = st, svc, srv, make(chan error, 1), false
	go func() { b.served <- srv.Serve() }()
	t.Cleanup(b.close)
}

// close stops the bot: the server, then its store.
func (b *loginBot) close() {
	if b.closed {
		return
	}
	b.closed = true
	if err := b.srv.Close(); err != nil {
		b.t.Errorf("close: %v", err)
	}
	if err := <-b.served; err != nil {
		b.t.Errorf("serve: %v", err)
	}
	b.st.Close()
}

// do is one call to the bot.
func (b *loginBot) do(cmd, args string) json.RawMessage {
	b.t.Helper()
	res, err := control.Do(context.Background(), b.addr, cmd, json.RawMessage(args), nil)
	if err != nil {
		b.t.Fatalf("%s %s: %v", cmd, args, err)
	}
	return res
}

func (b *loginBot) register(user, name, email string) {
	b.t.Helper()
	b.do("register", fmt.Sprintf(`{"user":%q,"name":%q,"email":%q}`, user, name, email))
}

// add adds a credential through the bot and returns its id; an api-key's value is a fixed one.
func (b *loginBot) add(kind, user, label string) string {
	b.t.Helper()
	value := ""
	if kind == credentials.KindAPIKey {
		value = "scratch"
	}
	var rec struct{ ID string }
	if err := json.Unmarshal(b.do("credential.add", fmt.Sprintf(`{"kind":%q,"user":%q,"label":%q,"value":%q}`, kind, user, label, value)), &rec); err != nil {
		b.t.Fatal(err)
	}
	return rec.ID
}

func (b *loginBot) status(id string) string {
	b.t.Helper()
	r, err := b.creds.Show(id)
	if err != nil {
		b.t.Fatal(err)
	}
	return r.Status
}

// def is the registration's default credential, "" for none.
func (b *loginBot) def(user string) string {
	b.t.Helper()
	var d string
	if err := b.st.Query("SELECT coalesce(default_credential_id, '') FROM registration WHERE user_id = ?", []store.Value{store.Text(user)},
		func(r *store.Row) error { d = r.Text(0); return nil }); err != nil {
		b.t.Fatal(err)
	}
	return d
}

// loginRows is the number of credential-login audit rows.
func (b *loginBot) loginRows() int {
	b.t.Helper()
	n := 0
	if err := b.st.Query("SELECT count(*) FROM audit_event WHERE kind = 'credential-login'", nil,
		func(r *store.Row) error { n = int(r.Int(0)); return nil }); err != nil {
		b.t.Fatal(err)
	}
	return n
}

// walk is one setup login in flight: stdin a pipe the test writes, stdout and stderr read as
// they come.
type walk struct {
	t       *testing.T
	in      *os.File
	out     syncBuffer
	errOut  syncBuffer
	pos     int
	done    chan error
	err     error
	ended   bool
	logFile string
}

func (b *loginBot) walk(t *testing.T, id string, mod ...func(*setup.LoginOptions)) *walk {
	t.Helper()
	return b.walkIn(t, context.Background(), nil, id, mod...)
}

// walkIn is walk with the run's context and its Env changed by envMod (nil: unchanged).
func (b *loginBot) walkIn(t *testing.T, ctx context.Context, envMod func(*setup.Env), id string, mod ...func(*setup.LoginOptions)) *walk {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w := &walk{t: t, in: pw, done: make(chan error, 1), logFile: filepath.Join(b.root, "data", "setup.log")}
	o := setup.LoginOptions{Root: b.root, Credential: id, Guided: true}
	for _, m := range mod {
		m(&o)
	}
	env := setup.Env{Stdin: pr, Stdout: &w.out, Stderr: &w.errOut, LookupEnv: func(string) (string, bool) { return "", false }}
	if envMod != nil {
		envMod(&env)
	}
	go func() { w.done <- setup.Login(ctx, o, env) }()
	t.Cleanup(func() {
		_ = pw.Close()
		if !w.ended {
			select {
			case <-w.done:
			case <-time.After(30 * time.Second):
				t.Error("setup login did not end after stdin closed")
			}
		}
		_ = pr.Close()
	})
	return w
}

var links = regexp.MustCompile(`https://\S+`)

// shown is stderr with every link replaced, for a failure's message.
func (w *walk) shown() string { return links.ReplaceAllString(w.errOut.String(), "<link>") }

// see waits until text is on stderr after the last text seen.
func (w *walk) see(text string) {
	w.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s := w.errOut.String()
		if i := strings.Index(s[w.pos:], text); i >= 0 {
			w.pos += i + len(text)
			return
		}
		select {
		case err := <-w.done:
			w.ended, w.err = true, err
			w.done <- err
			w.t.Fatalf("setup login ended (%v) before %q:\n%s", err, text, w.shown())
		default:
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("no %q on stderr:\n%s", text, w.shown())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// say writes one answer line.
func (w *walk) say(line string) {
	w.t.Helper()
	if _, err := w.in.WriteString(line + "\n"); err != nil {
		w.t.Fatal(err)
	}
}

// end waits for the walk's end and returns its stdout and refusal code.
func (w *walk) end() (string, string) {
	w.t.Helper()
	if !w.ended {
		select {
		case w.err = <-w.done:
			w.ended = true
		case <-time.After(60 * time.Second):
			w.t.Fatalf("setup login did not end:\n%s", w.shown())
		}
	}
	return w.out.String(), code(w.err)
}

// secretFree fails when the log or stdout holds the link, a code or a person's name or email.
func (w *walk) secretFree() {
	w.t.Helper()
	b, _ := os.ReadFile(w.logFile)
	for _, where := range []struct{ name, text string }{{"data/setup.log", string(b)}, {"stdout", w.out.String()}} {
		for _, s := range []string{"https://", "example.invalid", "good-code", "bad-code", adaName, adaEmail, graceName, graceEmail} {
			if strings.Contains(where.text, s) {
				w.t.Errorf("%s holds %q", where.name, s)
			}
		}
	}
}

func TestLogin(t *testing.T) {
	engine := loginStandin(t, t.TempDir())
	S := setup.Texts
	// wrapf is the text with each %s filled in order, wrapped as a paragraph is printed.
	wrapf := func(id string, args ...string) string {
		text := S[id]
		for _, a := range args {
			text = strings.Replace(text, "%s", a, 1)
		}
		return setup.Wrap(text)
	}

	t.Run("nobody registered, then one confirmed; no credential, then a subscription signed in", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		w := b.walk(t, "")
		w.see(S["S10.ask"])
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(S["S10.register-head"])
		w.see(wrapf("S10.register", S["S10.server-unknown"]))
		w.see(S["S10.register-prompt"])
		w.say("") // Enter, and still nobody
		w.see(setup.Wrap(S["S10.noreg"]))
		b.register("1001", adaName, adaEmail)
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("y")
		w.see(S["S10.credential"])
		w.see(S["S10.credential-prompt"])
		w.say("") // Enter, and still no credential
		w.see(wrapf("S10.nocred", adaName))
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		w.say("")
		w.see(S["S10.signin"])
		w.see("https://example.invalid/authorize?")
		w.see(S["S10.code"])
		w.say("good-code")
		w.see(wrapf("S10.signedin", sub))
		w.see(wrapf("S10.default", adaName, sub))
		host := setup.HostCommand(b.root)
		w.see(fmt.Sprintf(S["S10.done"], adaName, "demo", host, "300", host))
		out, c := w.end()
		if c != "" || out != "login  done  "+sub+"  1001\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		if b.status(sub) != credentials.StatusUsable || b.def("1001") != sub || b.loginRows() != 1 {
			t.Errorf("status %s, default %q, credential-login rows %d", b.status(sub), b.def("1001"), b.loginRows())
		}
		log, _ := os.ReadFile(w.logFile)
		if !strings.Contains(string(log), "  login  done  "+sub+"  1001\n") {
			t.Errorf("data/setup.log lacks the record:\n%s", log)
		}
		w.secretFree()
	})

	t.Run("several registered, one picked; several credentials, one picked", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		b.register("1002", graceName, graceEmail)
		key := b.add(credentials.KindAPIKey, "1002", "key")
		sub := b.add(credentials.KindSubscription, "1002", "pc")
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("y")
		w.see(S["S10.who-head"] + "\n  1. " + adaName + "   (Discord user 1001)\n  2. " + graceName + "   (Discord user 1002)\n  r. Read the list again\n")
		w.see(S["S10.who-prompt"])
		w.say("r")
		w.see(S["S10.who-prompt"])
		w.say("3")
		w.see(fmt.Sprintf(S["S0.number-r"], 2))
		w.say("2")
		w.see(fmt.Sprintf(S["S10.which-head"], graceName))
		w.see(fmt.Sprintf("  1. %s   api-key, \"key\", usable\n  2. %s   subscription, \"pc\", needs-login\n", key, sub))
		w.see(S["S10.which-prompt"])
		w.say("2")
		w.see(S["S10.code"])
		w.say("good-code")
		w.see(wrapf("S10.default", graceName, sub))
		out, c := w.end()
		if c != "" || out != "login  done  "+sub+"  1002\n" || b.status(sub) != credentials.StatusUsable || b.def("1002") != sub {
			t.Errorf("code %q, stdout %q, status %s, default %q", c, out, b.status(sub), b.def("1002"))
		}
		w.secretFree()
	})

	t.Run("a sign-in that exits 1, then a good one", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(S["S10.code"])
		w.say("bad-code")
		w.see(wrapf("S10.failed", fmt.Sprintf(S["S10.failed-exit"], "1")))
		if b.status(sub) != credentials.StatusNeedsLogin {
			t.Errorf("a failed sign-in left %s", b.status(sub))
		}
		w.say("")
		w.see(S["S10.signin"])
		w.see(S["S10.code"])
		w.say("good-code")
		w.see(wrapf("S10.signedin", sub))
		out, c := w.end()
		if c != "" || out != "login  done  "+sub+"  1001\n" || b.status(sub) != credentials.StatusUsable {
			t.Errorf("code %q, stdout %q, status %s", c, out, b.status(sub))
		}
		w.secretFree()
	})

	t.Run("exit 0 but auth status 1: nothing recorded", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		if err := os.WriteFile(filepath.Join(b.root, "harness", sub, "standin-no-marker"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(S["S10.code"])
		w.say("good-code")
		w.see(wrapf("S10.failed", S["S10.failed-status"]))
		w.say("s")
		out, c := w.end()
		if c != "" || out != "login  skipped  "+sub+"  1001\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		if b.status(sub) != credentials.StatusNeedsLogin || b.def("1001") != "" || b.loginRows() != 0 {
			t.Errorf("status %s, default %q, credential-login rows %d: something was recorded", b.status(sub), b.def("1001"), b.loginRows())
		}
		w.secretFree()
	})

	t.Run("an api-key credential, no sign-in", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		key := b.add(credentials.KindAPIKey, "1001", "key")
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(wrapf("S10.default", adaName, key))
		out, c := w.end()
		if c != "" || out != "login  done  "+key+"  1001\n" || b.def("1001") != key {
			t.Errorf("code %q, stdout %q, default %q", c, out, b.def("1001"))
		}
		if strings.Contains(w.errOut.String(), S["S10.signin"]) {
			t.Errorf("an api-key credential was signed in:\n%s", w.shown())
		}
		w.secretFree()
	})

	t.Run("with an id: a usable default is kept", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		key := b.add(credentials.KindAPIKey, "1001", "key")
		b.do("register.set-default", `{"user":"1001","credential":"`+key+`"}`)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		w := b.walk(t, sub)
		w.see(S["S10.signin"])
		w.see(S["S10.code"])
		w.say("good-code")
		w.see(wrapf("S10.signedin", sub))
		w.see(wrapf("S10.default-kept", adaName, key))
		out, c := w.end()
		if c != "" || out != "login  done  "+sub+"  1001\n" || b.def("1001") != key || b.status(sub) != credentials.StatusUsable {
			t.Errorf("code %q, stdout %q, default %q, status %s", c, out, b.def("1001"), b.status(sub))
		}
		if strings.Contains(w.errOut.String(), S["S10.ask-question"]) || strings.Contains(w.errOut.String(), S["S10.kept-question"]) {
			t.Errorf("a question with an id:\n%s", w.shown())
		}
		w.secretFree()
	})

	t.Run("people ready already are kept, then the question", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		key := b.add(credentials.KindAPIKey, "1001", "key")
		b.do("register.set-default", `{"user":"1001","credential":"`+key+`"}`)
		w := b.walk(t, "")
		w.see(fmt.Sprintf(S["S10.kept"], adaName, key) + "\n")
		w.see(S["S10.kept-question"])
		w.say("")
		host := setup.HostCommand(b.root)
		w.see(fmt.Sprintf(S["S10.later"], host, "demo", host, "300"))
		out, c := w.end()
		if c != "" || out != "login  kept  "+key+"  1001\nlogin  skipped  -  -\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		w.secretFree()
	})

	t.Run("a credential removed between the pick and the record", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(S["S10.code"])
		b.do("credential.remove", `{"id":"`+sub+`"}`)
		w.say("good-code")
		w.see(wrapf("S10.refused", sub+" is removed", sub))
		w.say("") // choose again: the lists are read again
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(S["S10.credential"]) // the removed one cannot serve
		w.say("s")
		out, c := w.end()
		if c != "" || out != "login  refused  "+sub+"  1001\nlogin  skipped  -  1001\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		log, _ := os.ReadFile(w.logFile)
		if !strings.Contains(string(log), "  login  refused  "+sub+"  1001\n") {
			t.Errorf("data/setup.log lacks the refused record:\n%s", log)
		}
		w.secretFree()
	})

	t.Run("s at each wait", func(t *testing.T) {
		for _, c := range []struct {
			name    string
			prepare func(b *loginBot)
			answers []string
			last    string // the wait's text, seen before its s
		}{
			{"no at S10.ask", nil, []string{"n"}, S["S10.ask-question"]},
			{"10a", nil, []string{"", "s"}, S["S10.register-prompt"]},
			{"S10.noreg", nil, []string{"", "", "s"}, setup.Wrap(S["S10.noreg"])},
			{"10b", func(b *loginBot) { b.register("1001", adaName, adaEmail) }, []string{"", "", "s"}, S["S10.credential-prompt"]},
			{"S10.nocred", func(b *loginBot) { b.register("1001", adaName, adaEmail) }, []string{"", "", "", "s"}, wrapf("S10.nocred", adaName)},
			{"S10.code", func(b *loginBot) {
				b.register("1001", adaName, adaEmail)
				b.add(credentials.KindSubscription, "1001", "pc")
			}, []string{"", "", "s"}, S["S10.code"]},
		} {
			t.Run(c.name, func(t *testing.T) {
				b := newLoginBot(t, engine, "same-account")
				if c.prepare != nil {
					c.prepare(b)
				}
				w := b.walk(t, "")
				for _, a := range c.answers {
					w.say(a)
				}
				out, code := w.end()
				if lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n"); code != "" || len(lines) != 1 || !strings.HasPrefix(lines[0], "login  skipped  ") {
					t.Errorf("code %q, stdout %q:\n%s", code, out, w.shown())
				}
				host := setup.HostCommand(b.root)
				w.see(c.last)
				w.see(fmt.Sprintf(S["S10.later"], host, "demo", host, "300"))
				w.secretFree()
			})
		}
	})

	t.Run("the bot stops answering mid-step", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		w := b.walk(t, "")
		w.see(S["S10.ask-question"])
		w.say("")
		w.see(wrapf("S10.one", adaName, "1001"))
		w.say("")
		w.see(S["S10.credential-prompt"])
		b.close()
		w.say("")
		host := setup.HostCommand(b.root)
		w.see(wrapf("S10.gone", host, host))
		out, c := w.end()
		if c != control.CodeNotRunning && c != control.CodeConnectionLost || out != "" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		if setup.AfterError(w.err) != "" {
			t.Errorf("S0.failed after S10.gone: %q", setup.AfterError(w.err))
		}
	})

	t.Run("no bot", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.close()
		w := b.walk(t, "")
		if out, c := w.end(); c != control.CodeNotRunning || out != "" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		if _, err := os.Stat(w.logFile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("setup login without a bot wrote its log: %v", err)
		}
	})

	t.Run("off a terminal without --guided", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		w := b.walk(t, "", func(o *setup.LoginOptions) { o.Guided = false })
		if out, c := w.end(); c != setup.CodeNeedsInputLogin || out != "" || w.err.Error() != "needs-input-login: run setup login at a terminal" {
			t.Errorf("code %q, stdout %q, %v", c, out, w.err)
		}
	})

	t.Run("a directory another account owns is refused before the engine starts", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		dir := filepath.ToSlash(filepath.Join(b.root, "harness", sub))
		for _, c := range []struct {
			name  string
			owns  func(string) (bool, error)
			wantM string
		}{
			{"foreign", func(string) (bool, error) { return false, nil }, dir + " belongs to another account; sign it in from that account"},
			{"unreadable", func(d string) (bool, error) {
				return false, &os.PathError{Op: "owner", Path: d, Err: errors.New("Access is denied.")}
			}, dir + ": Access is denied; sign it in from that account"},
		} {
			t.Run(c.name, func(t *testing.T) {
				var asked string
				restore := setup.SetOwnsDir(func(d string) (bool, error) { asked = d; return c.owns(d) })
				defer restore()
				w := b.walk(t, sub)
				out, code := w.end()
				var ce *control.Error
				if code != setup.CodeLoginAccount || out != "" || !errors.As(w.err, &ce) || ce.Message != c.wantM {
					t.Errorf("code %q, stdout %q, %v", code, out, w.err)
				}
				if filepath.ToSlash(asked) != dir {
					t.Errorf("OwnsDir asked for %q, want %q", asked, dir)
				}
				if _, err := os.Stat(filepath.Join(dir, "standin-env.txt")); err == nil {
					t.Error("the engine started for another account's directory")
				}
				if strings.Contains(w.errOut.String(), S["S10.code"]) || b.status(sub) != credentials.StatusNeedsLogin {
					t.Errorf("the sign-in went on: status %s\n%s", b.status(sub), w.shown())
				}
			})
		}
	})

	t.Run("an instance credential's id is refused before anything", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		git, err := b.creds.AddGit("git", []byte("scratch"))
		if err != nil {
			t.Fatal(err)
		}
		w := b.walk(t, git.ID)
		_ = w.in.Close()
		out, c := w.end()
		if c == "" || c == setup.CodeNeedsInputLogin || out != "" {
			t.Errorf("code %q, stdout %q:\n%s", c, out, w.shown())
		}
		if c != credentials.CodeBadKind || w.err.Error() != "bad-kind: "+git.ID+" is an instance credential; it has no sign-in" {
			t.Errorf("refusal %v", w.err)
		}
	})

	t.Run("Ctrl-C during the engine's sign-in ends it and waits for the child", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := b.walkIn(t, ctx, nil, sub)
		w.see(S["S10.code"])
		w.say("hang") // the stand-in sleeps until killed
		time.Sleep(200 * time.Millisecond)
		cancel()
		t0 := time.Now()
		out, c := w.end()
		if c != setup.CodeStopped || out != "" || time.Since(t0) > 15*time.Second {
			t.Errorf("code %q, stdout %q, after %v", c, out, time.Since(t0))
		}
		if setup.AfterError(w.err) != S["S0.stopped"] {
			t.Errorf("after the error: %q", setup.AfterError(w.err))
		}
		dir := filepath.Join(b.root, "harness", sub)
		if _, err := os.Stat(filepath.Join(dir, "standin-env.txt")); err != nil {
			t.Errorf("the engine never started: %v", err)
		}
		// The child ran in its directory: on Windows a folder a live process works in cannot be
		// removed, so this passing there shows the child was ended and waited for.
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("the child's directory is still held: %v", err)
		}
		if b.status(sub) != credentials.StatusNeedsLogin {
			t.Errorf("status %s", b.status(sub))
		}
	})

	t.Run("no link: S10.code after 15 s on the run's clock", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		if err := os.WriteFile(filepath.Join(b.root, "harness", sub, "standin-no-link"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t0 := time.Unix(0, 0)
		clk := &syncClock{now: t0}
		w := b.walkIn(t, context.Background(), func(e *setup.Env) { e.Clock = clk }, sub)
		w.see(S["S10.code"])
		if el := clk.Now().Sub(t0); el < 15*time.Second || el > 16*time.Second {
			t.Errorf("S10.code after %v on the clock, want 15 s", el)
		}
		if strings.Contains(w.errOut.String(), "https://") {
			t.Errorf("a link from a stand-in that prints none:\n%s", w.shown())
		}
		w.say("s")
		out, c := w.end()
		if c != "" || out != "login  skipped  "+sub+"  1001\n" || b.status(sub) != credentials.StatusNeedsLogin {
			t.Errorf("code %q, stdout %q, status %s", c, out, b.status(sub))
		}
	})

	t.Run("another backend is held", func(t *testing.T) {
		b := newLoginBot(t, engine, "linux-sudo-bwrap")
		w := b.walk(t, "")
		if out, c := w.end(); c != "refused-login" || out != "fix  login  held\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
	})

	t.Run("--print", func(t *testing.T) {
		b := newLoginBot(t, engine, "same-account")
		b.register("1001", adaName, adaEmail)
		sub := b.add(credentials.KindSubscription, "1001", "pc")
		w := b.walk(t, sub, func(o *setup.LoginOptions) { o.Print, o.Guided = true, false })
		sh, ps := credentials.LoginCommands(filepath.Join(b.root, "harness", sub), engine)
		if out, c := w.end(); c != "" || out != "sh  "+sh+"\npowershell  "+ps+"\n" {
			t.Errorf("code %q, stdout %q", c, out)
		}
		if _, err := os.Stat(filepath.Join(b.root, "harness", sub, "standin-env.txt")); err == nil {
			t.Error("--print started the engine")
		}
	})
}

// TestLoginAfterNext: a guided setup on a same-account root whose start step started the bot
// goes on into Step 12 after next; a no at S10.ask ends it with S10.later.
func TestLoginAfterNext(t *testing.T) {
	f := liveRoot(t)
	// The owner renamed the lobby in Discord: Step 12 names it as the channels step finds it, by
	// its configured id, not as setup once made it.
	lobby := ""
	f.edit(func(s *discord.FakeScript) {
		for gi := range s.Guilds {
			for ci, c := range s.Guilds[gi].Channels {
				if c.Name == "demo" && !c.Category {
					s.Guilds[gi].Channels[ci].Name, lobby = "the-lobby", c.ID
				}
			}
		}
	})
	if lobby == "" {
		t.Fatal("the fixture's guild has no #demo")
	}
	clk := &syncClock{now: time.Unix(0, 0)}
	inst, _, err := config.ReadDoc(config.InstancePath(f.root))
	if err != nil || inst == nil {
		t.Fatalf("instance file: %v", err)
	}
	addr, err := control.Address(f.root, f.instance)
	if err != nil {
		t.Fatal(err)
	}
	b := &loginBot{t: t, root: f.root, name: f.instance, addr: addr, keyFile: setup.DefaultKeyFile(f.root, f.instance)}
	if k := inst.String("credentials", "keyFile"); k != "" {
		b.keyFile = k
	}
	var out, errOut syncBuffer
	env := f.env(strings.NewReader("\nn\n"), &out) // Enter defers the push token; n at S10.ask
	env.Stderr, env.Clock = &errOut, clk
	env.ServiceInstalled = func(string, string) (string, bool) { return "Broodforge-" + f.instance, true }
	env.ServiceStart = func(string) error { b.serve(); return nil }
	err = setup.Run(context.Background(), f.opts(func(o *setup.Options) { o.Yes, o.Guided = false, true }), env)
	if err != nil {
		t.Fatalf("setup: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "\nok  next  the bot is running. ") || !strings.HasSuffix(out.String(), "\nlogin  skipped  -  -\n") {
		t.Errorf("stdout:\n%s", out.String())
	}
	host := setup.HostCommand(f.root)
	has(t, "stderr", errOut.String(), "Step 12 of 12. Registering and signing in", setup.Texts["S10.ask"],
		setup.Texts["S10.ask-question"], fmt.Sprintf(setup.Texts["S10.later"], host, "the-lobby", host, lobby))
}
