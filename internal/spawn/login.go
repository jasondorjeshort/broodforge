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
	"strings"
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
//
// A stdin that is not a file reaches the child through an OS pipe this function copies into,
// started only once the child runs (so a reader's first Read means the child started), and the
// return does not wait for that copy: a caller that keeps stdin open after the code (the relay,
// as C25's runs did) gets the exit as soon as the child exits, not os/exec's WaitDelay later with
// ErrWaitDelay. A copy still blocked on the caller's reader ends when the caller closes it.
func EngineLogin(ctx context.Context, enginePath, configDir string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := loginCommand(ctx, enginePath, configDir, "auth", "login")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = sysProcAttr()
	cmd.WaitDelay = loginWaitDelay
	var pr, pw *os.File
	if f, ok := stdin.(*os.File); ok {
		cmd.Stdin = f
	} else if stdin != nil {
		var err error
		if pr, pw, err = os.Pipe(); err != nil {
			return &Error{CodeSpawnFailed, err.Error()}
		}
		cmd.Stdin = pr
	}
	if err := cmd.Start(); err != nil {
		if pr != nil {
			_ = pr.Close()
			_ = pw.Close()
		}
		return &Error{CodeSpawnFailed, err.Error()}
	}
	if pr != nil {
		_ = pr.Close() // the child holds its own end
		go func() {
			_, _ = io.Copy(pw, stdin)
			_ = pw.Close()
		}()
	}
	err := cmd.Wait()
	if pw != nil {
		_ = pw.Close() // a copy still running fails at its next write
	}
	return err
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

// EngineLogin is the package's EngineLogin with the backend's engine path (the login relay's
// child, ADR 0022, Amendments from the login relay's build): the bot's own account runs it, so
// the directory is the bot's. An unset engine.path is spawn-failed and starts nothing.
func (s *SameAccount) EngineLogin(ctx context.Context, configDir string, stdin io.Reader, stdout, stderr io.Writer) error {
	if s.c.EnginePath == "" {
		return &Error{CodeSpawnFailed, "engine.path is not set"}
	}
	return EngineLogin(ctx, s.c.EnginePath, configDir, stdin, stdout, stderr)
}

// EngineLoginStatus is the package's EngineLoginStatus with the backend's engine path.
func (s *SameAccount) EngineLoginStatus(configDir string) error {
	if s.c.EnginePath == "" {
		return &Error{CodeSpawnFailed, "engine.path is not set"}
	}
	return EngineLoginStatus(s.c.EnginePath, configDir)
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

// The sign-in's refusals before anything starts, shared by `credential login <id>` and `setup
// login` so the two say one thing.
const (
	CodeLoginAccount = "login-account" // the credential's directory is another account's
	CodeNoEngine     = "no-engine"     // engine.path is unset or not a file
)

// loginAccountRoute ends login-account's message. A rewording of the approved credential login
// text "run setup login <id>" (P48's review, 2026-11-28: neither command points at the other;
// either works when run from the account that owns the directory), pending the owner's review.
const loginAccountRoute = "sign it in from that account"

// CheckLogin is the sign-in's guard, run before the engine starts: dir must belong to the
// caller's account by owns (OwnsDir, or a test's stand-in), else login-account, naming the OS
// error when dir cannot be read; enginePath must be a file, else no-engine. Both are a *Error.
func CheckLogin(dir, enginePath string, owns func(string) (bool, error)) error {
	shown := filepath.ToSlash(dir)
	switch owned, err := owns(dir); {
	case err != nil:
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		// Windows' messages end in a full stop, which would sit before the semicolon.
		msg := strings.TrimSuffix(oneLine(err.Error()), ".")
		return &Error{CodeLoginAccount, shown + ": " + msg + "; " + loginAccountRoute}
	case !owned:
		return &Error{CodeLoginAccount, shown + " belongs to another account; " + loginAccountRoute}
	}
	if fi, err := os.Stat(enginePath); enginePath == "" || err != nil || !fi.Mode().IsRegular() {
		e := enginePath
		if e == "" {
			e = "unset"
		}
		return &Error{CodeNoEngine, "engine.path is unset or not a file (" + e + "); run setup engine"}
	}
	return nil
}

// oneLine is s on one line: its line ends as spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(s)), " ")
}

// ExitCodeText is a sign-in's exit code as its failure prints it: decimal, or above 255 in hex,
// the form Windows' NTSTATUS codes are known by (0xC000013A, the console closed or Ctrl-C).
func ExitCodeText(code int) string {
	if code > 255 {
		return "0x" + strings.ToUpper(strconv.FormatUint(uint64(code), 16))
	}
	return strconv.Itoa(code)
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
