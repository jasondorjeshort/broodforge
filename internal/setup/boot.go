// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
)

// The boot start (decisions/0027-setup-boot.md; ADR 0027, Amendments 2026-11-27): one
// registration with the host that starts this root's bot when the computer starts, under the
// account that ran setup, through `serve --restart`. The step `boot` sits between check and start;
// `setup boot` is the command with --status, --remove, --print and --register. Every definition is
// a function of instance, root, binary, account and PATH that touches no host; every host call
// goes through Env.Boot, so the tests script the host.

// The mechanisms, --by's values (the companion's table).
const (
	MechTask    = "task"
	MechSystemd = "systemd"
	MechCron    = "cron"
)

// The boot start's refusal codes (ADR 0027, Amendments 2026-11-27 (e)); needs-elevation is
// CodeNeedsElev.
const (
	CodeRefusedBoot  = "refused-boot"
	CodeMismatchBoot = "mismatch-boot"
)

// adminsSID is BUILTIN\Administrators, the owner of what an elevated process writes.
const adminsSID = "S-1-5-32-544"

// elevateWait bounds the wait for the elevated half the prompt starts.
const elevateWait = 60 * time.Second

// ErrElevateRefused and ErrElevateTimeout are Boot.Elevate's two ends that are not the elevated
// process's own exit: the prompt refused, and the wait run out.
var (
	ErrElevateRefused = errors.New("the administrator prompt was refused")
	ErrElevateTimeout = errors.New("the elevated setup did not end in time")
)

// Account is the account that runs setup: its name (DOMAIN\user on Windows, the user name on
// Linux) and, on Windows, its SID.
type Account struct {
	Name string
	SID  string
}

// BootHost is Env.Boot, the host's functions the boot start calls; nil is `skip  boot  no host`. The
// CLI sets the host's (HostBoot) and Status.
type BootHost struct {
	// Mechanism is the host's own: task on Windows; on Linux systemd when /run/systemd/system is a
	// directory, else cron when crontab is on PATH, else "".
	Mechanism func() string
	// Account is the account this process runs as.
	Account func() (Account, error)
	// Elevated reports whether this process holds an administrator's token (Windows).
	Elevated func() bool
	// Install is <install> for the account of sid on Windows: <profile>/AppData/Local/Programs/
	// Broodforge/<instance>, the profile read from the registry's ProfileList. nil off Windows.
	Install func(sid, instance string) (string, error)
	// Owner is the SID of the owner of path (Windows).
	Owner func(path string) (string, error)
	// Run runs a program to its end with stdin (nil: none): its stdout and stderr together, and
	// its error, an *exec.ExitError for a non-zero exit.
	Run func(stdin []byte, name string, args ...string) ([]byte, error)
	// Elevate raises the administrator prompt for this binary with args, its window hidden, and
	// waits for it up to wait: ErrElevateRefused, ErrElevateTimeout, or the start's own error.
	// nil where there is none.
	Elevate func(args []string, wait time.Duration) error
	// Sudo runs sudo with args and the terminal attached. nil where there is none.
	Sudo func(args ...string) error
	// Exe is this binary's path; the copy's source.
	Exe func() (string, error)
	// Private writes b as name in a directory it makes itself, which only SYSTEM and
	// Administrators may change, and returns the file and the removal of that directory: the
	// elevated half hands schtasks.exe the bytes it checked, never the file the unelevated account
	// can still rewrite. nil off Windows (where nothing is registered elevated).
	Private func(name string, b []byte) (path string, remove func(), err error)
	// ReadTask is the definition of the task name as registered, in a form whose encoding is
	// known (UTF-16 with a byte order mark, or UTF-8): the read-back. nil runs
	// `schtasks.exe /Query /TN <name> /XML` through Run.
	ReadTask func(name string) ([]byte, error)
	// Status is `status` on root: its lines as the command prints them, and whether a bot
	// answers serving.
	Status func(ctx context.Context, root string) ([]string, bool)
}

// BootOptions are `setup boot`'s flags.
type BootOptions struct {
	Root     string
	By       string // --by: task, systemd or cron; "" is the host's
	Elevate  string // --elevate yes|no; "" is yes
	Status   bool
	Remove   bool
	Print    bool
	Register bool
	JSON     bool
}

// bootName is the registration's name for mech and instance.
func bootName(mech, instance string) string {
	switch mech {
	case MechTask:
		return "Broodforge-" + instance
	case MechSystemd:
		return "broodforge-" + instance + ".service"
	}
	return "broodforge-" + instance
}

// bootBinName is the installed binary's file name.
func bootBinName(mech string) string {
	if mech == MechTask {
		return "broodforge.exe"
	}
	return "broodforge"
}

// bootArgs is the action's arguments after the binary, the root in forward slashes, quoted.
func bootArgs(root string) string { return `--root "` + filepath.ToSlash(root) + `" serve --restart` }

// bootAction is the action as one line, both paths quoted.
func bootAction(binary, root string) string { return `"` + binary + `" ` + bootArgs(root) }

// winPath is a slash path with backslashes, on any host (the task's own form).
func winPath(p string) string { return strings.ReplaceAll(p, "/", `\`) }

// taskXML is the task definition (the companion, Windows: dev-task.ps1's Get-TaskXml with three
// changes): the action with WorkingDirectory <install>, the principal sid S4U at least privilege,
// the descriptor carried as RegistrationInfo/SecurityDescriptor. binary is slash form.
func taskXML(instance, root, binary, sid string) string {
	// Text escaped for element content: &, < and > (quotes stay as written, as Task Scheduler
	// prints them).
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	install := filepath.ToSlash(filepath.Dir(filepath.Dir(filepath.FromSlash(binary))))
	if i := strings.LastIndex(binary, "/bin/"); i > 0 {
		install = binary[:i]
	}
	desc := "Broodforge instance " + instance + ": serve --restart on " + filepath.ToSlash(root) +
		", started when this computer starts (setup boot)."
	var b strings.Builder
	w := func(s string) { b.WriteString(s + "\n") }
	w(`<?xml version="1.0" encoding="UTF-16"?>`)
	w(`<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">`)
	w(`  <RegistrationInfo>`)
	w(`    <Description>` + esc(desc) + `</Description>`)
	w(`    <SecurityDescriptor>` + esc("D:(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGX;;;"+sid+")") + `</SecurityDescriptor>`)
	w(`  </RegistrationInfo>`)
	w(`  <Triggers>`)
	w(`    <BootTrigger>`)
	w(`      <Enabled>true</Enabled>`)
	w(`    </BootTrigger>`)
	w(`  </Triggers>`)
	w(`  <Principals>`)
	w(`    <Principal id="Author">`)
	w(`      <UserId>` + esc(sid) + `</UserId>`)
	w(`      <LogonType>S4U</LogonType>`)
	w(`      <RunLevel>LeastPrivilege</RunLevel>`)
	w(`    </Principal>`)
	w(`  </Principals>`)
	w(`  <Settings>`)
	w(`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>`)
	w(`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>`)
	w(`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>`)
	w(`    <AllowHardTerminate>true</AllowHardTerminate>`)
	w(`    <StartWhenAvailable>true</StartWhenAvailable>`)
	w(`    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>`)
	w(`    <IdleSettings>`)
	w(`      <StopOnIdleEnd>false</StopOnIdleEnd>`)
	w(`      <RestartOnIdle>false</RestartOnIdle>`)
	w(`    </IdleSettings>`)
	w(`    <AllowStartOnDemand>true</AllowStartOnDemand>`)
	w(`    <Enabled>true</Enabled>`)
	w(`    <Hidden>true</Hidden>`)
	w(`    <RunOnlyIfIdle>false</RunOnlyIfIdle>`)
	w(`    <WakeToRun>false</WakeToRun>`)
	w(`    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>`)
	w(`    <Priority>7</Priority>`)
	w(`    <RestartOnFailure>`)
	w(`      <Interval>PT1M</Interval>`)
	w(`      <Count>3</Count>`)
	w(`    </RestartOnFailure>`)
	w(`  </Settings>`)
	w(`  <Actions Context="Author">`)
	w(`    <Exec>`)
	w(`      <Command>` + esc(`"`+winPath(binary)+`"`) + `</Command>`)
	w(`      <Arguments>` + esc(bootArgs(root)) + `</Arguments>`)
	w(`      <WorkingDirectory>` + esc(winPath(install)) + `</WorkingDirectory>`)
	w(`    </Exec>`)
	w(`  </Actions>`)
	w(`</Task>`)
	return b.String()
}

// utf16File is text as UTF-16 little-endian with a byte order mark, as data/boot-task.xml is
// written and compared.
func utf16File(text string) []byte {
	u := utf16.Encode([]rune(text))
	b := make([]byte, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2+2*i:], c)
	}
	return b
}

// systemdUnit is the user unit (the companion, Linux): the action with Restart=no, the PATH of
// the run that installs it ("" leaves the line out).
func systemdUnit(instance, root, binary, path string) string {
	var b strings.Builder
	w := func(s string) { b.WriteString(s + "\n") }
	w("[Unit]")
	w("Description=Broodforge instance " + instance + ", root " + filepath.ToSlash(root))
	w("")
	w("[Service]")
	w("Type=simple")
	w("ExecStart=" + bootAction(binary, root))
	if path != "" {
		w(`Environment="PATH=` + path + `"`)
	}
	w("KillMode=mixed")
	w("TimeoutStopSec=45")
	w("Restart=no")
	w("")
	w("[Install]")
	w("WantedBy=default.target")
	return b.String()
}

// cronMark ends the crontab line of instance.
func cronMark(instance string) string { return "# broodforge-" + instance }

// cronLine is the crontab line (the companion, Linux).
func cronLine(instance, root, binary, path string) string {
	env := ""
	if path != "" {
		env = `PATH="` + path + `" `
	}
	return "@reboot " + env + bootAction(binary, root) + " >/dev/null 2>&1 " + cronMark(instance)
}

// cronEdit is crontab with every line of instance's mark dropped and line appended (line ""
// drops only).
func cronEdit(crontab, instance, line string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(crontab, "\r\n", "\n"), "\n") {
		if strings.HasSuffix(strings.TrimRight(l, " \t"), cronMark(instance)) {
			continue
		}
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if line != "" {
		out = append(out, line)
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// cronLineOf is crontab's line of instance's mark, "" for none.
func cronLineOf(crontab, instance string) string {
	for _, l := range strings.Split(strings.ReplaceAll(crontab, "\r\n", "\n"), "\n") {
		if strings.HasSuffix(strings.TrimRight(l, " \t"), cronMark(instance)) {
			return strings.TrimRight(l, " \t")
		}
	}
	return ""
}

// unitExecStart is a unit's ExecStart value, "" for none.
func unitExecStart(unit string) string {
	sc := bufio.NewScanner(strings.NewReader(unit))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "ExecStart="); ok {
			return v
		}
	}
	return ""
}

// actionBinary is the program an action line names: its first word, quoted or bare, after a
// leading `@reboot` and `PATH="..."`.
func actionBinary(action string) string {
	a := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(action), "@reboot"))
	a = strings.TrimSpace(a)
	if strings.HasPrefix(a, `PATH="`) {
		if i := strings.Index(a[6:], `"`); i >= 0 {
			a = strings.TrimSpace(a[6+i+1:])
		}
	}
	if strings.HasPrefix(a, `"`) {
		if i := strings.Index(a[1:], `"`); i >= 0 {
			return a[1 : 1+i]
		}
	}
	if f := strings.Fields(a); len(f) > 0 {
		return f[0]
	}
	return ""
}

// personSID reports whether sid is a person's account (the companion, Windows): S-1-5-21-...
// whose last part is 1000 or more, or an Entra ID one, S-1-12-1-... .
func personSID(sid string) bool {
	if rest, ok := strings.CutPrefix(sid, "S-1-12-1-"); ok {
		return digitsAndDashes(rest)
	}
	rest, ok := strings.CutPrefix(sid, "S-1-5-21-")
	if !ok || !digitsAndDashes(rest) {
		return false
	}
	parts := strings.Split(rest, "-")
	rid, err := strconv.ParseUint(parts[len(parts)-1], 10, 32)
	return err == nil && len(parts) >= 2 && rid >= 1000
}

func digitsAndDashes(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-") || strings.Contains(s, "--") {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// linuxRefused is the first character a Linux form cannot carry in p (the companion: %, $, ", a
// backtick, a backslash or a line break), named; "" when none.
func linuxRefused(p string) string {
	for _, c := range []struct{ ch, name string }{{"%", "%"}, {"$", "$"}, {`"`, `"`}, {`\`, "a backslash"}, {"`", "a backtick"}, {"\n", "a line break"}, {"\r", "a line break"}} {
		if strings.Contains(p, c.ch) {
			return c.name
		}
	}
	return ""
}

// taskDef is what setup reads of a task's definition: its first principal and its first action.
type taskDef struct {
	UserID, LogonType  string
	Command, Arguments string
}

// parseTaskXML reads a task's definition: schtasks' /XML output, or data/boot-task.xml. Through
// a pipe schtasks writes single-byte text with no byte order mark that still declares
// encoding="UTF-16" (seen on the PC, 2026-11-27), so the bytes are decoded as UTF-16 only when
// they open with a byte order mark, and the declared encoding is ignored either way:
// encoding/xml refuses a declared UTF-16 it has no reader for.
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

// taskRootRE finds the root in a task's arguments, a unit's ExecStart or a crontab line:
// `-Root "<path>"` as dev-task.ps1's Get-TaskTarget reads it (PowerShell's -match ignores case),
// or `--root <path>`, quoted or bare, in setup service's and setup boot's form.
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

// sameRoot compares two paths as cleaned paths, letter case ignored (Windows' rule, the task's).
func sameRoot(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(filepath.FromSlash(a)), filepath.Clean(filepath.FromSlash(b)))
}

// samePath is sameRoot for mech: letter case ignored for the task, kept for the Linux forms.
func samePath(mech, a, b string) bool {
	if mech == MechTask {
		return sameRoot(a, b)
	}
	return a != "" && filepath.Clean(filepath.FromSlash(a)) == filepath.Clean(filepath.FromSlash(b))
}

// unquote is s without its surrounding double quotes.
func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"`) }

// taskProgram is a task's Command as a slash path, on any host.
func taskProgram(cmd string) string { return strings.ReplaceAll(unquote(cmd), `\`, "/") }

// bootTarget is what one boot start of this root is made of.
type bootTarget struct {
	mech, name string
	acct       Account
	install    string // <install> or paths.install, slash form
	binary     string // the installed binary the action names, slash form
	copy       bool   // paths.install is empty: this binary and share/ are copied to install
	src, share string // this binary and the share/ beside its parent, slash form
	path       string // the PATH the Linux forms carry; "" left out
	warn       string // a warning: line about the PATH
}

// bootReg is what is registered under the name: the root its action names, what it runs,
// whether it is this command's own form (serve --restart), the program it runs and, for the
// unit, whether it is enabled.
type bootReg struct {
	present bool
	root    string
	runs    string
	own     bool
	program string
	enabled bool
	def     taskDef // the task's read-back
	unit    string  // the unit file's bytes
	line    string  // the crontab line
}

// xdg is the XDG base directory env names, else rel under the home directory, slash form.
func (s *State) xdg(env, rel string) string {
	if v, ok := s.env.LookupEnv(env); ok && v != "" && filepath.IsAbs(v) {
		return filepath.ToSlash(v)
	}
	h := ""
	if s.env.Home != nil {
		h, _ = s.env.Home()
	}
	return filepath.ToSlash(filepath.Join(h, rel))
}

// unitPath is the user unit's file.
func (s *State) unitPath() string {
	return s.xdg("XDG_CONFIG_HOME", ".config") + "/systemd/user/" + bootName(MechSystemd, s.instance)
}

// bootInstallDir is <install> for mech and the account, before paths.install.
func (s *State) bootInstallDir(mech string, acct Account) (string, error) {
	if mech != MechTask {
		return s.xdg("XDG_DATA_HOME", ".local/share") + "/broodforge/" + s.instance, nil
	}
	if s.env.Boot.Install == nil {
		return "", errors.New("no profile to install under on this host")
	}
	d, err := s.env.Boot.Install(acct.SID, s.instance)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(d), nil
}

// bootTarget settles the target for mech, or the `fix  boot` detail that refuses it. forPrint
// fills what it cannot learn with placeholders and checks no file.
func (s *State) bootTarget(mech string, inst *config.Doc, forPrint bool) (*bootTarget, string) {
	b := s.env.Boot
	t := &bootTarget{mech: mech, name: bootName(mech, s.instance)}
	acct, err := b.Account()
	switch {
	case err != nil && forPrint:
		acct = Account{Name: "<account>", SID: "<sid>"}
	case err != nil:
		return nil, fmt.Sprintf(recordBootAccount, control.OneLine(err.Error()))
	}
	if mech == MechTask {
		if acct.SID == "" {
			acct.SID = "<sid>" // --print off Windows
		}
		if !forPrint && !personSID(acct.SID) {
			return nil, fmt.Sprintf(textBootNotPerson, firstOf(acct.Name, acct.SID))
		}
	}
	t.acct = acct
	if p := inst.String("paths", "install"); p != "" {
		t.install = filepath.ToSlash(p)
		t.binary = t.install + "/bin/" + bootBinName(mech)
		if !forPrint && !isFile(filepath.FromSlash(t.binary)) {
			return nil, fmt.Sprintf(textBootMissing, t.binary)
		}
	} else {
		d, err := s.bootInstallDir(mech, acct)
		if err != nil {
			if !forPrint {
				return nil, fmt.Sprintf(recordBootInstall, control.OneLine(err.Error()))
			}
			h := ""
			if s.env.Home != nil {
				h, _ = s.env.Home()
			}
			d = filepath.ToSlash(filepath.Join(h, "AppData", "Local", "Programs", "Broodforge", s.instance))
		}
		t.install, t.copy = d, true
		t.binary = d + "/bin/" + bootBinName(mech)
		exe, err := b.Exe()
		if err != nil {
			return nil, fmt.Sprintf(recordBootExe, control.OneLine(err.Error()))
		}
		t.src = filepath.ToSlash(exe)
		parent := filepath.ToSlash(filepath.Dir(filepath.Dir(exe)))
		t.share = parent + "/share"
		if st, err := os.Stat(filepath.FromSlash(t.share)); !forPrint && (err != nil || !st.IsDir()) {
			return nil, fmt.Sprintf(textBootNoShare, parent)
		}
	}
	if mech != MechTask {
		for _, p := range []string{s.root, t.binary} {
			if c := linuxRefused(p); c != "" {
				return nil, fmt.Sprintf(textBootChar, p, c, mech)
			}
		}
		path, _ := s.env.LookupEnv("PATH")
		if c := linuxRefused(path); c != "" {
			t.warn = fmt.Sprintf(textBootPathLeft, c, mech)
		} else {
			t.path = path
		}
	}
	return t, ""
}

// definition is the text t registers: the task definition, the unit or the crontab line.
func (s *State) definition(t *bootTarget) string {
	switch t.mech {
	case MechTask:
		return taskXML(s.instance, s.root, t.binary, t.acct.SID)
	case MechSystemd:
		return systemdUnit(s.instance, s.root, t.binary, t.path)
	}
	return cronLine(s.instance, s.root, t.binary, t.path)
}

// run is Boot.Run.
func (s *State) bootRun(stdin []byte, name string, args ...string) ([]byte, error) {
	if s.env.Boot.Run == nil {
		return nil, errors.New("no host to run " + name + " on")
	}
	return s.env.Boot.Run(stdin, name, args...)
}

// firstLine is out's first non-empty line, else err's text.
func firstLine(out []byte, err error) string {
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	if err != nil {
		return control.OneLine(err.Error())
	}
	return ""
}

// readCrontab is `crontab -l`: "" for none ("no crontab for <user>").
func (s *State) readCrontab() (string, error) {
	out, err := s.bootRun(nil, "crontab", "-l")
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "no crontab") {
			return "", nil
		}
		return "", errors.New("crontab -l: " + firstLine(out, err))
	}
	return string(out), nil
}

// bootQuery reads what is registered under mech's name for this instance.
func (s *State) bootQuery(mech string) (bootReg, error) {
	return s.bootQueryName(mech, bootName(mech, s.instance))
}

func (s *State) bootQueryName(mech, name string) (bootReg, error) {
	var r bootReg
	switch mech {
	case MechTask:
		var out []byte
		var err error
		if s.env.Boot.ReadTask != nil {
			out, err = s.env.Boot.ReadTask(name)
		} else {
			out, err = s.bootRun(nil, "schtasks.exe", "/Query", "/TN", name, "/XML")
		}
		if err != nil {
			return r, nil // a task this account cannot see or read is none
		}
		d, err := parseTaskXML(out)
		if err != nil {
			return r, nil
		}
		r = bootReg{present: true, def: d, root: taskRoot(d.Arguments), program: taskProgram(d.Command), enabled: true,
			runs: strings.TrimSpace(d.Command + " " + d.Arguments)}
		r.own = strings.HasSuffix(d.Arguments, " serve --restart")
	case MechSystemd:
		b, err := os.ReadFile(filepath.FromSlash(s.unitPath()))
		if err != nil {
			return r, nil
		}
		exec := unitExecStart(string(b))
		r = bootReg{present: true, unit: string(b), root: taskRoot(exec), program: actionBinary(exec), runs: exec}
		r.own = strings.HasSuffix(exec, " serve --restart")
		out, err := s.bootRun(nil, "systemctl", "--user", "is-enabled", name)
		r.enabled = err == nil && strings.TrimSpace(string(out)) == "enabled"
	case MechCron:
		tab, err := s.readCrontab()
		if err != nil {
			return r, err
		}
		l := cronLineOf(tab, s.instance)
		if l == "" {
			return r, nil
		}
		r = bootReg{present: true, line: l, root: taskRoot(l), program: actionBinary(l), enabled: true,
			runs: strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(l, "@reboot "), cronMark(s.instance)))}
		r.own = strings.Contains(l, " serve --restart ")
	}
	return r, nil
}

// thisRoot reports whether r names this root.
func (s *State) thisRoot(mech string, r bootReg) bool {
	return r.present && samePath(mech, r.root, s.root)
}

// sameUser reports whether a task's user is the account: its SID, or its name (Task Scheduler may
// read back either).
func sameUser(user string, acct Account) bool {
	short := func(n string) string {
		if i := strings.LastIndex(n, `\`); i >= 0 {
			return n[i+1:]
		}
		return n
	}
	return user != "" && (strings.EqualFold(user, acct.SID) || strings.EqualFold(user, acct.Name) ||
		acct.Name != "" && strings.EqualFold(short(user), short(acct.Name)))
}

// registered reports whether r is t's definition as registered: the task's command, arguments,
// user and logon type; the unit's bytes and enabled; the crontab line.
func (s *State) registered(t *bootTarget, r bootReg) bool {
	if !r.present {
		return false
	}
	switch t.mech {
	case MechTask:
		return sameRoot(taskProgram(r.def.Command), t.binary) && r.def.Arguments == bootArgs(s.root) &&
			sameUser(r.def.UserID, t.acct) && strings.EqualFold(r.def.LogonType, "S4U")
	case MechSystemd:
		return r.unit == s.definition(t) && r.enabled
	}
	return r.line == s.definition(t)
}

// bootMech is the mechanism: --by, else the host's.
func (s *State) bootMech() string {
	if s.opt.BootBy != "" {
		return s.opt.BootBy
	}
	if s.env.Boot.Mechanism == nil {
		return ""
	}
	return s.env.Boot.Mechanism()
}

// bootWhat is S11.on's <what>.
func (s *State) bootWhat(mech string) string {
	switch mech {
	case MechTask:
		return fmt.Sprintf(textBootWhatTask, s.instance)
	case MechSystemd:
		return fmt.Sprintf(textBootWhatSystemd, s.instance)
	}
	return textBootWhatCron
}

// note prints a wrapped text on stderr, guided or not, but never under --json.
func (s *State) note(text string) {
	if s.env.Stderr != nil && !s.opt.JSON {
		fmt.Fprintln(s.env.Stderr, wrap(text))
	}
}

// bootFail ends an install that did not register: a demand's `fix  boot  <record>` and its
// refusal with code, guided followed by text; a wish's `skip  boot  not registered` followed by
// text, the run going on.
func (s *State) bootFail(demand bool, record, code string, text func()) (Line, error) {
	const step = "boot"
	after := func() error {
		s.title(11) // a no-op after the question, and for setup boot alone
		text()
		return nil
	}
	if demand {
		l := fix(step, record)
		if s.proseOn() && text != nil {
			s.covered = true
			l.After = after
		}
		return l, control.NewError(code, record)
	}
	l := skip(step, "not registered")
	if text != nil {
		l.After = after
	}
	return l, nil
}

// failedText is S11.failed for one line.
func (s *State) failedText(line string) func() {
	return func() {
		s.sayWrapped(fmt.Sprintf(textBootFailed, strings.TrimSuffix(line, "."), HostCommand(s.root)))
	}
}

// refusedText is S11.refused, with S11.space when the program's path holds a space.
func (s *State) refusedText() func() {
	return func() {
		s.say(textBootRefused)
		s.say("")
		host := HostCommand(s.root)
		s.say(fmt.Sprintf(textBootRefusedLine, host))
		if strings.HasPrefix(host, `"`) {
			s.say("")
			s.sayWrapped(textBootSpace)
		}
	}
}

// onText is S11.on after a registration, then, for setup boot alone, S11.notrunning or
// S11.handover.
func (s *State) onText(ctx context.Context, t *bootTarget) func() error {
	return func() error {
		s.title(11)
		host := HostCommand(s.root)
		s.sayWrapped(fmt.Sprintf(textBootOn, s.bootWhat(t.mech), t.install))
		s.say("")
		s.say(fmt.Sprintf(textBootOnCommands, host, host))
		s.say("")
		s.sayWrapped(fmt.Sprintf(textBootOnUpdate, host))
		if s.bootAlone {
			s.say("")
			addr, err := control.Address(s.root, s.instance)
			if err == nil && codeOf(probe(ctx, addr)) == CodeRunning {
				s.sayWrapped(fmt.Sprintf(textBootHandover, s.bootWhat(t.mech), host, host))
			} else {
				s.sayWrapped(fmt.Sprintf(textBootNotRunning, host))
			}
		}
		return nil
	}
}

// stepBoot is the step `boot` (the companion, The commands): the first row of its table that fits.
func stepBoot(ctx context.Context, s *State) (Line, error) {
	const step = "boot"
	if s.check {
		return s.bootCheck()
	}
	if s.opt.DryRun {
		return skip(step, "dry-run"), nil
	}
	inst, err := s.instanceDoc()
	if err != nil {
		return Line{}, toControl(err)
	}
	if inst == nil {
		return s.noConfig(step)
	}
	if l, done := s.bootSkips(inst); done {
		return l, nil
	}
	if s.opt.Boot == "no" {
		return skip(step, "no"), nil
	}
	if s.env.Boot == nil {
		return skip(step, "no host"), nil
	}
	mech := s.bootMech()
	var reg bootReg
	if mech != "" {
		if reg, err = s.bootQuery(mech); err != nil {
			reg = bootReg{} // an unreadable crontab: the install says so
		}
	}
	name := bootName(mech, s.instance)
	switch {
	case s.thisRoot(mech, reg) && reg.own:
		return s.bootRefresh(inst, mech, name)
	case s.thisRoot(mech, reg) && s.opt.Boot != "yes":
		return skip(step, name+"  installed  "+reg.runs), nil
	case s.opt.Boot == "yes":
		return s.bootInstall(ctx, inst, mech, reg, true)
	case s.asking() && s.guided:
		s.title(11)
		s.say(textBootAsk)
		yes, err := s.prompt.YesNo(step, "boot", textBootQuestion, false)
		if err != nil {
			return Line{}, err
		}
		if !yes {
			return skip(step, "no"), nil
		}
		return s.bootInstall(ctx, inst, mech, reg, false)
	}
	return skip(step, "no"), nil
}

// bootSkips are the rows before any registration: a root that is not live, a backend that is not
// same-account.
func (s *State) bootSkips(inst *config.Doc) (Line, bool) {
	const step = "boot"
	if inst.String("discord", "mode") != config.DiscordLive {
		return skip(step, "dry-run"), true
	}
	if b := inst.String("spawn", "backend"); b != "" && b != config.BackendSameAccount {
		return skip(step, "setup service"), true
	}
	return Line{}, false
}

// bootRefresh is the row of a boot start of this command's own form for this root: the copy
// refreshed when it differs, no question, no administrator.
func (s *State) bootRefresh(inst *config.Doc, mech, name string) (Line, error) {
	const step = "boot"
	t, msg := s.bootTarget(mech, inst, false)
	if msg != "" {
		if s.env.Stderr != nil && !s.opt.JSON {
			fmt.Fprintln(s.env.Stderr, "warning: "+fmt.Sprintf(textBootNotRefreshed, msg))
		}
		return skip(step, name+"  installed"), nil
	}
	refreshed, err := s.bootCopy(t)
	if err != nil {
		if s.env.Stderr != nil && !s.opt.JSON {
			fmt.Fprintln(s.env.Stderr, "warning: "+fmt.Sprintf(textBootNotRefreshed, fmt.Sprintf(recordBootCopy, t.install, control.OneLine(err.Error()))))
		}
		return skip(step, name+"  installed"), nil
	}
	if !refreshed {
		return skip(step, name+"  installed"), nil
	}
	l := ok(step, name+"  "+mech+"  "+t.binary+"  copy refreshed")
	l.After = func() error {
		s.title(11)
		s.sayWrapped(fmt.Sprintf(textBootRefreshed, t.install))
		return nil
	}
	return l, nil
}

// bootInstall installs, or replaces what differs: demand for setup boot and --boot yes, a wish
// for a typed yes.
func (s *State) bootInstall(ctx context.Context, inst *config.Doc, mech string, reg bootReg, demand bool) (Line, error) {
	const step = "boot"
	if mech == "" {
		return s.bootFail(demand, textBootNeither, CodeRefusedBoot, func() { s.sayWrapped(textBootNone) })
	}
	name := bootName(mech, s.instance)
	if reg.present && reg.root != "" && !s.thisRoot(mech, reg) {
		// A registration naming no root is no other root's: it is replaced as another form.
		that := filepath.ToSlash(reg.root)
		return s.bootFail(demand, fmt.Sprintf(textBootOtherRecord, name, that), CodeMismatchBoot, func() {
			s.sayWrapped(fmt.Sprintf(textBootOther, name, that, HostCommand(that)))
		})
	}
	t, msg := s.bootTarget(mech, inst, false)
	if msg != "" {
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	if t.warn != "" && s.env.Stderr != nil && !s.opt.JSON {
		fmt.Fprintln(s.env.Stderr, "warning: "+t.warn)
	}
	refreshed, err := s.bootCopy(t)
	if err != nil {
		msg := fmt.Sprintf(recordBootCopy, t.install, control.OneLine(err.Error()))
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	if reg.present && s.registered(t, reg) {
		if refreshed {
			l := ok(step, name+"  "+mech+"  "+t.binary+"  copy refreshed")
			l.After = func() error { s.sayWrapped(fmt.Sprintf(textBootRefreshed, t.install)); return nil }
			return l, nil
		}
		return skip(step, name+"  installed"), nil
	}
	switch mech {
	case MechTask:
		return s.bootTask(ctx, t, demand)
	case MechSystemd:
		return s.bootSystemd(ctx, t, demand)
	}
	return s.bootCron(ctx, t, demand)
}

// taskFile is data/boot-task.xml.
func (s *State) taskFile() string {
	return filepath.Join(filepath.FromSlash(s.root), "data", "boot-task.xml")
}

// bootTask writes the definition to data/boot-task.xml and has it registered: in process when
// elevated, else through the prompt on a terminal (S11.uac), then read back; not registered falls
// back to the printed line.
func (s *State) bootTask(ctx context.Context, t *bootTarget, demand bool) (Line, error) {
	const step = "boot"
	if err := os.MkdirAll(filepath.Dir(s.taskFile()), 0o700); err != nil {
		return Line{}, err
	}
	if err := os.WriteFile(s.taskFile(), utf16File(s.definition(t)), 0o600); err != nil {
		msg := fmt.Sprintf(recordBootCopy, filepath.ToSlash(s.taskFile()), control.OneLine(err.Error()))
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	b := s.env.Boot
	line := HostCommand(s.root) + " setup boot --register"
	if b.Elevated != nil && b.Elevated() {
		l, err := s.registerTask()
		if err != nil {
			if demand {
				return l, err
			}
			msg := l.Detail
			return s.bootFail(false, msg, CodeRefusedBoot, s.failedText(msg))
		}
		l.After = s.onText(ctx, t)
		return l, nil
	}
	if s.env.TTY && s.opt.BootElevate != "no" && b.Elevate != nil {
		s.note(textBootUAC)
		_ = b.Elevate([]string{"--root", s.root, "setup", "boot", "--register"}, elevateWait)
	}
	if r, _ := s.bootQuery(MechTask); s.registered(t, r) {
		l := ok(step, t.name+"  "+MechTask+"  "+t.binary)
		l.After = s.onText(ctx, t)
		return l, nil
	}
	return s.bootFail(demand, fmt.Sprintf(textBootNeedsAdmin, line), CodeNeedsElev, s.refusedText())
}

// registerTask is `setup boot --register`, the elevated half: it trusts nothing in
// data/boot-task.xml and refuses mismatch-boot, naming the part, unless the companion's four checks
// hold, then makes the one schtasks.exe call.
func (s *State) registerTask() (Line, error) {
	const step = "boot"
	b := s.env.Boot
	if b.Elevated == nil || !b.Elevated() {
		msg := fmt.Sprintf(textBootNeedsAdmin, HostCommand(s.root)+" setup boot --register")
		return fix(step, msg), control.NewError(CodeNeedsElev, msg)
	}
	file := s.taskFile()
	shown := filepath.ToSlash(file)
	raw, err := os.ReadFile(file)
	if err != nil {
		msg := fmt.Sprintf(textBootNoFile, shown)
		return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
	}
	mismatch := func(msg string) (Line, error) { return fix(step, msg), control.NewError(CodeMismatchBoot, msg) }
	d, err := parseTaskXML(raw)
	if err != nil {
		return mismatch(fmt.Sprintf(textBootNotDef, shown))
	}
	sid := d.UserID
	// (1) A person's account.
	if !personSID(sid) {
		return mismatch(fmt.Sprintf(textBootNotPerson, sid))
	}
	// (2) The file and config owned by the principal, or by Administrators when the principal is
	// this process's own user.
	self := Account{}
	if b.Account != nil {
		self, _ = b.Account()
	}
	for _, p := range []string{file, filepath.Join(filepath.FromSlash(s.root), "config")} {
		if b.Owner == nil {
			return mismatch(fmt.Sprintf(textBootOwnerUnknown, filepath.ToSlash(p), "no host to read it on"))
		}
		o, err := b.Owner(p)
		if err != nil {
			return mismatch(fmt.Sprintf(textBootOwnerUnknown, filepath.ToSlash(p), control.OneLine(err.Error())))
		}
		if !strings.EqualFold(o, sid) && !(o == adminsSID && strings.EqualFold(sid, self.SID)) {
			return mismatch(fmt.Sprintf(textBootOwner, filepath.ToSlash(p), o, sid))
		}
	}
	// (3) The command is <install>/bin/broodforge.exe, and it exists.
	inst, err := s.instanceDoc()
	if err != nil || inst == nil {
		return s.noConfig(step)
	}
	install := filepath.ToSlash(inst.String("paths", "install"))
	if install == "" {
		if b.Install == nil {
			return mismatch(fmt.Sprintf(recordBootInstall, "no profile to install under on this host"))
		}
		dir, err := b.Install(sid, s.instance)
		if err != nil {
			return mismatch(fmt.Sprintf(recordBootInstall, control.OneLine(err.Error())))
		}
		install = filepath.ToSlash(dir)
	}
	want := install + "/bin/" + bootBinName(MechTask)
	if !sameRoot(taskProgram(d.Command), want) {
		return mismatch(fmt.Sprintf(textBootCommand, unquote(d.Command), winPath(want)))
	}
	if !isFile(filepath.FromSlash(want)) {
		return mismatch(fmt.Sprintf(textBootMissing, want))
	}
	// (4) The file is, byte for byte, the definition made again.
	if !bytes.Equal(raw, utf16File(taskXML(s.instance, s.root, want, sid))) {
		return mismatch(fmt.Sprintf(textBootEdited, shown))
	}
	name := bootName(MechTask, s.instance)
	// schtasks.exe gets the bytes checked above, in a file no unelevated process can change:
	// data/boot-task.xml stays writable by the account it names, which could swap it between the
	// check and the call.
	if b.Private == nil {
		msg := fmt.Sprintf(textBootNoPrivate, "no host to write it on")
		return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
	}
	private, remove, err := b.Private("boot-task.xml", raw)
	if err != nil {
		msg := fmt.Sprintf(textBootNoPrivate, control.OneLine(err.Error()))
		return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
	}
	defer remove()
	if out, err := s.bootRun(nil, "schtasks.exe", "/Create", "/TN", name, "/XML", private, "/F"); err != nil {
		msg := firstLine(out, err)
		return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
	}
	return ok(step, name+"  "+MechTask+"  "+want), nil
}

// bootSystemd writes the user unit, reloads and enables it (never --now), then sees to linger.
func (s *State) bootSystemd(ctx context.Context, t *bootTarget, demand bool) (Line, error) {
	const step = "boot"
	path := filepath.FromSlash(s.unitPath())
	if err := writeAside(path, []byte(s.definition(t)), 0o644); err != nil {
		msg := fmt.Sprintf(recordBootCopy, filepath.ToSlash(path), control.OneLine(err.Error()))
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	user := t.acct.Name
	if _, err := s.bootRun(nil, "systemctl", "--user", "daemon-reload"); err != nil {
		_ = os.Remove(path)
		return s.bootFail(demand, fmt.Sprintf(textBootNoUserRecord, user), CodeRefusedBoot, func() {
			s.sayWrapped(fmt.Sprintf(textBootNoUser, user, user, HostCommand(s.root)))
		})
	}
	if out, err := s.bootRun(nil, "systemctl", "--user", "enable", t.name); err != nil {
		msg := "systemctl --user enable " + t.name + ": " + firstLine(out, err)
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	on := s.linger(user)
	if !on {
		_, _ = s.bootRun(nil, "loginctl", "--no-ask-password", "enable-linger", user)
		on = s.linger(user)
	}
	if !on && s.env.TTY && s.opt.BootElevate != "no" && s.env.Boot.Sudo != nil {
		s.note(textBootSudo)
		_ = s.env.Boot.Sudo("loginctl", "enable-linger", user)
		on = s.linger(user)
	}
	detail := t.name + "  " + MechSystemd + "  " + t.binary
	if !on {
		detail += "  linger off"
	}
	l := ok(step, detail)
	onText := s.onText(ctx, t)
	l.After = func() error {
		_ = onText()
		if !on {
			if s.proseOn() {
				s.say("")
				s.sayWrapped(fmt.Sprintf(textBootLinger, user))
				s.say("")
				s.say(fmt.Sprintf(textBootLingerLine, user))
			} else if s.env.Stderr != nil && !s.opt.JSON {
				fmt.Fprintln(s.env.Stderr, "warning: "+fmt.Sprintf(textBootLingerOff, user, lingerLine(user)))
			}
		}
		return nil
	}
	return l, nil
}

// lingerLine is the line an administrator runs for linger.
func lingerLine(user string) string { return "sudo loginctl enable-linger " + user }

// linger reports whether linger is on for user.
func (s *State) linger(user string) bool {
	out, err := s.bootRun(nil, "loginctl", "show-user", user, "--property=Linger")
	return err == nil && strings.TrimSpace(string(out)) == "Linger=yes"
}

// bootCron replaces the crontab's line of this instance.
func (s *State) bootCron(ctx context.Context, t *bootTarget, demand bool) (Line, error) {
	const step = "boot"
	tab, err := s.readCrontab()
	if err != nil {
		return s.bootFail(demand, err.Error(), CodeRefusedBoot, s.failedText(err.Error()))
	}
	if out, err := s.bootRun([]byte(cronEdit(tab, s.instance, s.definition(t))), "crontab", "-"); err != nil {
		msg := "crontab -: " + firstLine(out, err)
		return s.bootFail(demand, msg, CodeRefusedBoot, s.failedText(msg))
	}
	l := ok(step, t.name+"  "+MechCron+"  "+t.binary)
	l.After = s.onText(ctx, t)
	return l, nil
}

// bootRename is os.Rename; a test replaces it to play a file in use.
var bootRename = os.Rename

// bootCopy copies this binary and share/ to <install>/bin/ and <install>/share/ when paths.install
// is empty: a file equal by SHA-256 is left, any other written beside its place and renamed in,
// the old one renamed <name>.old first where it is in use, removed at the next refresh. It
// reports whether any file was written.
func (s *State) bootCopy(t *bootTarget) (bool, error) {
	if !t.copy {
		return false, nil
	}
	type pair struct{ src, dst string }
	pairs := []pair{{t.src, t.install + "/bin/" + bootBinName(t.mech)}}
	err := filepath.WalkDir(filepath.FromSlash(t.share), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(filepath.FromSlash(t.share), p)
		if err != nil {
			return err
		}
		pairs = append(pairs, pair{filepath.ToSlash(p), t.install + "/share/" + filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		return false, err
	}
	wrote := false
	for i, p := range pairs {
		mode := fs.FileMode(0o644)
		if i == 0 {
			mode = 0o755
		}
		w, err := copyIfDiffers(filepath.FromSlash(p.src), filepath.FromSlash(p.dst), mode)
		if err != nil {
			return wrote, err
		}
		wrote = wrote || w
	}
	return wrote, nil
}

// fileSum is path's SHA-256, nil when it cannot be read.
func fileSum(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil
	}
	return h.Sum(nil)
}

// copyIfDiffers copies src to dst unless they are equal by SHA-256.
func copyIfDiffers(src, dst string, mode fs.FileMode) (bool, error) {
	_ = os.Remove(dst + ".old") // a refresh before this one set it aside
	want := fileSum(src)
	if want == nil {
		return false, fmt.Errorf("%s cannot be read", filepath.ToSlash(src))
	}
	if got := fileSum(dst); got != nil && bytes.Equal(got, want) {
		return false, nil
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	return true, writeAside(dst, b, mode)
}

// writeAside writes b beside path and renames it in; where path is in use it is first renamed
// <name>.old.
func writeAside(path string, b []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := bootRename(tmp, path); err == nil {
		return nil
	}
	_ = os.Remove(path + ".old")
	if err := bootRename(path, path+".old"); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := bootRename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// bootCheck is the step under --check: one line, nothing changed, never a fix for an absent one.
func (s *State) bootCheck() (Line, error) {
	const step = "boot"
	if s.opt.DryRun {
		return skip(step, "dry-run"), nil
	}
	inst, err := s.instanceDoc()
	if err != nil || inst == nil {
		return skip(step, "not installed"), nil
	}
	if l, done := s.bootSkips(inst); done {
		return l, nil
	}
	if s.env.Boot == nil {
		return skip(step, "no host"), nil
	}
	mech := s.bootMech()
	if mech == "" {
		return skip(step, "not installed"), nil
	}
	reg, err := s.bootQuery(mech)
	if err != nil {
		return fix(step, err.Error()), nil
	}
	if !s.thisRoot(mech, reg) {
		return skip(step, "not installed"), nil
	}
	name := bootName(mech, s.instance)
	if mech == MechTask {
		if p23, _ := s.bootQueryName(MechTask, "Broodforge"); s.thisRoot(mech, p23) {
			return fix(step, fmt.Sprintf(textBootTwice, name)), nil
		}
	}
	if reg.program != "" && !isFile(filepath.FromSlash(reg.program)) && filepath.IsAbs(filepath.FromSlash(reg.program)) {
		return fix(step, fmt.Sprintf(textBootMissing, filepath.ToSlash(reg.program))), nil
	}
	if mech == MechSystemd && !reg.enabled {
		return fix(step, fmt.Sprintf(textBootNotEnabled, name)), nil
	}
	detail := name + "  " + mech + "  " + reg.runs
	if mech == MechSystemd {
		if acct, err := s.env.Boot.Account(); err == nil && !s.linger(acct.Name) {
			detail += "  linger off"
		}
	}
	return ok(step, detail), nil
}

// Boot is `setup boot` (the companion, The commands): the install, the command itself being the
// yes, or one of --status, --remove, --print, --register. It binds nothing and runs beside a bot
// or a setup; it starts nothing.
func Boot(ctx context.Context, o BootOptions, env Env) error {
	if env.Clock == nil {
		env.Clock = RealClock
	}
	if env.Home == nil {
		env.Home = os.UserHomeDir
	}
	// A leading ~ names the home folder as it does for setup (PowerShell passes it on as written);
	// one left over names no folder.
	if o.Root = expandHome(o.Root, env.Home); tildeLeft(o.Root) {
		return control.NewError("bad-args", "--root "+o.Root+": "+fmt.Sprintf(recordTilde, "it"))
	}
	opt := Options{Root: o.Root, Yes: true, JSON: o.JSON, Step: "boot", BootBy: o.By, BootElevate: o.Elevate}
	s := &State{opt: opt, env: env, alone: true, bootAlone: true, log: &runLog{clock: env.Clock}, current: "boot",
		guided: env.TTY && !o.JSON, titled: map[int]bool{11: true}}
	s.prompt = &prompter{ctx: ctx, in: newLineReader(env.Stdin), out: env.Stderr, yes: true}
	defer s.log.close()
	err := s.bootCommand(ctx, o)
	s.log.refusal(err)
	return err
}

func (s *State) bootCommand(ctx context.Context, o BootOptions) error {
	if err := s.resolve(); err != nil {
		return err
	}
	inst, err := s.instanceDoc()
	if err != nil {
		return toControl(err)
	}
	if inst == nil {
		l, err := s.noConfig("boot")
		if perr := s.emit(l); perr != nil {
			return perr
		}
		return err
	}
	if s.env.Boot == nil {
		return s.emit(skip("boot", "no host"))
	}
	switch {
	case o.Print:
		return s.bootPrint(inst)
	case o.Status:
		return s.bootStatus(ctx)
	}
	if err := s.log.open(s.root); err != nil {
		return err
	}
	step := Step{"boot", func(ctx context.Context, s *State) (Line, error) {
		switch {
		case o.Register:
			// A root that is not live never registers, by any form of setup boot.
			if l, done := s.bootSkips(inst); done {
				return l, nil
			}
			return s.registerTask()
		case o.Remove:
			return s.bootRemove(ctx, inst)
		}
		if l, done := s.bootSkips(inst); done {
			return l, nil
		}
		mech := s.bootMech()
		var reg bootReg
		if mech != "" {
			var err error
			if reg, err = s.bootQuery(mech); err != nil {
				return s.bootFail(true, err.Error(), CodeRefusedBoot, s.failedText(err.Error()))
			}
		}
		return s.bootInstall(ctx, inst, mech, reg, true)
	}}
	return s.runStep(ctx, step)
}

// bootRemove is --remove: the registration of this root unregistered (elevated on Windows, through
// the prompt or the printed line), nothing stopped, <install> kept.
func (s *State) bootRemove(ctx context.Context, inst *config.Doc) (Line, error) {
	const step = "boot"
	mech := s.bootMech()
	if mech == "" {
		return skip(step, "not installed"), nil
	}
	reg, err := s.bootQuery(mech)
	if err != nil {
		return fix(step, err.Error()), control.NewError(CodeRefusedBoot, err.Error())
	}
	if !s.thisRoot(mech, reg) {
		return skip(step, "not installed"), nil
	}
	name := bootName(mech, s.instance)
	install := filepath.ToSlash(inst.String("paths", "install"))
	if install == "" {
		acct := Account{}
		if s.env.Boot.Account != nil {
			acct, _ = s.env.Boot.Account()
		}
		install, _ = s.bootInstallDir(mech, acct)
	}
	done := ok(step, fmt.Sprintf(textBootRemovedRecord, name, install))
	done.After = func() error {
		s.sayWrapped(fmt.Sprintf(textBootRemoved, HostCommand(s.root)))
		return nil
	}
	b := s.env.Boot
	switch mech {
	case MechTask:
		if b.Elevated != nil && b.Elevated() {
			if out, err := s.bootRun(nil, "schtasks.exe", "/Delete", "/TN", name, "/F"); err != nil {
				msg := firstLine(out, err)
				return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
			}
			return done, nil
		}
		if s.env.TTY && s.opt.BootElevate != "no" && b.Elevate != nil {
			s.note(textBootUAC)
			_ = b.Elevate([]string{"--root", s.root, "setup", "boot", "--remove"}, elevateWait)
			if r, _ := s.bootQuery(mech); !s.thisRoot(mech, r) {
				return done, nil
			}
		}
		msg := fmt.Sprintf(textBootNeedsAdmin, HostCommand(s.root)+" setup boot --remove")
		return fix(step, msg), control.NewError(CodeNeedsElev, msg)
	case MechSystemd:
		_, _ = s.bootRun(nil, "systemctl", "--user", "disable", name)
		if err := os.Remove(filepath.FromSlash(s.unitPath())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fix(step, err.Error()), control.NewError(CodeRefusedBoot, err.Error())
		}
		_, _ = s.bootRun(nil, "systemctl", "--user", "daemon-reload")
		return done, nil
	}
	tab, err := s.readCrontab()
	if err != nil {
		return fix(step, err.Error()), control.NewError(CodeRefusedBoot, err.Error())
	}
	if out, err := s.bootRun([]byte(cronEdit(tab, s.instance, "")), "crontab", "-"); err != nil {
		msg := "crontab -: " + firstLine(out, err)
		return fix(step, msg), control.NewError(CodeRefusedBoot, msg)
	}
	return done, nil
}

// bootPrint is --print: the definition and the copy's paths, on any host and any configured root;
// nothing registered or copied.
func (s *State) bootPrint(inst *config.Doc) error {
	mech := s.bootMech()
	if mech == "" {
		msg := textBootNeither + "; pass --by"
		_ = s.emit(fix("boot", msg))
		return control.NewError(CodeRefusedBoot, msg)
	}
	t, msg := s.bootTarget(mech, inst, true)
	if msg != "" {
		_ = s.emit(fix("boot", msg))
		return control.NewError(CodeRefusedBoot, msg)
	}
	where := map[string]string{MechTask: filepath.ToSlash(s.taskFile()), MechSystemd: s.unitPath(), MechCron: "crontab"}[mech]
	w := s.env.Stdout
	fmt.Fprintf(w, "boot  %s  %s  %s\n", t.name, mech, where)
	def := s.definition(t)
	fmt.Fprint(w, def)
	if !strings.HasSuffix(def, "\n") {
		fmt.Fprintln(w)
	}
	if t.copy {
		fmt.Fprintf(w, "copy  %s  %s\n", t.src, t.binary)
		fmt.Fprintf(w, "copy  %s  %s\n", t.share, t.install+"/share")
	} else {
		fmt.Fprintf(w, "install  %s  paths.install\n", t.install)
	}
	if t.warn != "" && s.env.Stderr != nil {
		fmt.Fprintln(s.env.Stderr, "warning: "+t.warn)
	}
	return nil
}

// bootStatusJSON is --status --json.
type bootStatusJSON struct {
	Name        string   `json:"name"`
	Mechanism   string   `json:"mechanism"`
	State       string   `json:"state"`
	Detail      string   `json:"detail"`
	Binary      string   `json:"binary"`
	BinaryState string   `json:"binaryState"`
	Linger      string   `json:"linger,omitempty"`
	Fix         string   `json:"fix,omitempty"`
	Log         []string `json:"log"`
	Status      []string `json:"status"`
	Answers     bool     `json:"answers"`
}

// bootStatus is --status: the registration, the copy against this binary, linger, the last lines
// of data/boot.log, then status's own; exit 0 only when installed, not broken, and the bot answers.
func (s *State) bootStatus(ctx context.Context) error {
	b := s.env.Boot
	mech := s.bootMech()
	out := bootStatusJSON{Mechanism: mech, Name: bootName(mech, s.instance), State: "not-installed", Detail: "-", Log: []string{}, Status: []string{}}
	var reg bootReg
	if mech != "" {
		r, err := s.bootQuery(mech)
		if err != nil {
			out.State, out.Detail = "broken", err.Error()
		}
		reg = r
	}
	acct := Account{}
	if b.Account != nil {
		acct, _ = b.Account()
	}
	if s.thisRoot(mech, reg) {
		out.State, out.Detail = "installed", reg.runs
		switch {
		case reg.program != "" && filepath.IsAbs(filepath.FromSlash(reg.program)) && !isFile(filepath.FromSlash(reg.program)):
			out.State, out.Detail = "broken", fmt.Sprintf(textBootMissing, filepath.ToSlash(reg.program))
		case mech == MechSystemd && !reg.enabled:
			out.State, out.Detail = "broken", fmt.Sprintf(textBootNotEnabled, out.Name)
		}
	}
	// The copy: the program a registration of this command's form runs, else where it would be.
	out.Binary = filepath.ToSlash(reg.program)
	if !reg.own || out.Binary == "" {
		if d, err := s.bootInstallDir(mech, acct); err == nil {
			out.Binary = d + "/bin/" + bootBinName(mech)
		}
	}
	out.BinaryState = "missing"
	if have := fileSum(filepath.FromSlash(out.Binary)); have != nil {
		out.BinaryState = "differs"
		if exe, err := b.Exe(); err == nil && bytes.Equal(have, fileSum(exe)) {
			out.BinaryState = "current"
		}
	}
	if mech == MechSystemd {
		out.Linger = "on"
		if !s.linger(acct.Name) {
			out.Linger = "off"
			out.Fix = fmt.Sprintf(textBootLingerOff, acct.Name, lingerLine(acct.Name))
		}
	}
	if lb, err := os.ReadFile(filepath.Join(filepath.FromSlash(s.root), "data", "boot.log")); err == nil {
		lines := strings.Split(strings.TrimRight(string(lb), "\n"), "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		for _, l := range lines {
			if l != "" {
				out.Log = append(out.Log, l)
			}
		}
	}
	if b.Status != nil {
		out.Status, out.Answers = b.Status(ctx, s.root)
		if out.Status == nil {
			out.Status = []string{}
		}
	}
	w := s.env.Stdout
	if s.opt.JSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(w, "boot  %s  %s  %s  %s\n", out.Name, orDash(out.Mechanism), out.State, out.Detail)
		fmt.Fprintf(w, "binary  %s  %s\n", orDash(out.Binary), out.BinaryState)
		if out.Linger != "" {
			fmt.Fprintf(w, "linger  %s\n", out.Linger)
		}
		if out.Fix != "" {
			fmt.Fprintf(w, "fix  boot  %s\n", out.Fix)
		}
		for _, l := range out.Log {
			fmt.Fprintf(w, "log  %s\n", l)
		}
		for _, l := range out.Status {
			fmt.Fprintln(w, l)
		}
	}
	switch {
	case out.State != "installed":
		return control.NewError(CodeCheckFailed, "boot "+out.State)
	case !out.Answers:
		return control.NewError(CodeCheckFailed, textBootNoAnswer)
	}
	return nil
}

// bootOwnLog reports whether the boot start named name for this root is this command's own form,
// whose loop writes data/serve.out.log (the start's failure then names that log).
func (s *State) bootOwnLog(name string) bool {
	if s.env.Boot == nil {
		return false
	}
	mech := s.bootMech()
	if mech == "" {
		return false
	}
	r, err := s.bootQueryName(mech, name)
	return err == nil && s.thisRoot(mech, r) && r.own
}
