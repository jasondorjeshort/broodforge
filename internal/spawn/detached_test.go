// SPDX-License-Identifier: GPL-3.0-or-later

package spawn

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The detached child of TestStartDetached is this test binary run with envDetached naming a
// directory: it prints `started`, starts itself once more as a plain child (envDetachedRole
// grandchild), which writes consoleShared's answer to <dir>/console, then waits for <dir>/go,
// prints `done` and exits 3. With envDetachedRole parent it is the starter instead: it starts
// the child through StartDetached, writes the child's pid to <dir>/pid and returns at once.
const (
	envDetached     = "BFTEST_DETACHED"
	envDetachedRole = "BFTEST_DETACHED_ROLE"
)

// init runs the child, the grandchild or the parent when the test binary is started as one,
// before TestMain.
func init() { detachedMain() }

func detachedMain() {
	dir := os.Getenv(envDetached)
	if dir == "" {
		return
	}
	exe, err := os.Executable()
	switch os.Getenv(envDetachedRole) {
	case "grandchild":
		_ = os.WriteFile(filepath.Join(dir, "console"), []byte(consoleShared()), 0o600)
		os.Exit(0)
	case "parent":
		_ = os.Setenv(envDetachedRole, "")
		var d *Detached
		if err == nil {
			d, err = StartDetached(exe, nil, filepath.Join(dir, "out.log"))
		}
		if err != nil {
			os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(5)
		}
		_ = os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(d.Pid)), 0o600)
		os.Exit(0)
	}
	os.Stdout.WriteString("started\n")
	if err == nil {
		gc := exec.Command(exe)
		gc.Env = append(os.Environ(), envDetachedRole+"=grandchild")
		err = gc.Run()
	}
	if err != nil {
		os.Stdout.WriteString("grandchild: " + err.Error() + "\n")
	}
	for range 600 {
		if _, err := os.Stat(filepath.Join(dir, "go")); err == nil {
			os.Stdout.WriteString("done\n")
			os.Exit(3)
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Exit(4)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("no %s within 20 s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func logHas(path, text string) func() bool {
	return func() bool {
		b, _ := os.ReadFile(path)
		return strings.Contains(string(b), text)
	}
}

// checkConsole waits for the grandchild's report: on Windows it shares the child's hidden
// console, so no window opens for it.
func checkConsole(t *testing.T, dir string) {
	t.Helper()
	waitFor(t, "console report", func() bool { // written, not only made
		b, err := os.ReadFile(filepath.Join(dir, "console"))
		return err == nil && len(b) > 0
	})
	if b, _ := os.ReadFile(filepath.Join(dir, "console")); string(b) != "shared" {
		t.Errorf("the child's own child is in a console of its own (%q): it would open a window", b)
	}
}

// TestStartDetached: StartDetached returns while the child runs on, its output appended to the
// log; its plain child shares its hidden console (on Windows, so no window opens); and its exit
// arrives on the channel once it ends.
func TestStartDetached(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "out.log")
	if err := os.WriteFile(logPath, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envDetached, dir)
	t.Setenv(envDetachedRole, "")
	d, err := StartDetached(exe, nil, logPath)
	if err != nil {
		t.Fatal(err)
	}
	if d.Pid <= 0 {
		t.Errorf("pid %d", d.Pid)
	}
	waitFor(t, "started line", logHas(logPath, "started"))
	checkConsole(t, dir)
	select {
	case err := <-d.Exited:
		t.Fatalf("the child ended before it was told to: %v", err)
	default:
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-d.Exited:
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 3 {
			t.Errorf("exit %v, want code 3", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no exit on the channel within 20 s")
	}
	if b, _ := os.ReadFile(logPath); !strings.HasPrefix(string(b), "before\n") || !strings.Contains(string(b), "done\n") {
		t.Errorf("the log was not appended to: %q", b)
	}
}

// TestStartDetachedKill: Kill ends a child that would otherwise wait, and its exit arrives on
// the channel (setup's start after a bound passed).
func TestStartDetachedKill(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envDetached, dir)
	t.Setenv(envDetachedRole, "")
	logPath := filepath.Join(dir, "out.log")
	d, err := StartDetached(exe, nil, logPath)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "started line", logHas(logPath, "started"))
	checkConsole(t, dir) // the grandchild has exited: nothing but the child holds the log
	if err := d.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-d.Exited:
		if err == nil {
			t.Error("a killed child exited 0")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no exit on the channel within 20 s of the kill")
	}
	if logHas(logPath, "done")() {
		t.Error("the child ran to its end")
	}
}

// TestStartDetachedOutlivesParent:a parent that starts the child and returns at once leaves it
// running; it still prints `done` to the log when told to, after the parent is gone.
func TestStartDetachedOutlivesParent(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	parent := exec.Command(exe)
	parent.Env = append(os.Environ(), envDetached+"="+dir, envDetachedRole+"=parent")
	if out, err := parent.CombinedOutput(); err != nil {
		t.Fatalf("the parent: %v %s", err, out)
	}
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil || len(pid) == 0 {
		t.Fatalf("the parent wrote no pid: %v", err)
	}
	logPath := filepath.Join(dir, "out.log")
	waitFor(t, "started line after the parent returned", logHas(logPath, "started"))
	checkConsole(t, dir)
	if logHas(logPath, "done")() {
		t.Fatal("the child ended before it was told to")
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done line from the child "+string(pid), logHas(logPath, "done"))
	// The child exits right after its line; on Windows its handle on the log keeps the
	// temporary directory from being removed until then.
	waitFor(t, "the child's exit (the log removable)", func() bool { return os.Remove(logPath) == nil })
}
