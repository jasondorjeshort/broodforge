// SPDX-License-Identifier: GPL-3.0-or-later

package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/git"
	"github.com/jasondorjeshort/broodforge/internal/git/gittest"
)

// TestPracticeCreate: setup's practice repository (decisions/0027-setup-guided.md, The practice
// repository) is a bare repository with one commit on main by Broodforge setup, unsigned, and a
// clone of it with origin kept, whatever the account's configuration says: a global hooksPath
// whose every hook fails, signing on with a signer that does not exist, another default branch.
// A second call over the made paths is refused and leaves them.
func TestPracticeCreate(t *testing.T) {
	global := isolate(t)
	hooks := t.TempDir()
	for _, h := range []string{"pre-commit", "commit-msg", "post-commit", "pre-push", "post-checkout", "reference-transaction"} {
		if err := os.WriteFile(filepath.Join(hooks, h), []byte("#!/bin/sh\necho \"hook "+h+" ran\" >&2\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	conf := "[core]\n\thooksPath = " + filepath.ToSlash(hooks) + "\n[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = " +
		filepath.ToSlash(filepath.Join(hooks, "no-such-signer")) + "\n[init]\n\tdefaultBranch = trunk\n"
	if err := os.WriteFile(global, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bare := filepath.Join(dir, "projects", "practice.git")
	canonical := filepath.Join(dir, "projects", "practice")
	branch, err := git.CreatePractice(context.Background(), bare, canonical)
	if err != nil {
		t.Fatalf("CreatePractice: %v", err)
	}
	if branch != "main" {
		t.Errorf("branch %q, want main", branch)
	}
	g := func(d string, args ...string) string { return strings.TrimSpace(gittest.Git(t, d, args...)) }
	if n := g(bare, "rev-list", "--count", "refs/heads/main"); n != "1" {
		t.Errorf("the bare repository's main has %s commits, want 1", n)
	}
	if who := g(bare, "log", "-1", "--format=%an <%ae>|%cn <%ce>|%G?", "refs/heads/main"); who != "Broodforge setup <setup@example.com>|Broodforge setup <setup@example.com>|N" {
		t.Errorf("author|committer|signature %q", who)
	}
	if files := g(bare, "ls-tree", "--name-only", "refs/heads/main"); files != "README" {
		t.Errorf("the commit holds %q, want README", files)
	}
	if head := g(bare, "symbolic-ref", "HEAD"); head != "refs/heads/main" {
		t.Errorf("the bare repository's HEAD %q", head)
	}
	url, err := git.OriginURL(context.Background(), canonical, "origin")
	if err != nil || filepath.Clean(url) != filepath.Clean(bare) {
		t.Errorf("the canonical's origin %q (%v), want %s", url, err, bare)
	}
	if head, err := git.HeadBranch(context.Background(), canonical); err != nil || head != "main" {
		t.Errorf("the canonical's HEAD %q (%v)", head, err)
	}
	if up := g(canonical, "rev-parse", "--abbrev-ref", "main@{upstream}"); up != "origin/main" {
		t.Errorf("main's upstream %q", up)
	}
	if a, b := g(canonical, "rev-parse", "main"), g(bare, "rev-parse", "main"); a != b {
		t.Errorf("the canonical's main %s, the bare's %s", a, b)
	}
	if _, err := os.Stat(filepath.Join(canonical, "README")); err != nil {
		t.Errorf("no README in the checkout: %v", err)
	}

	// Made already: refused, nothing removed.
	if _, err := git.CreatePractice(context.Background(), bare, filepath.Join(dir, "projects", "other")); err == nil {
		t.Error("CreatePractice over a present bare repository succeeded")
	}
	if _, err := os.Stat(filepath.Join(canonical, "README")); err != nil {
		t.Errorf("the refusal removed the checkout: %v", err)
	}
	if _, err := os.Stat(bare); err != nil {
		t.Errorf("the refusal removed the bare repository: %v", err)
	}
}

// TestPracticeCreateCRLFAccount: an account with core.autocrlf and core.safecrlf on does not fail
// the practice commit.
func TestPracticeCreateCRLFAccount(t *testing.T) {
	global := isolate(t)
	if err := os.WriteFile(global, []byte("[core]\n\tautocrlf = true\n\tsafecrlf = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := git.CreatePractice(context.Background(), filepath.Join(dir, "p.git"), filepath.Join(dir, "p")); err != nil {
		t.Fatalf("CreatePractice: %v", err)
	}
}

// TestPracticeCreateKeepsALink: a dangling junction at the canonical's path is there, not absent:
// CreatePractice refuses and leaves it. Windows only in effect: it skips without mklink.
func TestPracticeCreateKeepsALink(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	canonical := filepath.Join(dir, "p")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", canonical, filepath.Join(dir, "missing")).CombinedOutput(); err != nil {
		t.Skipf("no junction: %v %s", err, out)
	}
	if _, err := git.CreatePractice(context.Background(), filepath.Join(dir, "p.git"), canonical); err == nil {
		t.Error("succeeded over a dangling link")
	}
	if _, err := os.Lstat(canonical); err != nil {
		t.Errorf("removed the link that was there: %v", err)
	}
}
