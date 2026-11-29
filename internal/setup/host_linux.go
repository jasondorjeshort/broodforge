// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/jasondorjeshort/broodforge/internal/spawn"
)

// The Linux host part of setup (.claude/rules/go.md: host code by nature): the terminal's echo
// for a hidden answer, the pinned engine's place, the hint of a denied address, and the boot
// start's user unit and crontab line (decisions/0027-setup-boot.md, Linux).

// StdinTerminal reports whether stdin is a terminal, and the switch that turns its echo off
// for one hidden answer.
func StdinTerminal() (bool, func() (restore func())) {
	fd := int(os.Stdin.Fd())
	if _, err := unix.IoctlGetTermios(fd, unix.TCGETS); err != nil {
		return false, nil
	}
	return true, func() func() {
		t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
		if err != nil {
			return nil
		}
		old := *t
		t.Lflag &^= unix.ECHO
		if unix.IoctlSetTermios(fd, unix.TCSETS, t) != nil {
			return nil
		}
		return func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, &old) }
	}
}

// engineName is the engine binary on PATH.
const engineName = "claude"

// pinnedEngine is /opt/broodforge/engine/claude, where the droplet's setup host puts it.
func pinnedEngine(func(string) (string, bool)) string { return "/opt/broodforge/engine/claude" }

// deniedHint is what the owner does about a denied control address.
const deniedHint = "run this with sudo"

// HostBoot is the Linux host's functions for the boot start (boot.go): systemd when
// /run/systemd/system is a directory, else cron when crontab is on PATH; the account; programs
// run plainly; sudo with the terminal attached. No elevation, owner or profile: those are the
// task's.
func HostBoot() *BootHost {
	return &BootHost{
		Mechanism: linuxMechanism,
		Account: func() (Account, error) {
			u, err := user.Current()
			if err != nil {
				return Account{}, err
			}
			return Account{Name: u.Username}, nil
		},
		Elevated: func() bool { return false },
		Run:      runProgram,
		Sudo: func(args ...string) error {
			c := exec.Command("sudo", args...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			return c.Run()
		},
		Exe: os.Executable,
	}
}

// linuxMechanism is systemd, cron or "".
func linuxMechanism() string {
	if st, err := os.Stat("/run/systemd/system"); err == nil && st.IsDir() {
		return MechSystemd
	}
	if _, err := exec.LookPath("crontab"); err == nil {
		return MechCron
	}
	return ""
}

// runProgram runs name with args to its end: stdout and stderr together.
func runProgram(stdin []byte, name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...)
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	return c.CombinedOutput()
}

// linuxUnitPath is the user unit of instance under ${XDG_CONFIG_HOME:-~/.config}.
func linuxUnitPath(instance string) string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" || !filepath.IsAbs(dir) {
		h, _ := os.UserHomeDir()
		dir = filepath.Join(h, ".config")
	}
	return filepath.Join(dir, "systemd", "user", bootName(MechSystemd, instance))
}

// ServiceInstalled names the boot start that runs the bot on root (decisions/0027-setup-boot.md,
// What start sees): the user unit broodforge-<instance>.service whose ExecStart names root, or
// the crontab line of this instance's mark that does. P26 adds its own unit.
func ServiceInstalled(root, instance string) (string, bool) {
	if b, err := os.ReadFile(linuxUnitPath(instance)); err == nil {
		if samePath(MechSystemd, taskRoot(unitExecStart(string(b))), root) {
			return bootName(MechSystemd, instance), true
		}
	}
	if out, err := exec.Command("crontab", "-l").Output(); err == nil {
		if l := cronLineOf(string(out), instance); l != "" && samePath(MechCron, taskRoot(l), root) {
			return bootName(MechCron, instance), true
		}
	}
	return "", false
}

// ServiceStart starts the named boot start: `systemctl --user start <unit>`, or for the crontab
// line its action as a detached process, its output appended to <root>/data/serve.out.log.
func ServiceStart(name string) error {
	if strings.HasSuffix(name, ".service") {
		out, err := exec.Command("systemctl", "--user", "start", name).CombinedOutput()
		if err != nil {
			return errors.New(firstLine(out, err))
		}
		return nil
	}
	instance, ok := strings.CutPrefix(name, "broodforge-")
	if !ok {
		return errors.New("no service " + name + " on this host")
	}
	out, err := exec.Command("crontab", "-l").Output()
	if err != nil {
		return errors.New("crontab -l: " + firstLine(out, err))
	}
	l := cronLineOf(string(out), instance)
	root, bin := taskRoot(l), actionBinary(l)
	if root == "" || bin == "" {
		return errors.New("the crontab line of " + instance + " names no root")
	}
	_, err = spawn.StartDetached(bin, []string{"--root", root, "serve", "--restart"}, filepath.Join(root, "data", serveLogName))
	return err
}
