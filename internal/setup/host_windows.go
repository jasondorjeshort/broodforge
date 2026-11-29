// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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
	return serviceInstalled(readTask, root, instance)
}

// readTask is the task's definition in a form whose encoding is known: the scheduler's own file
// %SystemRoot%\System32\Tasks\<name>, UTF-16 with a byte order mark, when this account may read
// it; else `schtasks.exe /Query /TN <name> /XML` through a pipe, whose single-byte text (it
// declares UTF-16 and is not, seen on the PC 2026-11-27) is decoded from the console's output code
// page, the OEM code page with no console, so a path outside ASCII reads back as registered.
func readTask(name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, `\/:`) || strings.Contains(name, "..") {
		return nil, errors.New("not a task name: " + name)
	}
	if dir, err := windows.GetSystemWindowsDirectory(); err == nil {
		if b, err := os.ReadFile(filepath.Join(dir, "System32", "Tasks", name)); err == nil && len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
			return b, nil
		}
	}
	out, err := exec.Command("schtasks.exe", "/Query", "/TN", name, "/XML").Output()
	if err != nil {
		return nil, err
	}
	return pipeText(out, pipeCodePage())
}

// cpOEM is CP_OEMCP, the system's OEM code page.
const cpOEM = 1

// pipeCodePage is the code page a console program writes a pipe in: the console's output code
// page, or the OEM code page with no console.
func pipeCodePage() uint32 {
	if cp, err := windows.GetConsoleOutputCP(); err == nil && cp != 0 {
		return cp
	}
	return cpOEM
}

// pipeText is a program's piped text as UTF-8: bytes opening with a byte order mark, and ASCII,
// as they are; anything else decoded from code page cp.
func pipeText(b []byte, cp uint32) ([]byte, error) {
	if len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) || bytes.HasPrefix(b, []byte("\xEF\xBB\xBF")) {
		return b, nil
	}
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return b, nil
	}
	n, err := windows.MultiByteToWideChar(cp, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil {
		return nil, err
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cp, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return nil, err
	}
	return []byte(string(utf16.Decode(u))), nil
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

// HostBoot is the Windows host's functions for the boot start (boot.go): the task through
// schtasks.exe, the token's elevation and user, a file's owner, the profile from the registry,
// and the administrator prompt through ShellExecuteExW.
func HostBoot() *BootHost {
	return &BootHost{
		Mechanism: func() string { return MechTask },
		Account:   currentAccount,
		Elevated:  func() bool { return windows.GetCurrentProcessToken().IsElevated() },
		Install:   profileInstall,
		Owner:     fileOwner,
		Run:       runProgram,
		Elevate:   elevateSelf,
		Exe:       os.Executable,
		Private:   privateFile,
		ReadTask:  readTask,
	}
}

// privateSDDL is the private directory's descriptor: owned by Administrators, a protected DACL
// granting full control to SYSTEM and Administrators alone, inherited by the file inside.
const privateSDDL = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// privateFile writes b as name in a new directory of a random name directly under ProgramData
// (whose Users may make folders but not delete or rename another's), created with privateSDDL
// rather than inheriting, so no unelevated process can change the file schtasks.exe reads; remove
// deletes the directory.
func privateFile(name string, b []byte) (string, func(), error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", nil, err
	}
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", nil, err
	}
	dir := filepath.Join(base, "broodforge-boot-"+hex.EncodeToString(rnd[:]))
	sd, err := windows.SecurityDescriptorFromString(privateSDDL)
	if err != nil {
		return "", nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", nil, err
	}
	// CreateDirectory fails on a name that exists: nothing made beforehand is ever used.
	if err := windows.CreateDirectory(p, sa); err != nil {
		return "", nil, err
	}
	runtime.KeepAlive(sd)
	remove := func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, name)
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		remove()
		return "", nil, err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		remove()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		remove()
		return "", nil, err
	}
	return file, remove, nil
}

// currentAccount is the token's user: its SID and DOMAIN\name.
func currentAccount() (Account, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return Account{}, err
	}
	a := Account{SID: tu.User.Sid.String()}
	if name, domain, _, err := tu.User.Sid.LookupAccount(""); err == nil {
		a.Name = domain + `\` + name
	} else {
		a.Name = a.SID
	}
	return a, nil
}

// profileList is the registry key whose subkey per SID holds the profile's folder.
const profileList = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`

// profileInstall is <install> for sid: its ProfileImagePath under ProfileList (read there, not
// from the environment, so the elevated half finds the same folder), then
// AppData/Local/Programs/Broodforge/<instance>.
func profileInstall(sid, instance string) (string, error) {
	if !digitsAndDashes(strings.TrimPrefix(sid, "S-")) {
		return "", errors.New("not a SID: " + sid)
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, profileList+sid, registry.QUERY_VALUE)
	if err != nil {
		return "", errors.New("no profile for " + sid + ": " + err.Error())
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return "", errors.New("no ProfileImagePath for " + sid + ": " + err.Error())
	}
	if typ == registry.EXPAND_SZ {
		if v, err = registry.ExpandString(v); err != nil {
			return "", err
		}
	}
	return filepath.Join(v, "AppData", "Local", "Programs", "Broodforge", instance), nil
}

// fileOwner is the SID of path's owner.
func fileOwner(path string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	o, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	return o.String(), nil
}

// runProgram runs name with args to its end: stdout and stderr together.
func runProgram(stdin []byte, name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...)
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	return c.CombinedOutput()
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
	swHide                = 0
)

// procShellExecuteExW is shell32's ShellExecuteExW, loaded on first use.
var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// elevateSelf raises the administrator prompt for this binary with args (verb runas, window
// hidden) and waits for the process up to wait.
func elevateSelf(args []string, wait time.Duration) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return err
	}
	info := &shellExecuteInfo{fMask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI, lpVerb: verb, lpFile: file,
		lpParameters: params, nShow: swHide}
	info.cbSize = uint32(unsafe.Sizeof(*info))
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(info)))
	runtime.KeepAlive(info)
	if r == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return ErrElevateRefused
		}
		return callErr
	}
	if info.hProcess == 0 {
		return nil
	}
	defer windows.CloseHandle(info.hProcess)
	ev, err := windows.WaitForSingleObject(info.hProcess, uint32(wait/time.Millisecond))
	if err != nil {
		return err
	}
	if ev == uint32(windows.WAIT_TIMEOUT) {
		return ErrElevateTimeout
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &code); err == nil && code != 0 {
		return errors.New("the elevated setup exited " + strconv.Itoa(int(code)))
	}
	return nil
}
