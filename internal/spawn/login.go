// SPDX-License-Identifier: GPL-3.0-or-later

package spawn

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// The engine's own sign-in for a subscription credential's config directory (ADR 0022,
// Amendments from the login relay's build; 05-debug-interface-credentials.md, The host
// sign-in): `<engine> auth login` and `<engine> auth status`, each with the environment
// EngineVersion builds, so no inherited CLAUDE* or ANTHROPIC_* name reaches the child but
// CLAUDE_CODE_GIT_BASH_PATH (keptInherited). Each runs in the config directory itself, so no
// project's .claude/ of the caller's working directory is read. Nothing here reads, keeps or
// logs what the engine prints: the console form leaves it on the caller's terminal, the pipe
// form hands it to the caller's writers, and the status form drops it (it names the account).

// statusTimeout bounds `auth status`.
const statusTimeout = 30 * time.Second

// loginWaitDelay bounds how long the pipe form waits for its copy goroutines once the child
// has exited (a stdin reader that never returns, a pipe a leftover grandchild holds).
const loginWaitDelay = 5 * time.Second

// loginEnv is the sign-in's environment for configDir: the parent's, stripped as Environment
// strips it, then CLAUDE_CONFIG_DIR in slash form and DISABLE_AUTOUPDATER=1.
func loginEnv(configDir string) []string {
	return Environment(os.Environ(), []Var{{"CLAUDE_CONFIG_DIR", filepath.ToSlash(configDir)}, {"DISABLE_AUTOUPDATER", "1"}})
}

func loginCommand(ctx context.Context, enginePath, configDir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, enginePath, args...)
	cmd.Dir = configDir
	cmd.Env = loginEnv(configDir)
	return cmd
}

// EngineLogin runs `<enginePath> auth login` for configDir on three pipes: stdin is the
// child's input (the code), stdout and stderr receive what it prints (the link). On Windows
// the child has no window; on both hosts it is in a process group of its own, so a Ctrl-C in
// the caller's console does not reach it (the shape a bot uses: P48's companion, P51's relay).
// Cancelling ctx kills it. A non-zero exit is an *exec.ExitError; a child that could not start
// is a *Error with CodeSpawnFailed.
func EngineLogin(ctx context.Context, enginePath, configDir string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := loginCommand(ctx, enginePath, configDir, "auth", "login")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	cmd.SysProcAttr = sysProcAttr()
	cmd.WaitDelay = loginWaitDelay
	if err := cmd.Start(); err != nil {
		return &Error{CodeSpawnFailed, err.Error()}
	}
	return cmd.Wait()
}

// EngineLoginConsole runs `<enginePath> auth login` for configDir on the caller's own three
// standard handles, handed over as they are, with no creation flags: the child shares the
// caller's console and process group, so the engine's prompt and a Ctrl-C reach it. It waits
// without a time limit (ctx may still cancel it). exitCode is the child's exit code (-1 when a
// signal ended it); err is set only when the child could not start, a *Error with
// CodeSpawnFailed and exitCode -1.
func EngineLoginConsole(ctx context.Context, enginePath, configDir string) (exitCode int, err error) {
	cmd := loginCommand(ctx, enginePath, configDir, "auth", "login")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return -1, &Error{CodeSpawnFailed, err.Error()}
	}
	err = cmd.Wait()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return -1, &Error{CodeSpawnFailed, err.Error()}
	}
	return cmd.ProcessState.ExitCode(), nil
}

// OwnsDir reports whether dir, a directory, belongs to the caller's account: on Unix its uid is
// the caller's effective uid; on Windows its owner is the caller's own user, or the
// Administrators group while the caller's token lists that group (ownsDir). A directory that is
// missing or cannot be read is the error, an *os.PathError; a file that is not a directory is
// false.
func OwnsDir(dir string) (bool, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	if !fi.IsDir() {
		return false, nil
	}
	return ownsDir(dir, fi)
}

// EngineLoginStatus runs `<enginePath> auth status` for configDir, bounded by thirty seconds,
// both outputs dropped, and reads its exit code alone: nil for 0, else an error naming the
// code (or why it did not run). Only the exit code is read, since the output names the account.
func EngineLoginStatus(enginePath, configDir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), statusTimeout)
	defer cancel()
	cmd := loginCommand(ctx, enginePath, configDir, "auth", "status")
	cmd.SysProcAttr = sysProcAttr()
	cmd.WaitDelay = loginWaitDelay
	if err := cmd.Start(); err != nil {
		return &Error{CodeSpawnFailed, err.Error()}
	}
	err := cmd.Wait()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return &Error{CodeLoginStatus, "auth status did not exit within " + statusTimeout.String()}
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return &Error{CodeLoginStatus, "auth status exited " + strconv.Itoa(ee.ExitCode())}
	}
	return &Error{CodeLoginStatus, err.Error()}
}
