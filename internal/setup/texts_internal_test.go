// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHostCommand: the binary's own path, then --root, both with forward slashes (no backslash for
// bash to eat), each quoted when it holds a space. The line runs as written in Git Bash and cmd,
// and in PowerShell unless it opens with a quoted path, which PowerShell runs only after `& `.
func TestHostCommand(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe = filepath.ToSlash(exe)
	q := exe
	if strings.Contains(exe, " ") {
		q = `"` + exe + `"`
	}
	for root, want := range map[string]string{
		"C:/ProgramData/Broodforge/main": q + " --root C:/ProgramData/Broodforge/main",
		"C:/Program Data/bf":             q + ` --root "C:/Program Data/bf"`,
		"":                               q,
	} {
		if got := HostCommand(root); got != want || strings.Contains(got, `\`) {
			t.Errorf("HostCommand(%q) = %q, want %q", root, got, want)
		}
	}
	if got := HostCommand(`C:\ProgramData\Broodforge\main`); strings.Contains(got, `\`) {
		t.Errorf("a backslash root is printed with a backslash: %s", got)
	}
	if got := quoteSpace(`C:\Program Files\bf\broodforge.exe`); got != `"C:\Program Files\bf\broodforge.exe"` {
		t.Errorf("quoteSpace = %s", got)
	}
}

// TestGitCredentialPromptText: the URL when known; without one the prompt says none is known.
func TestGitCredentialPromptText(t *testing.T) {
	if got, want := gitCredentialPrompt("https://example.com/o/r.git"), "Token for pushes to https://example.com/o/r.git (not shown; Enter to add later with setup git-credential):"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := gitCredentialPrompt(""), "Token for pushes (no repository URL yet) (not shown; Enter to add later with setup git-credential):"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestWrap: a paragraph folds at 78 columns at spaces; a command set off by two spaces is never
// broken; a fenced block's lines and blank lines are kept.
func TestWrap(t *testing.T) {
	cmd := "C:/Program Files/Broodforge/bin/broodforge.exe --root C:/ProgramData/Broodforge/main setup git-credential"
	got := wrap("Could not clone x: fatal: repository not found. A private repository over https needs a token: run  " + cmd + "  and then the setup again.")
	for _, l := range strings.Split(got, "\n") {
		if len(l) > width && l != cmd {
			t.Errorf("line longer than %d: %q", width, l)
		}
	}
	if !strings.Contains(got, "\n"+cmd+"\n") {
		t.Errorf("the command is broken or not on its own line:\n%s", got)
	}
	if got := wrap("short\n\nlines"); got != "short\n\nlines" {
		t.Errorf("short lines changed: %q", got)
	}
}

// TestExpandHome: ~, ~/x and ~\x are the home directory; ~user, a ~ inside a path and a path
// without one are as given.
func TestExpandHome(t *testing.T) {
	home := func() (string, error) { return "/h/me", nil }
	for in, want := range map[string]string{"~": "/h/me", "~/bf/root": "/h/me/bf/root", `~\bf\root`: "/h/me/bf/root",
		"~user/x": "~user/x", "a/~/b": "a/~/b", "/srv/x": "/srv/x", "": ""} {
		if got := filepath.ToSlash(expandHome(in, home)); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSSHHost: the host of an SSH address, for S1.repo-ssh; none for a URL of another scheme, a
// folder or a drive letter.
func TestSSHHost(t *testing.T) {
	for in, want := range map[string]string{"git@github.com:o/r.git": "github.com", "ssh://git@example.org:22/o/r.git": "example.org",
		"https://github.com/o/r.git": "", "C:/src/r.git": "", "/srv/r.git": "", "./r": ""} {
		if got := sshHost(in); got != want {
			t.Errorf("sshHost(%q) = %q, want %q", in, got, want)
		}
	}
}
