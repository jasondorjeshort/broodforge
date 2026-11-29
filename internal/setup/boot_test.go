// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/setup"
)

// The boot start (decisions/0027-setup-boot.md): one case per row of the companion's two tables
// and the Proof's cases of P49 (08-implementation-plan-setup-boot.md), against a scripted
// Env.Boot. No scheduler, unit, crontab, prompt or sudo of the host is touched: every program
// run is the fake's, the copy goes under the test's own directory.

var updateBootGolden = flag.Bool("update-boot-golden", false, "rewrite tests/setup/boot-*.golden*")

const (
	ownerSID   = "S-1-5-21-111-222-333-1001"
	otherSID   = "S-1-5-21-111-222-333-1002"
	adminsSID  = "S-1-5-32-544"
	ownerName  = `PC\owner`
	goldenPath = "/usr/local/bin:/usr/bin:/bin"
)

// fakeBoot is a scripted host: Task Scheduler as a map of names to the XML schtasks would print,
// systemd's user manager and linger, a crontab, file owners, the prompt.
type fakeBoot struct {
	t           *testing.T
	f           *fixture
	mu          sync.Mutex
	mech        string
	acct        setup.Account
	elevated    bool
	install     string // <install> the registry would give
	owners      map[string]string
	exe         string
	tasks       map[string][]byte
	createErr   string
	calls       []string
	elevate     func(args []string) error // nil: the prompt is accepted and the elevated half runs
	elevations  int
	linger      bool
	lingerGrant bool // loginctl --no-ask-password grants it
	sudoGrant   bool
	sudos       int
	noUser      bool // systemd's user manager does not answer
	enabled     map[string]bool
	crontab     *string
	answers     bool
	path        string // the PATH the run sees; "" is the process's
}

// newFakeBoot is a live root (liveRoot) with paths.install emptied, so the copy is made, and a
// host whose binary is a file of the test's with a share/ beside its parent.
func newFakeBoot(t *testing.T, mech string) *fakeBoot {
	t.Helper()
	f := liveRoot(t)
	setInstall(t, f, "")
	src := filepath.Join(f.dir, "src")
	exe := filepath.Join(src, "bin", "broodforge.exe")
	writeFile(t, exe, "binary v1")
	writeFile(t, filepath.Join(src, "share", "hooks", "hook.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(src, "share", "askpass.sh"), "#!/bin/sh\n")
	return &fakeBoot{t: t, f: f, mech: mech, acct: setup.Account{Name: ownerName, SID: ownerSID},
		install: filepath.Join(f.dir, "install"), owners: map[string]string{}, exe: exe, tasks: map[string][]byte{},
		enabled: map[string]bool{}, linger: true}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setInstall rewrites the instance file's paths.install.
func setInstall(t *testing.T, f *fixture, to string) {
	t.Helper()
	p := filepath.Join(f.root, "config", "instance.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	old := `"install": "` + filepath.ToSlash(f.dir) + `"`
	if !bytes.Contains(b, []byte(old)) {
		t.Fatalf("instance.json has no %s", old)
	}
	if err := os.WriteFile(p, bytes.Replace(b, []byte(old), []byte(`"install": "`+to+`"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (fb *fakeBoot) call(c string) {
	fb.calls = append(fb.calls, c)
}

// called reports the calls whose text starts with prefix.
func (fb *fakeBoot) called(prefix string) int {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	n := 0
	for _, c := range fb.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (fb *fakeBoot) host() *setup.BootHost {
	return &setup.BootHost{
		Mechanism: func() string { return fb.mech },
		Account:   func() (setup.Account, error) { return fb.acct, nil },
		Elevated:  func() bool { return fb.elevated },
		Install: func(sid, instance string) (string, error) {
			if !setup.PersonSID(sid) {
				return "", errors.New("no profile for " + sid)
			}
			return filepath.Join(fb.install, instance), nil
		},
		Owner: func(path string) (string, error) {
			fb.mu.Lock()
			defer fb.mu.Unlock()
			if o, ok := fb.owners[filepath.Base(path)]; ok {
				return o, nil
			}
			return fb.acct.SID, nil
		},
		Run:     fb.run,
		Elevate: fb.raise,
		Sudo: func(args ...string) error {
			fb.mu.Lock()
			defer fb.mu.Unlock()
			fb.sudos++
			fb.call("sudo " + strings.Join(args, " "))
			if fb.sudoGrant {
				fb.linger = true
				return nil
			}
			return errors.New("exit status 1")
		},
		Exe: func() (string, error) { return fb.exe, nil },
		// A fresh directory of the test's own stands in for the administrators-only one.
		Private: func(name string, b []byte) (string, func(), error) {
			dir := fb.t.TempDir()
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, b, 0o600); err != nil {
				return "", nil, err
			}
			return p, func() { _ = os.RemoveAll(dir) }, nil
		},
		Status: func(context.Context, string) ([]string, bool) {
			if fb.answers {
				return []string{"config: ok"}, true
			}
			return []string{"error: not-running: no bot"}, false
		},
	}
}

// raise is the prompt: scripted, or accepted with the elevated half run in process.
func (fb *fakeBoot) raise(args []string, _ time.Duration) error {
	fb.mu.Lock()
	fb.elevations++
	script := fb.elevate
	fb.mu.Unlock()
	if script != nil {
		return script(args)
	}
	return fb.elevatedHalf(args)
}

// elevatedHalf runs `setup boot --register|--remove` as the prompt would: elevated, no console.
func (fb *fakeBoot) elevatedHalf(args []string) error {
	if len(args) != 5 || args[0] != "--root" || args[2] != "setup" || args[3] != "boot" {
		fb.t.Errorf("the prompt raised %q", args)
		return errors.New("bad args")
	}
	h := fb.host()
	h.Elevated = func() bool { return true }
	env := fb.f.env(strings.NewReader(""), io.Discard)
	env.Boot = h
	return setup.Boot(context.Background(), setup.BootOptions{Root: args[1], Register: args[4] == "--register",
		Remove: args[4] == "--remove"}, env)
}

func exitErr(code int) error { return fmt.Errorf("exit status %d", code) }

// run is the host's programs as the fake plays them.
func (fb *fakeBoot) run(stdin []byte, name string, args ...string) ([]byte, error) {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.call(name + " " + strings.Join(args, " "))
	switch name {
	case "schtasks.exe":
		switch {
		case len(args) == 4 && args[0] == "/Query":
			if b, ok := fb.tasks[args[2]]; ok {
				return b, nil
			}
			return []byte("ERROR: The system cannot find the file specified.\n"), exitErr(1)
		case len(args) == 6 && args[0] == "/Create":
			if fb.createErr != "" {
				return []byte(fb.createErr + "\n"), exitErr(1)
			}
			b, err := os.ReadFile(args[4])
			if err != nil {
				return nil, err
			}
			fb.tasks[args[2]] = b
			return []byte("SUCCESS: The scheduled task was created.\n"), nil
		case len(args) == 4 && args[0] == "/Delete":
			delete(fb.tasks, args[2])
			return []byte("SUCCESS\n"), nil
		}
	case "systemctl":
		if fb.noUser {
			return []byte("Failed to connect to bus: No medium found\n"), exitErr(1)
		}
		switch args[1] {
		case "daemon-reload":
			return nil, nil
		case "enable":
			fb.enabled[args[2]] = true
			return nil, nil
		case "disable":
			fb.enabled[args[2]] = false
			return nil, nil
		case "is-enabled":
			if fb.enabled[args[2]] {
				return []byte("enabled\n"), nil
			}
			return []byte("disabled\n"), exitErr(1)
		}
	case "loginctl":
		switch {
		case args[0] == "show-user":
			if fb.linger {
				return []byte("Linger=yes\n"), nil
			}
			return []byte("Linger=no\n"), nil
		case args[0] == "--no-ask-password" && args[1] == "enable-linger":
			if fb.lingerGrant {
				fb.linger = true
				return nil, nil
			}
			return []byte("Could not enable linger: Interactive authentication required.\n"), exitErr(1)
		}
	case "crontab":
		switch args[0] {
		case "-l":
			if fb.crontab == nil {
				return []byte("no crontab for owner\n"), exitErr(1)
			}
			return []byte(*fb.crontab), nil
		case "-":
			s := string(stdin)
			fb.crontab = &s
			return nil, nil
		}
	}
	fb.t.Errorf("unscripted program: %s %q", name, args)
	return nil, exitErr(127)
}

// boot runs setup boot with o on the fixture's root: stdout, stderr, the refusal's code.
func (fb *fakeBoot) boot(tty bool, o setup.BootOptions) (string, string, string) {
	fb.t.Helper()
	var out, errOut syncBuffer
	env := fb.f.env(strings.NewReader(""), &out)
	env.Stderr, env.TTY, env.Boot = &errOut, tty, fb.host()
	fb.withPath(&env)
	o.Root = fb.f.root
	err := setup.Boot(context.Background(), o, env)
	return out.String(), errOut.String(), code(err)
}

// setupRun runs the full setup line on the fixture's root with stdin and the host.
func (fb *fakeBoot) setupRun(stdin string, mod func(*setup.Env), opts ...func(*setup.Options)) (string, string, string) {
	fb.t.Helper()
	return startRunIn(fb.f, stdin, &syncClock{now: time.Unix(0, 0)}, func(e *setup.Env) {
		// paths.install stays empty on the rerun, as the CLI writes it.
		e.Boot, e.Install = fb.host(), ""
		fb.withPath(e)
		if mod != nil {
			mod(e)
		}
	}, opts...)
}

// withPath makes env's PATH fb.path, leaving the process's for the programs the run starts.
func (fb *fakeBoot) withPath(env *setup.Env) {
	if fb.path == "" {
		return
	}
	look := env.LookupEnv
	env.LookupEnv = func(k string) (string, bool) {
		if k == "PATH" {
			return fb.path, true
		}
		return look(k)
	}
}

func (fb *fakeBoot) name() string { return "Broodforge-" + fb.f.instance }
func (fb *fakeBoot) inst() string { return filepath.ToSlash(filepath.Join(fb.install, fb.f.instance)) }
func (fb *fakeBoot) bin() string  { return fb.inst() + "/bin/broodforge.exe" }
func (fb *fakeBoot) taskFile() string {
	return filepath.Join(fb.f.root, "data", "boot-task.xml")
}

// devTaskXML is dev-task.ps1's task for root, as schtasks prints it through a pipe.
func devTaskXML(root string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Principals><Principal id="Author"><UserId>` + ownerSID + `</UserId><LogonType>S4U</LogonType></Principal></Principals>
  <Actions Context="Author"><Exec>
    <Command>powershell.exe</Command>
    <Arguments>-NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "C:\src\bf\scripts\dev-task.ps1" run -Instance live -Root "` + root + `" -Discord live</Arguments>
  </Exec></Actions>
</Task>
`)
}

func guided(o *setup.Options)  { o.Yes, o.Guided = false, true }
func bootYes(o *setup.Options) { o.Boot = "yes" }
func bootNo(o *setup.Options)  { o.Boot = "no" }

// TestBootGoldens: the task definition, the unit and the crontab edit, as functions of instance,
// root, binary, account and PATH, against tests/setup/'s three goldens.
func TestBootGoldens(t *testing.T) {
	tab := "MAILTO=\"\"\n0 3 * * * /usr/bin/backup\n@reboot /old/broodforge serve # broodforge-t1\n"
	for name, got := range map[string]string{
		"boot-task.golden.xml":        setup.TaskXML("t1", "C:/bf/root", "C:/bf/install/bin/broodforge.exe", ownerSID),
		"boot-systemd.golden.service": setup.SystemdUnit("t1", "/srv/bf/root", "/opt/bf/install/bin/broodforge", goldenPath),
		"boot-cron.golden": setup.CronEdit(tab, "t1",
			setup.CronLine("t1", "/srv/bf/root", "/opt/bf/install/bin/broodforge", goldenPath)),
	} {
		path := filepath.Join("..", "..", "tests", "setup", name)
		if *updateBootGolden {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
			t.Errorf("%s differs:\n%s", name, got)
		}
	}
	// The file is UTF-16 with a byte order mark, as Task Scheduler reads it.
	b := setup.UTF16File("<a/>")
	if !bytes.Equal(b, []byte{0xFF, 0xFE, '<', 0, 'a', 0, '/', 0, '>', 0}) {
		t.Errorf("UTF16File = % x", b)
	}
	// The crontab edit keeps other lines and replaces its own once.
	if got := setup.CronEdit(tab, "t1", "@reboot x # broodforge-t1"); got != "MAILTO=\"\"\n0 3 * * * /usr/bin/backup\n@reboot x # broodforge-t1\n" {
		t.Errorf("CronEdit = %q", got)
	}
	if got := setup.CronEdit("", "t1", ""); got != "" {
		t.Errorf("CronEdit of nothing = %q", got)
	}
}

// TestBootPrint: --print, for each mechanism, prints its golden's shape for this root and the
// copy's paths, and registers and copies nothing.
func TestBootPrint(t *testing.T) {
	for _, mech := range []string{setup.MechTask, setup.MechSystemd, setup.MechCron} {
		t.Run(mech, func(t *testing.T) {
			fb := newFakeBoot(t, setup.MechTask)
			out, _, c := fb.boot(false, setup.BootOptions{Print: true, By: mech})
			if c != "" {
				t.Fatalf("code %q:\n%s", c, out)
			}
			root, inst := fb.f.root, fb.f.instance
			var want string
			switch mech {
			case setup.MechTask:
				want = "boot  Broodforge-" + inst + "  task  " + filepath.ToSlash(fb.taskFile()) + "\n" +
					setup.TaskXML(inst, root, fb.bin(), ownerSID) +
					"copy  " + filepath.ToSlash(fb.exe) + "  " + fb.bin() + "\n"
			case setup.MechSystemd:
				if !strings.Contains(out, "\nExecStart=\"") || !strings.Contains(out, `--root "`+root+`" serve --restart`+"\n") ||
					!strings.Contains(out, "\nRestart=no\n") || !strings.HasPrefix(out, "boot  broodforge-"+inst+".service  systemd  ") {
					t.Errorf("not the unit's shape:\n%s", out)
				}
			case setup.MechCron:
				if !strings.HasPrefix(out, "boot  broodforge-"+inst+"  cron  crontab\n@reboot ") ||
					!strings.Contains(out, " serve --restart >/dev/null 2>&1 # broodforge-"+inst+"\n") {
					t.Errorf("not the crontab line's shape:\n%s", out)
				}
			}
			if want != "" && !strings.HasPrefix(out, want) {
				t.Errorf("--print:\n%s\nwant prefix:\n%s", out, want)
			}
			if fb.called("schtasks.exe /Create") != 0 || fb.called("crontab -") != 0 || fb.called("systemctl") != 0 {
				t.Errorf("--print registered: %q", fb.calls)
			}
			if _, err := os.Stat(fb.install); err == nil {
				t.Errorf("--print copied into %s", fb.install)
			}
		})
	}
}

// TestBootInstallTask: setup boot on Windows, the prompt accepted: the copy made, the definition
// written and registered by the elevated half's four checks, read back; the records and S11.on
// with S11.notrunning; a second run leaves the equal copy; a newer binary refreshes it over a file
// in use.
func TestBootInstallTask(t *testing.T) {
	fb := newFakeBoot(t, setup.MechTask)
	out, errOut, c := fb.boot(true, setup.BootOptions{})
	want := "ok  boot  " + fb.name() + "  task  " + fb.bin() + "\n"
	if c != "" || out != want {
		t.Fatalf("code %q:\n%s%s\nwant %q", c, out, errOut, want)
	}
	if fb.elevations != 1 || fb.called("schtasks.exe /Create /TN "+fb.name()+" /XML ") != 1 {
		t.Errorf("elevations %d, calls %q", fb.elevations, fb.calls)
	}
	if b, _ := os.ReadFile(fb.bin()); string(b) != "binary v1" {
		t.Errorf("the copy holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(fb.inst(), "share", "hooks", "hook.sh")); err != nil {
		t.Errorf("share/ was not copied: %v", err)
	}
	b, _ := os.ReadFile(fb.taskFile())
	if !bytes.Equal(b, setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, fb.bin(), ownerSID))) {
		t.Errorf("data/boot-task.xml is not the definition")
	}
	host := setup.HostCommand(fb.f.root)
	has(t, "stderr", errOut, setup.Wrap(setup.BootTexts["S11.uac"]),
		setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.on"], fmt.Sprintf(setup.BootTexts["what-task"], fb.f.instance), fb.inst())),
		fmt.Sprintf(setup.BootTexts["S11.on-commands"], host, host),
		setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.on-update"], host)),
		setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.notrunning"], host)))
	if log, _ := os.ReadFile(filepath.Join(fb.f.root, "data", "setup.log")); !strings.Contains(string(log), "  ok  boot  "+fb.name()+"  task  ") {
		t.Errorf("setup.log lacks the record:\n%s", log)
	}

	t.Run("the copy left when equal", func(t *testing.T) {
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "" || out != "skip  boot  "+fb.name()+"  installed\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("refreshed over a file in use", func(t *testing.T) {
		writeFile(t, fb.exe, "binary v2")
		target := filepath.FromSlash(fb.bin())
		inUse := true
		restore := setup.SetBootRename(func(from, to string) error {
			if inUse && filepath.Clean(to) == filepath.Clean(target) && strings.HasSuffix(from, ".new") {
				inUse = false
				return errors.New("the process cannot access the file because it is being used")
			}
			return os.Rename(from, to)
		})
		defer restore()
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "" || out != "ok  boot  "+fb.name()+"  task  "+fb.bin()+"  copy refreshed\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		if b, _ := os.ReadFile(target); string(b) != "binary v2" {
			t.Errorf("the copy holds %q", b)
		}
		if b, _ := os.ReadFile(target + ".old"); string(b) != "binary v1" {
			t.Errorf("the old copy was not set aside: %q", b)
		}
		// The next refresh removes it.
		writeFile(t, fb.exe, "binary v3")
		if _, _, c := fb.boot(false, setup.BootOptions{}); c != "" {
			t.Errorf("code %q", c)
		}
		if _, err := os.Stat(target + ".old"); err == nil {
			t.Errorf("<name>.old was not removed at the next refresh")
		}
	})
	t.Run("status installed", func(t *testing.T) {
		fb.answers = true
		writeFile(t, filepath.Join(fb.f.root, "data", "boot.log"), "a\nb\nc\nd\n")
		out, _, c := fb.boot(false, setup.BootOptions{Status: true})
		want := "boot  " + fb.name() + "  task  installed  \"" + strings.ReplaceAll(fb.bin(), "/", `\`) + "\" --root \"" + fb.f.root + "\" serve --restart\n" +
			"binary  " + fb.bin() + "  current\nlog  b\nlog  c\nlog  d\nconfig: ok\n"
		if c != "" || out != want {
			t.Errorf("code %q:\n%s\nwant:\n%s", c, out, want)
		}
		out, _, c = fb.boot(false, setup.BootOptions{Status: true, JSON: true})
		if c != "" || !strings.Contains(out, `"state":"installed"`) || !strings.Contains(out, `"answers":true`) {
			t.Errorf("--json: code %q %s", c, out)
		}
		fb.answers = false
		if _, _, c := fb.boot(false, setup.BootOptions{Status: true}); c != "check-failed" {
			t.Errorf("no bot answering: code %q", c)
		}
	})
	t.Run("check ok", func(t *testing.T) {
		out, _, c := fb.setupRun("", nil, func(o *setup.Options) { o.Check = true })
		if !strings.Contains(out, "ok  boot  "+fb.name()+"  task  ") || strings.Contains(out, "fix  boot") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("remove", func(t *testing.T) {
		out, errOut, c := fb.boot(true, setup.BootOptions{Remove: true})
		if c != "" || out != "ok  boot  removed "+fb.name()+"  kept "+fb.inst()+"\n" {
			t.Errorf("code %q:\n%s%s", c, out, errOut)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.removed"], setup.HostCommand(fb.f.root))))
		if _, err := os.Stat(fb.bin()); err != nil {
			t.Errorf("--remove did not keep <install>: %v", err)
		}
		out, _, c = fb.boot(false, setup.BootOptions{Remove: true})
		if c != "" || out != "skip  boot  not installed\n" {
			t.Errorf("--remove on none: code %q:\n%s", c, out)
		}
		out, _, c = fb.boot(false, setup.BootOptions{Status: true})
		if c != "check-failed" || !strings.HasPrefix(out, "boot  "+fb.name()+"  task  not-installed  -\n") {
			t.Errorf("status absent: code %q:\n%s", c, out)
		}
	})
}

// TestBootTaskRefusals: the account, the share/, paths.install, the prompt refused, timed out and
// never raised off a terminal, the fallback line with and without S11.space, a read-back that
// differs, a name registered for another root, the host's refusal.
func TestBootTaskRefusals(t *testing.T) {
	t.Run("the built-in Administrator", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.acct = setup.Account{Name: `PC\Administrator`, SID: "S-1-5-21-111-222-333-500"}
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  PC\\Administrator cannot hold a boot start\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("person SIDs", func(t *testing.T) {
		for sid, want := range map[string]bool{ownerSID: true, "S-1-12-1-111-222-333-444": true, "S-1-5-21-1-2-3-500": false,
			"S-1-5-18": false, "S-1-5-32-544": false, "S-1-5-21-1-2-3-999": false, "S-1-12-1-": false, "S-1-5-21-1-2-3-1001\\x": false} {
			if got := setup.PersonSID(sid); got != want {
				t.Errorf("PersonSID(%q) = %v", sid, got)
			}
		}
	})
	t.Run("an Entra ID account accepted", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.acct = setup.Account{Name: `AzureAD\Owner`, SID: "S-1-12-1-111-222-333-444"}
		fb.elevate = func([]string) error { return setup.ErrElevateRefused }
		out, _, c := fb.boot(true, setup.BootOptions{})
		// Not refused for the account: it reaches the prompt.
		if c != "needs-elevation" || fb.elevations != 1 {
			t.Errorf("code %q, elevations %d:\n%s", c, fb.elevations, out)
		}
	})
	t.Run("no share beside the binary", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		if err := os.RemoveAll(filepath.Join(fb.f.dir, "src", "share")); err != nil {
			t.Fatal(err)
		}
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  "+filepath.ToSlash(filepath.Join(fb.f.dir, "src"))+"/share is missing\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("paths.install set", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		inst := filepath.ToSlash(filepath.Join(fb.f.dir, "pinned"))
		p := filepath.Join(fb.f.root, "config", "instance.json")
		b, _ := os.ReadFile(p)
		writeFile(t, p, strings.Replace(string(b), `"install": ""`, `"install": "`+inst+`"`, 1))
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  "+inst+"/bin/broodforge.exe is missing\n" {
			t.Errorf("missing: code %q:\n%s", c, out)
		}
		writeFile(t, filepath.Join(fb.f.dir, "pinned", "bin", "broodforge.exe"), "pinned")
		fb.elevated = true
		fb.owners["boot-task.xml"] = adminsSID // what an elevated process writes
		out, _, c = fb.boot(false, setup.BootOptions{})
		if c != "" || out != "ok  boot  "+fb.name()+"  task  "+inst+"/bin/broodforge.exe\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		if _, err := os.Stat(fb.install); err == nil {
			t.Errorf("a copy was made with paths.install set")
		}
	})
	t.Run("the prompt refused", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevate = func([]string) error { return setup.ErrElevateRefused }
		out, errOut, c := fb.boot(true, setup.BootOptions{})
		host := setup.HostCommand(fb.f.root)
		if c != "needs-elevation" || out != "fix  boot  needs an administrator: "+host+" setup boot --register\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		has(t, "stderr", errOut, setup.BootTexts["S11.refused"], fmt.Sprintf(setup.BootTexts["S11.refused-line"], host))
		if strings.Contains(errOut, setup.Wrap(setup.BootTexts["S11.space"])) {
			t.Errorf("S11.space for a path without a space:\n%s", errOut)
		}
	})
	t.Run("the prompt timed out", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevate = func([]string) error { return setup.ErrElevateTimeout }
		if _, _, c := fb.boot(true, setup.BootOptions{}); c != "needs-elevation" || fb.elevations != 1 {
			t.Errorf("code %q, elevations %d", c, fb.elevations)
		}
	})
	t.Run("never raised off a terminal", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		if _, _, c := fb.boot(false, setup.BootOptions{}); c != "needs-elevation" || fb.elevations != 0 {
			t.Errorf("code %q, elevations %d", c, fb.elevations)
		}
		if _, _, c := fb.boot(true, setup.BootOptions{Elevate: "no"}); c != "needs-elevation" || fb.elevations != 0 {
			t.Errorf("--elevate no: code %q, elevations %d", c, fb.elevations)
		}
	})
	t.Run("the fallback line with S11.space", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		restore := setup.SetExecutable(func() (string, error) { return "C:/Program Files/Broodforge/bin/broodforge.exe", nil })
		defer restore()
		fb.elevate = func([]string) error { return setup.ErrElevateRefused }
		_, errOut, c := fb.boot(true, setup.BootOptions{})
		host := setup.HostCommand(fb.f.root)
		if c != "needs-elevation" || !strings.HasPrefix(host, `"C:/Program Files/`) {
			t.Fatalf("code %q, host %s", c, host)
		}
		has(t, "stderr", errOut, fmt.Sprintf(setup.BootTexts["S11.refused-line"], host)+"\n\n"+setup.Wrap(setup.BootTexts["S11.space"]))
	})
	t.Run("a read-back that differs", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevate = func(args []string) error {
			fb.mu.Lock()
			defer fb.mu.Unlock()
			fb.tasks[fb.name()] = []byte(strings.Replace(string(devTaskXML(fb.f.root)), "dev-task.ps1", "other.ps1", 1))
			return nil
		}
		if _, _, c := fb.boot(true, setup.BootOptions{}); c != "needs-elevation" {
			t.Errorf("code %q", c)
		}
	})
	t.Run("a task of this name for another root", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		other := filepath.ToSlash(filepath.Join(fb.f.dir, "other-root"))
		fb.tasks[fb.name()] = setup.UTF16File(setup.TaskXML(fb.f.instance, other, fb.bin(), ownerSID))
		out, errOut, c := fb.boot(true, setup.BootOptions{})
		if c != "mismatch-boot" || out != "fix  boot  "+fb.name()+" starts "+other+"; remove it there first\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.other"], fb.name(), other, setup.HostCommand(other))))
		if out, _, c := fb.boot(false, setup.BootOptions{Remove: true}); c != "" || out != "skip  boot  not installed\n" {
			t.Errorf("--remove of another root's task: code %q:\n%s", c, out)
		}
	})
	t.Run("the host refuses", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevated = true
		fb.owners["boot-task.xml"] = adminsSID
		fb.createErr = "ERROR: The task XML is malformed."
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  ERROR: The task XML is malformed.\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("a root given with ~", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		var out syncBuffer
		env := fb.f.env(strings.NewReader(""), &out)
		env.Boot = fb.host()
		env.Home = func() (string, error) { return filepath.Dir(fb.f.root), nil }
		err := setup.Boot(context.Background(), setup.BootOptions{Root: "~/" + filepath.Base(fb.f.root), Print: true}, env)
		if err != nil || !strings.Contains(out.String(), `--root "`+fb.f.root+`" serve --restart`) {
			t.Errorf("~/<root>: %v\n%s", err, out.String())
		}
		if err := setup.Boot(context.Background(), setup.BootOptions{Root: "~nobody/x"}, env); code(err) != "bad-args" {
			t.Errorf("~nobody/x: %v", err)
		}
	})
	t.Run("a dry-run root", func(t *testing.T) {
		g := withFixtures(newFixture(t))
		if out, c := g.run("", dryRun); c != "" || !strings.Contains(out, "skip  boot  dry-run\n") {
			t.Fatalf("code %q:\n%s", c, out)
		}
		var out syncBuffer
		env := g.env(strings.NewReader(""), &out)
		env.Boot = (&fakeBoot{t: t, mech: setup.MechTask}).host()
		if err := setup.Boot(context.Background(), setup.BootOptions{Root: g.root}, env); err != nil || out.String() != "skip  boot  dry-run\n" {
			t.Errorf("setup boot on a dry-run root: %v\n%s", err, out.String())
		}
	})
}

// TestBootRegister: --register, the elevated half: unelevated, no file, and each of the four
// checks refusing mismatch-boot.
func TestBootRegister(t *testing.T) {
	// prepared is a root whose data/boot-task.xml an unelevated setup boot wrote (refused at
	// the prompt), the copy in place.
	prepared := func(t *testing.T) *fakeBoot {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevate = func([]string) error { return setup.ErrElevateRefused }
		if _, _, c := fb.boot(true, setup.BootOptions{}); c != "needs-elevation" {
			t.Fatalf("code %q", c)
		}
		fb.elevated = true
		return fb
	}
	reg := setup.BootOptions{Register: true}
	t.Run("unelevated", func(t *testing.T) {
		fb := prepared(t)
		fb.elevated = false
		out, _, c := fb.boot(false, reg)
		if c != "needs-elevation" || !strings.HasPrefix(out, "fix  boot  needs an administrator: ") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("no file", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevated = true
		out, _, c := fb.boot(false, reg)
		if c != "refused-boot" || out != "fix  boot  "+filepath.ToSlash(fb.taskFile())+" is missing; run setup boot first\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("accepted", func(t *testing.T) {
		fb := prepared(t)
		out, _, c := fb.boot(false, reg)
		if c != "" || out != "ok  boot  "+fb.name()+"  task  "+fb.bin()+"\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		if log, _ := os.ReadFile(filepath.Join(fb.f.root, "data", "setup.log")); !strings.Contains(string(log), "  ok  boot  "+fb.name()) {
			t.Errorf("setup.log lacks the record:\n%s", log)
		}
	})
	for _, c := range []struct {
		name string
		edit func(fb *fakeBoot)
		want string
	}{
		{"a file naming another account's SID", func(fb *fakeBoot) {
			writeFileBytes(t, fb.taskFile(), setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, fb.bin(), otherSID)))
		}, "is owned by " + ownerSID + ", not by " + otherSID},
		{"a file the named SID does not own", func(fb *fakeBoot) { fb.owners["boot-task.xml"] = otherSID },
			"boot-task.xml is owned by " + otherSID + ", not by " + ownerSID},
		{"a config the named SID does not own", func(fb *fakeBoot) { fb.owners["config"] = otherSID },
			"/config is owned by " + otherSID + ", not by " + ownerSID},
		{"a file owned by Administrators naming another account", func(fb *fakeBoot) {
			writeFileBytes(t, fb.taskFile(), setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, fb.bin(), otherSID)))
			fb.owners["boot-task.xml"], fb.owners["config"] = adminsSID, adminsSID
		}, "boot-task.xml is owned by " + adminsSID + ", not by " + otherSID},
		{"a command outside <install>", func(fb *fakeBoot) {
			writeFileBytes(t, fb.taskFile(), setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, "C:/Windows/System32/cmd.exe", ownerSID)))
		}, "the command C:\\Windows\\System32\\cmd.exe is not "},
		{"a file edited by one character", func(fb *fakeBoot) {
			def := setup.TaskXML(fb.f.instance, fb.f.root, fb.bin(), ownerSID)
			writeFileBytes(t, fb.taskFile(), setup.UTF16File(strings.Replace(def, "<Hidden>true", "<Hidden>True", 1)))
		}, "is not the definition setup makes for this root"},
		{"a principal that is no person", func(fb *fakeBoot) {
			writeFileBytes(t, fb.taskFile(), setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, fb.bin(), "S-1-5-18")))
		}, "S-1-5-18 cannot hold a boot start"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fb := prepared(t)
			c.edit(fb)
			out, _, code := fb.boot(false, reg)
			if code != "mismatch-boot" || !strings.Contains(out, c.want) || !strings.HasPrefix(out, "fix  boot  ") {
				t.Errorf("code %q:\n%s\nwant %q", code, out, c.want)
			}
			if fb.called("schtasks.exe /Create") != 0 {
				t.Errorf("registered after a refused check")
			}
		})
	}
}

func writeFileBytes(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestBootStep: the step's table in a run, row by row, and what start does after a yes and a no.
func TestBootStep(t *testing.T) {
	t.Run("--boot no on a registered root touches nothing", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.tasks[fb.name()] = devTaskXML(fb.f.root)
		out, _, c := fb.setupRun("", nil, bootNo)
		if c != "" || !strings.Contains(out, "\nskip  boot  no\n") || len(fb.calls) != 0 {
			t.Errorf("code %q, calls %q:\n%s", c, fb.calls, out)
		}
	})
	t.Run("none registered, not guided", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		out, _, c := fb.setupRun("", nil)
		if c != "" || !strings.Contains(out, "\nok  check  ") || !strings.Contains(out, "\nskip  boot  no\nskip  start  no starter\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("no host", func(t *testing.T) {
		f := liveRoot(t)
		out, _, c := startRun(f, &syncClock{now: time.Unix(0, 0)}, nil)
		if c != "" || !strings.Contains(out, "\nskip  boot  no host\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("dev-task.ps1's task left, ok under --check", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.tasks[fb.name()] = devTaskXML(fb.f.root)
		out, _, c := fb.setupRun("", nil)
		if c != "" || !strings.Contains(out, "\nskip  boot  "+fb.name()+"  installed  powershell.exe -NoProfile ") {
			t.Errorf("code %q:\n%s", c, out)
		}
		if fb.called("schtasks.exe /Create") != 0 {
			t.Errorf("a plain run replaced dev-task.ps1's task")
		}
		out, _, _ = fb.setupRun("", nil, func(o *setup.Options) { o.Check = true })
		if !strings.Contains(out, "\nok  boot  "+fb.name()+"  task  powershell.exe ") {
			t.Errorf("--check:\n%s", out)
		}
		// A guided run asks nothing about it (the one Enter is the deferred push token's).
		out, errOut, c := fb.setupRun("\n", nil, guided)
		if c != "" || strings.Contains(errOut, setup.BootTexts["S11.question"]) {
			t.Errorf("code %q, a question for a registered root:\n%s%s", c, out, errOut)
		}
	})
	t.Run("dev-task.ps1's task replaced by --boot yes", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.tasks[fb.name()] = devTaskXML(fb.f.root)
		fb.elevated = true
		fb.owners["boot-task.xml"] = adminsSID
		out, _, c := fb.setupRun("", nil, bootYes)
		if c != "" || !strings.Contains(out, "\nok  boot  "+fb.name()+"  task  "+fb.bin()+"\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("dev-task.ps1's task replaced by setup boot", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.tasks[fb.name()] = devTaskXML(fb.f.root)
		out, _, c := fb.boot(true, setup.BootOptions{})
		if c != "" || out != "ok  boot  "+fb.name()+"  task  "+fb.bin()+"\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("--boot yes refused off a terminal ends the run", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		out, _, c := fb.setupRun("", nil, bootYes)
		if c != "needs-elevation" || !strings.Contains(out, "\nfix  boot  needs an administrator: ") || strings.Contains(out, "  start  ") {
			t.Errorf("code %q:\n%s", c, out)
		}
	})
	t.Run("guided, none registered: asked, no", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		out, errOut, c := fb.setupRun("\n\n", nil, guided)
		if c != "" || !strings.Contains(out, "\nskip  boot  no\n") {
			t.Errorf("code %q:\n%s%s", c, out, errOut)
		}
		has(t, "stderr", errOut, "Step 11 of 12. Start the bot", setup.BootTexts["S11.ask"], setup.BootTexts["S11.question"])
	})
	t.Run("guided, a yes that the prompt refuses: the run goes on", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		fb.elevate = func([]string) error { return setup.ErrElevateRefused }
		out, errOut, c := fb.setupRun("\ny\n", func(e *setup.Env) { e.TTY = true }, guided)
		if c != "" || !strings.Contains(out, "\nskip  boot  not registered\nskip  start  no starter\n") {
			t.Errorf("code %q:\n%s%s", c, out, errOut)
		}
		has(t, "stderr", errOut, setup.BootTexts["S11.refused"])
		if n := strings.Count(errOut, "Step 11 of 12."); n != 1 {
			t.Errorf("the step's title printed %d times:\n%s", n, errOut)
		}
	})
	t.Run("after a yes, start through the task", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		clk := &syncClock{now: time.Unix(0, 0)}
		bot := newStandin(t, fb.f, clk, serving)
		detached := newStarter(nil)
		var started string
		fb.elevated = true
		fb.owners["boot-task.xml"] = adminsSID
		out, errOut, c := startRunIn(fb.f, "", clk, func(e *setup.Env) {
			e.Boot, e.Start, e.Install = fb.host(), detached.start, ""
			e.ServiceInstalled = func(root, instance string) (string, bool) {
				fb.mu.Lock()
				defer fb.mu.Unlock()
				_, ok := fb.tasks[fb.name()]
				return fb.name(), ok
			}
			e.ServiceStart = func(name string) error { started = name; return bot.listen() }
		}, bootYes)
		addr := bot.addr
		defer func() {
			if bot.srv != nil {
				_ = bot.srv.Close()
			}
		}()
		if c != "" || !strings.Contains(out, "\nok  boot  "+fb.name()+"  task  "+fb.bin()+"\nok  start  "+fb.name()+"  "+addr+"\n") {
			t.Errorf("code %q:\n%s%s", c, out, errOut)
		}
		if started != fb.name() || detached.count() != 0 {
			t.Errorf("started %q, detached %d", started, detached.count())
		}
	})
	t.Run("after a no, the detached start", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		clk := &syncClock{now: time.Unix(0, 0)}
		st := newStarter(newStandin(t, fb.f, clk, serving))
		out, _, c := startRunIn(fb.f, "", clk, func(e *setup.Env) {
			e.Boot, e.Start, e.Install = fb.host(), st.start, ""
			e.ServiceInstalled = func(string, string) (string, bool) { return "", false }
		}, bootNo)
		if c != "" || !strings.Contains(out, "\nskip  boot  no\nok  start  serving  ") || st.count() != 1 {
			t.Errorf("code %q, starts %d:\n%s", c, st.count(), out)
		}
		_ = st.bot.srv.Close()
	})
	t.Run("a guided rerun whose copy differs: refreshed, no question", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		if _, _, c := fb.boot(true, setup.BootOptions{}); c != "" {
			t.Fatalf("code %q", c)
		}
		writeFile(t, fb.exe, "binary v2")
		out, errOut, c := fb.setupRun("\n", nil, guided)
		if c != "" || !strings.Contains(out, "\nok  boot  "+fb.name()+"  task  "+fb.bin()+"  copy refreshed\n") {
			t.Errorf("code %q:\n%s%s", c, out, errOut)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.refreshed"], fb.inst())))
		if strings.Contains(errOut, setup.BootTexts["S11.question"]) || fb.elevations != 1 {
			t.Errorf("asked, or raised the prompt again (%d):\n%s", fb.elevations, errOut)
		}
		// The same, the copy equal: skip, no question.
		out, _, _ = fb.setupRun("\n", nil, guided)
		if !strings.Contains(out, "\nskip  boot  "+fb.name()+"  installed\n") {
			t.Errorf("rerun:\n%s", out)
		}
	})
	t.Run("not same-account", func(t *testing.T) {
		fb := newFakeBoot(t, setup.MechTask)
		p := filepath.Join(fb.f.root, "config", "instance.json")
		b, _ := os.ReadFile(p)
		if !bytes.Contains(b, []byte(`"backend": "same-account"`)) {
			t.Skip("the instance file names no backend to change")
		}
		writeFile(t, p, strings.Replace(string(b), `"backend": "same-account"`, `"backend": "service-account"`, 1))
		out, _, _ := fb.setupRun("", nil, func(o *setup.Options) { o.Check = true })
		if !strings.Contains(out, "\nskip  boot  setup service\n") {
			t.Errorf("--check:\n%s", out)
		}
	})
}

// TestBootSystemd: the user unit enabled with linger on, granted by loginctl and by sudo, or left
// off; a user manager that does not answer; --status and --check with linger off; --remove.
func TestBootSystemd(t *testing.T) {
	unit := func(fb *fakeBoot) string {
		return filepath.Join(fb.f.dir, "home", ".config", "systemd", "user", "broodforge-"+fb.f.instance+".service")
	}
	name := func(fb *fakeBoot) string { return "broodforge-" + fb.f.instance + ".service" }
	bin := func(fb *fakeBoot) string {
		return filepath.ToSlash(filepath.Join(fb.f.dir, "home", ".local", "share", "broodforge", fb.f.instance, "bin", "broodforge"))
	}
	linux := func(t *testing.T) *fakeBoot {
		fb := newFakeBoot(t, setup.MechSystemd)
		fb.acct = setup.Account{Name: "owner"}
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("XDG_DATA_HOME", "")
		fb.path = "/usr/local/bin:/usr/bin:/bin"
		return fb
	}
	t.Run("linger on", func(t *testing.T) {
		fb := linux(t)
		out, errOut, c := fb.boot(true, setup.BootOptions{})
		if c != "" || out != "ok  boot  "+name(fb)+"  systemd  "+bin(fb)+"\n" {
			t.Fatalf("code %q:\n%s%s", c, out, errOut)
		}
		b, _ := os.ReadFile(unit(fb))
		if string(b) != setup.SystemdUnit(fb.f.instance, fb.f.root, bin(fb), "/usr/local/bin:/usr/bin:/bin") {
			t.Errorf("the unit:\n%s", b)
		}
		if !fb.enabled[name(fb)] || fb.called("systemctl --user daemon-reload") != 1 || fb.called("systemctl --user enable "+name(fb)) != 1 ||
			fb.called("systemctl --user start") != 0 || fb.called("loginctl --no-ask-password") != 0 {
			t.Errorf("calls %q", fb.calls)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.on"], fmt.Sprintf(setup.BootTexts["what-systemd"], fb.f.instance), filepath.ToSlash(filepath.Dir(filepath.Dir(bin(fb)))))))
		out, _, c = fb.boot(false, setup.BootOptions{Remove: true})
		if c != "" || !strings.HasPrefix(out, "ok  boot  removed "+name(fb)+"  kept ") {
			t.Errorf("--remove: code %q:\n%s", c, out)
		}
		if _, err := os.Stat(unit(fb)); err == nil || fb.enabled[name(fb)] {
			t.Errorf("the unit is still there or enabled")
		}
	})
	t.Run("linger granted by loginctl", func(t *testing.T) {
		fb := linux(t)
		fb.linger, fb.lingerGrant = false, true
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "" || strings.Contains(out, "linger off") || fb.called("loginctl --no-ask-password enable-linger owner") != 1 || fb.sudos != 0 {
			t.Errorf("code %q, calls %q:\n%s", c, fb.calls, out)
		}
	})
	t.Run("linger granted by sudo", func(t *testing.T) {
		fb := linux(t)
		fb.linger, fb.sudoGrant = false, true
		out, errOut, c := fb.boot(true, setup.BootOptions{})
		if c != "" || strings.Contains(out, "linger off") || fb.sudos != 1 || fb.called("sudo loginctl enable-linger owner") != 1 {
			t.Errorf("code %q, calls %q:\n%s", c, fb.calls, out)
		}
		has(t, "stderr", errOut, setup.Wrap(setup.BootTexts["S11.sudo"]))
	})
	t.Run("linger left off", func(t *testing.T) {
		fb := linux(t)
		fb.linger = false
		out, errOut, c := fb.boot(false, setup.BootOptions{})
		if c != "" || out != "ok  boot  "+name(fb)+"  systemd  "+bin(fb)+"  linger off\n" || fb.sudos != 0 {
			t.Errorf("code %q:\n%s", c, out)
		}
		if !strings.Contains(errOut, "warning: linger is off for owner: sudo loginctl enable-linger owner\n") {
			t.Errorf("stderr:\n%s", errOut)
		}
		out, _, _ = fb.setupRun("", nil, func(o *setup.Options) { o.Check = true })
		if !strings.Contains(out, "\nok  boot  "+name(fb)+"  systemd  ") || !strings.Contains(out, "  linger off\n") {
			t.Errorf("--check:\n%s", out)
		}
		fb.answers = true
		out, _, c = fb.boot(false, setup.BootOptions{Status: true})
		if c != "" || !strings.Contains(out, "\nlinger  off\nfix  boot  linger is off for owner: sudo loginctl enable-linger owner\n") {
			t.Errorf("--status: code %q:\n%s", c, out)
		}
		// Guided, on a terminal with --elevate no: S11.linger, no sudo.
		if err := os.Remove(unit(fb)); err != nil {
			t.Fatal(err)
		}
		_, errOut, c = fb.boot(true, setup.BootOptions{Elevate: "no"})
		if c != "" || fb.sudos != 0 {
			t.Errorf("code %q, sudos %d", c, fb.sudos)
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.linger"], "owner"))+"\n\n"+fmt.Sprintf(setup.BootTexts["S11.linger-line"], "owner"))
	})
	t.Run("a user manager that does not answer", func(t *testing.T) {
		fb := linux(t)
		fb.noUser = true
		out, errOut, c := fb.boot(true, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  systemd does not answer for owner in this shell\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		if _, err := os.Stat(unit(fb)); err == nil {
			t.Errorf("the unit file was left")
		}
		has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.BootTexts["S11.nouser"], "owner", "owner", setup.HostCommand(fb.f.root))))
	})
	t.Run("status broken: not enabled", func(t *testing.T) {
		fb := linux(t)
		if _, _, c := fb.boot(false, setup.BootOptions{}); c != "" {
			t.Fatalf("code %q", c)
		}
		fb.enabled[name(fb)] = false
		fb.answers = true
		out, _, c := fb.boot(false, setup.BootOptions{Status: true})
		if c != "check-failed" || !strings.HasPrefix(out, "boot  "+name(fb)+"  systemd  broken  "+name(fb)+" is not enabled\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
		out, _, _ = fb.setupRun("", nil, func(o *setup.Options) { o.Check = true })
		if !strings.Contains(out, "\nfix  boot  "+name(fb)+" is not enabled\n") {
			t.Errorf("--check:\n%s", out)
		}
	})
}

// TestBootCron: the crontab with other lines kept and its own line replaced; a path with %;
// --remove; neither systemd nor cron.
func TestBootCron(t *testing.T) {
	cron := func(t *testing.T) *fakeBoot {
		fb := newFakeBoot(t, setup.MechCron)
		fb.acct = setup.Account{Name: "owner"}
		t.Setenv("XDG_DATA_HOME", "")
		fb.path = "/usr/bin:/bin"
		return fb
	}
	t.Run("other lines kept, its own replaced", func(t *testing.T) {
		fb := cron(t)
		tab := "MAILTO=\"\"\n0 3 * * * /usr/bin/backup\n@reboot /old/broodforge # broodforge-" + fb.f.instance + "\n"
		fb.crontab = &tab
		out, _, c := fb.boot(false, setup.BootOptions{})
		bin := filepath.ToSlash(filepath.Join(fb.f.dir, "home", ".local", "share", "broodforge", fb.f.instance, "bin", "broodforge"))
		if c != "" || out != "ok  boot  broodforge-"+fb.f.instance+"  cron  "+bin+"\n" {
			t.Fatalf("code %q:\n%s", c, out)
		}
		want := "MAILTO=\"\"\n0 3 * * * /usr/bin/backup\n" + setup.CronLine(fb.f.instance, fb.f.root, bin, "/usr/bin:/bin") + "\n"
		if *fb.crontab != want {
			t.Errorf("crontab:\n%s\nwant:\n%s", *fb.crontab, want)
		}
		out, _, c = fb.boot(false, setup.BootOptions{})
		if c != "" || out != "skip  boot  broodforge-"+fb.f.instance+"  installed\n" {
			t.Errorf("again: code %q:\n%s", c, out)
		}
		out, _, c = fb.boot(false, setup.BootOptions{Remove: true})
		if c != "" || !strings.HasPrefix(out, "ok  boot  removed broodforge-"+fb.f.instance+"  kept ") ||
			*fb.crontab != "MAILTO=\"\"\n0 3 * * * /usr/bin/backup\n" {
			t.Errorf("--remove: code %q:\n%s\ncrontab %q", c, out, *fb.crontab)
		}
	})
	t.Run("no crontab yet", func(t *testing.T) {
		fb := cron(t)
		if _, _, c := fb.boot(false, setup.BootOptions{}); c != "" || fb.crontab == nil || strings.Count(*fb.crontab, "\n") != 1 {
			t.Errorf("code %q, crontab %v", c, fb.crontab)
		}
	})
	t.Run("a path with a percent sign", func(t *testing.T) {
		fb := cron(t)
		t.Setenv("XDG_DATA_HOME", filepath.Join(fb.f.dir, "da%ta"))
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || !strings.HasPrefix(out, "fix  boot  ") || !strings.Contains(out, " holds %, which the cron form cannot carry\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
		if fb.crontab != nil {
			t.Errorf("the crontab was written")
		}
	})
	t.Run("a PATH with a percent sign is left out", func(t *testing.T) {
		fb := cron(t)
		fb.path = "/usr/bin:/odd%dir"
		out, errOut, c := fb.boot(false, setup.BootOptions{})
		if c != "" || fb.crontab == nil {
			t.Fatalf("code %q:\n%s%s", c, out, errOut)
		}
		if strings.Contains(*fb.crontab, "PATH=") || !strings.Contains(errOut, "warning: the PATH holds %, ") {
			t.Errorf("crontab %q, stderr %q", *fb.crontab, errOut)
		}
	})
	t.Run("neither systemd nor cron", func(t *testing.T) {
		fb := cron(t)
		fb.mech = ""
		out, _, c := fb.boot(false, setup.BootOptions{})
		if c != "refused-boot" || out != "fix  boot  neither systemd nor cron is here\n" {
			t.Errorf("code %q:\n%s", c, out)
		}
		if out, _, c := fb.boot(false, setup.BootOptions{Remove: true}); c != "" || out != "skip  boot  not installed\n" {
			t.Errorf("--remove on none: code %q:\n%s", c, out)
		}
		// A guided yes: S11.none, the run goes on.
		out, errOut, c := fb.setupRun("\ny\n", nil, guided)
		if c != "" || !strings.Contains(out, "\nskip  boot  not registered\n") {
			t.Errorf("code %q:\n%s", c, out)
		}
		has(t, "stderr", errOut, setup.Wrap(setup.BootTexts["S11.none"]))
	})
}

// TestStartServiceLog: a boot start of setup boot's own form writes data/serve.out.log, so a
// start through it that fails reads as the detached start's: `the bot did not start: ...; its
// output is <log>` and, guided, S9.failed.
func TestStartServiceLog(t *testing.T) {
	fb := newFakeBoot(t, setup.MechTask)
	if _, _, c := fb.boot(true, setup.BootOptions{}); c != "" {
		t.Fatalf("code %q", c)
	}
	logf := logFile(fb.f)
	writeFile(t, logf, "error: an older run's line\n")
	clk := &syncClock{now: time.Unix(0, 0)}
	out, errOut, c := startRun(fb.f, clk, func(e *setup.Env) {
		e.Boot = fb.host()
		e.ServiceInstalled = func(string, string) (string, bool) { return fb.name(), true }
		e.ServiceStart = func(string) error {
			fh, err := os.OpenFile(logf, os.O_WRONLY|os.O_APPEND, 0o600)
			if err == nil {
				_, _ = fh.WriteString("error: start-engine: engine.version is 1, x --version says 2\n")
				_ = fh.Close()
			}
			return err
		}
	}, alone, guided)
	want := "fix  start  the bot did not start: error: start-engine: engine.version is 1, x --version says 2; its output is " + logf + "\n"
	if c != "timeout-start" || out != want {
		t.Errorf("code %q:\n%s\nwant %q", c, out, want)
	}
	has(t, "stderr", errOut, setup.Wrap(fmt.Sprintf(setup.Texts["S9.failed"], "error: start-engine: engine.version is 1, x --version says 2", logf)))
	if strings.Contains(errOut, setup.Texts["S0.failed"][:10]) {
		t.Errorf("S0.failed after S9.failed:\n%s", errOut)
	}
}

// TestBootRegisterSwap: --register hands schtasks the bytes it checked, not a path the
// unelevated account can rewrite between the check and the call.
func TestBootRegisterSwap(t *testing.T) {
	fb := newFakeBoot(t, setup.MechTask)
	fb.elevate = func([]string) error { return setup.ErrElevateRefused }
	if _, _, c := fb.boot(true, setup.BootOptions{}); c != "needs-elevation" {
		t.Fatalf("code %q", c)
	}
	checked, err := os.ReadFile(fb.taskFile())
	if err != nil {
		t.Fatal(err)
	}
	evil := setup.UTF16File(setup.TaskXML(fb.f.instance, fb.f.root, "C:/Windows/System32/cmd.exe", "S-1-5-18"))
	h := fb.host()
	h.Elevated = func() bool { return true }
	owner := h.Owner
	h.Owner = func(path string) (string, error) {
		// The unelevated account rewrites the file after the elevated half has read it.
		if filepath.Base(path) == "config" {
			writeFileBytes(t, fb.taskFile(), evil)
		}
		return owner(path)
	}
	var registered []byte
	run := h.Run
	h.Run = func(stdin []byte, name string, args ...string) ([]byte, error) {
		if name == "schtasks.exe" && len(args) > 0 && args[0] == "/Create" {
			for i, a := range args {
				if a == "/XML" && i+1 < len(args) {
					registered, _ = os.ReadFile(args[i+1])
				}
			}
		}
		return run(stdin, name, args...)
	}
	env := fb.f.env(strings.NewReader(""), io.Discard)
	env.Boot = h
	_ = setup.Boot(context.Background(), setup.BootOptions{Root: fb.f.root, Register: true}, env)
	if registered == nil {
		t.Errorf("nothing was registered")
	}
	if registered != nil && !bytes.Equal(registered, checked) {
		t.Errorf("schtasks was handed a definition other than the one checked")
	}
}

// TestBootCronBacktick: the crontab line runs under /bin/sh, where a backtick inside the double
// quotes is a command substitution; a path holding one is refused like $.
func TestBootCronBacktick(t *testing.T) {
	fb := newFakeBoot(t, setup.MechCron)
	fb.acct = setup.Account{Name: "owner"}
	fb.path = "/usr/bin:/bin"
	t.Setenv("XDG_DATA_HOME", filepath.Join(fb.f.dir, "da`id`ta"))
	out, _, c := fb.boot(false, setup.BootOptions{})
	if c != "refused-boot" || fb.crontab != nil {
		t.Errorf("code %q, crontab written %v:\n%s", c, fb.crontab != nil, out)
	}
}

// TestBootRegisterDryRun: --register on a root that is not live registers nothing, as the
// companion's Isolation says of every form of setup boot.
func TestBootRegisterDryRun(t *testing.T) {
	fb := newFakeBoot(t, setup.MechTask)
	fb.elevate = func([]string) error { return setup.ErrElevateRefused }
	if _, _, c := fb.boot(true, setup.BootOptions{}); c != "needs-elevation" {
		t.Fatalf("code %q", c)
	}
	p := filepath.Join(fb.f.root, "config", "instance.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"mode": "live"`)) {
		t.Skip("the instance file names no discord.mode to change")
	}
	writeFileBytes(t, p, bytes.Replace(b, []byte(`"mode": "live"`), []byte(`"mode": "dry-run"`), 1))
	fb.elevated = true
	out, _, c := fb.boot(false, setup.BootOptions{Register: true})
	if fb.called("schtasks.exe /Create") != 0 {
		t.Errorf("a dry-run root was registered: code %q:\n%s", c, out)
	}
}
