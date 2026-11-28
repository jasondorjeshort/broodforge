// SPDX-License-Identifier: GPL-3.0-or-later

package spawn

import (
	"os"
	"os/exec"
)

// Detached is a process StartDetached started: its id, and Exited, which a goroutine waiting on
// the process feeds once with how it ended (nil for exit 0, else *exec.ExitError or the wait's
// error). Nobody need read it; it is buffered.
type Detached struct {
	Pid    int
	Exited <-chan error
	// InStartersJob is set on Windows when the starter's job refused the breakaway, so the
	// process stays in that job: a terminal that closes its job with the window ends it too.
	InStartersJob bool
	// Kill ends the process (os.Process.Kill); its exit then arrives on Exited. setup's start
	// calls it when the bot did not answer in time.
	Kill func() error
}

// StartDetached starts path with args as a process that outlives its starter
// (decisions/0027-setup-guided.md, The start): stdin the null device, stdout and stderr
// appended to logPath (made 0600 when missing), the environment inherited. The host halves are
// startDetached's (process_unix.go, process_windows.go): a session of its own on Unix; on
// Windows no window and a new process group, out of the starter's job when the job allows it,
// never DETACHED_PROCESS, under which every plain child of the bot (git, a hook's shell) would
// open a console window of its own.
func StartDetached(path string, args []string, logPath string) (*Detached, error) {
	log, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return nil, &Error{CodeSpawnFailed, err.Error()}
	}
	defer log.Close() // the child holds its own handle
	null, err := os.Open(os.DevNull)
	if err != nil {
		return nil, &Error{CodeSpawnFailed, err.Error()}
	}
	defer null.Close()
	cmd, inJob, err := startDetached(func() *exec.Cmd {
		c := exec.Command(path, args...)
		c.Stdin, c.Stdout, c.Stderr = null, log, log
		return c
	})
	if err != nil {
		return nil, &Error{CodeSpawnFailed, err.Error()}
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return &Detached{Pid: cmd.Process.Pid, Exited: exited, InStartersJob: inJob, Kill: cmd.Process.Kill}, nil
}
