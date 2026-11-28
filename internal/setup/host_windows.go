// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// The Windows host part of setup (.claude/rules/go.md: host code by nature): the console's
// echo for a hidden answer, the pinned engine's place, the hint of a denied address, the
// scheduled task that runs the bot (read and started through schtasks.exe).

// StdinTerminal reports whether stdin is a console, and the switch that turns its echo off for
// one hidden answer.
func StdinTerminal() (bool, func() (restore func())) {
	h := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return false, nil
	}
	return true, func() func() {
		if windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT) != nil {
			return nil
		}
		return func() { _ = windows.SetConsoleMode(h, mode) }
	}
}

// engineName is the engine binary on PATH: the .exe, never the npm .cmd shim (ADR 0020).
const engineName = "claude.exe"

// pinnedEngine is %ProgramData%\Broodforge\engine\claude.exe, where setup host puts it.
func pinnedEngine(lookup func(string) (string, bool)) string {
	pd, ok := lookup("ProgramData")
	if !ok || pd == "" {
		return ""
	}
	return filepath.Join(pd, "Broodforge", "engine", "claude.exe")
}

// deniedHint is what the owner does about a denied control address (the companion's PC shell rule).
const deniedHint = "run this from an elevated PowerShell"

// ServiceInstalled names the scheduled task that runs the bot on root (decisions/
// 0027-setup-guided.md, The start): Broodforge-<instance> (scripts/dev-task.ps1's, and setup
// boot's) or Broodforge (setup service's), whose action names root. A task this account cannot
// see or read is none.
func ServiceInstalled(root, instance string) (string, bool) {
	return serviceInstalled(queryTask, root, instance)
}

// queryTask is `schtasks.exe /Query /TN <name> /XML`, its output as the pipe gives it.
func queryTask(name string) ([]byte, error) {
	return exec.Command("schtasks.exe", "/Query", "/TN", name, "/XML").Output()
}

func serviceInstalled(query func(string) ([]byte, error), root, instance string) (string, bool) {
	for _, name := range []string{"Broodforge-" + instance, "Broodforge"} {
		b, err := query(name)
		if err != nil {
			continue
		}
		t, err := parseTaskXML(b)
		if err != nil {
			continue
		}
		if sameRoot(taskRoot(t.Arguments), root) {
			return name, true
		}
	}
	return "", false
}

// ServiceStart starts the named task with `schtasks.exe /Run /TN <name>`; a refusal's text is
// schtasks' first line.
func ServiceStart(name string) error {
	out, err := exec.Command("schtasks.exe", "/Run", "/TN", name).CombinedOutput()
	if err == nil {
		return nil
	}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return errors.New(l)
		}
	}
	return err
}

// taskDef is what setup reads of a task's definition: its first principal and its first action.
type taskDef struct {
	UserID, LogonType  string
	Command, Arguments string
}

// parseTaskXML reads schtasks' /XML output. Through a pipe it is single-byte text with no byte
// order mark that still declares encoding="UTF-16" (seen on the PC, 2026-11-27), so the bytes
// are decoded as UTF-16 only when they open with a byte order mark, and the declared encoding
// is ignored either way: encoding/xml refuses a declared UTF-16 it has no reader for.
func parseTaskXML(b []byte) (taskDef, error) {
	switch {
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		b = fromUTF16(b[2:], binary.LittleEndian)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		b = fromUTF16(b[2:], binary.BigEndian)
	default:
		b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var t struct {
		Principals struct {
			Principal []struct {
				UserID    string `xml:"UserId"`
				LogonType string `xml:"LogonType"`
			} `xml:"Principal"`
		} `xml:"Principals"`
		Actions struct {
			Exec []struct {
				Command   string `xml:"Command"`
				Arguments string `xml:"Arguments"`
			} `xml:"Exec"`
		} `xml:"Actions"`
	}
	if err := dec.Decode(&t); err != nil {
		return taskDef{}, err
	}
	var d taskDef
	if p := t.Principals.Principal; len(p) > 0 {
		d.UserID, d.LogonType = strings.TrimSpace(p[0].UserID), strings.TrimSpace(p[0].LogonType)
	}
	if e := t.Actions.Exec; len(e) > 0 {
		d.Command, d.Arguments = strings.TrimSpace(e[0].Command), strings.TrimSpace(e[0].Arguments)
	}
	return d, nil
}

// fromUTF16 is UTF-16 text in the given byte order as UTF-8.
func fromUTF16(b []byte, order binary.ByteOrder) []byte {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return []byte(string(utf16.Decode(u)))
}

// taskRootRE finds the root in a task's arguments: `-Root "<path>"` as dev-task.ps1's
// Get-TaskTarget reads it (PowerShell's -match ignores case), or `--root <path>`, quoted or
// bare, in setup service's and setup boot's form.
var taskRootRE = regexp.MustCompile(`(?:^|\s)(?:(?i:-Root)\s+"([^"]*)"|--root\s+(?:"([^"]*)"|(\S+)))`)

// taskRoot is the root a task's arguments name, "" for none.
func taskRoot(args string) string {
	m := taskRootRE.FindStringSubmatch(args)
	if m == nil {
		return ""
	}
	for _, g := range m[1:] {
		if g != "" {
			return g
		}
	}
	return ""
}

// sameRoot compares two roots as cleaned paths, letter case ignored.
func sameRoot(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(filepath.FromSlash(a)), filepath.Clean(filepath.FromSlash(b)))
}
