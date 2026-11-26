// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/git"
	"github.com/jasondorjeshort/broodforge/internal/session"
)

// TestOpenDiscordOrder: startBot's steps 9 and 10 (ADR 0026), then the handlers' registration:
// live, the coalescer starts only after the gateway has opened (and swept), and nothing starts
// or registers when the open fails; a dry run starts the coalescer at once. The handlers come
// after the coalescer either way.
func TestOpenDiscordOrder(t *testing.T) {
	var steps []string
	open := func(context.Context) error { steps = append(steps, "open"); return nil }
	run := func() { steps = append(steps, "run") }
	register := func() { steps = append(steps, "register") }
	if err := openDiscord(open, run, register); err != nil || strings.Join(steps, ",") != "open,run,register" {
		t.Errorf("live: %v %v", steps, err)
	}
	steps = nil
	failed := func(context.Context) error { steps = append(steps, "open"); return errors.New("no gateway") }
	if err := openDiscord(failed, run, register); err == nil || strings.Join(steps, ",") != "open" {
		t.Errorf("a failed open: %v %v", steps, err)
	}
	steps = nil
	if err := openDiscord(nil, run, register); err != nil || strings.Join(steps, ",") != "run,register" {
		t.Errorf("dry run: %v %v", steps, err)
	}
}

// inProcessScratch makes a scratch root in process, under a temporary directory of the test's
// own, with no BROODFORGE_* variable in the environment (the test may run inside a session).
func inProcessScratch(t *testing.T) (root, addr string) {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(strings.ToUpper(name), "BROODFORGE_") {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
	tmp := t.TempDir()
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, tmp)
	}
	sc, err := createScratch("")
	if err != nil {
		t.Fatal(err)
	}
	if addr, err = control.Address(sc.Root, sc.InstanceName); err != nil {
		t.Fatal(err)
	}
	return sc.Root, addr
}

// listing is every file under root's data/ and credentials/ with its size and time, and every
// directory there by name.
func listing(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	for _, dir := range []string{"data", "credentials"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if d.IsDir() {
				// A directory by name alone: NTFS updates a directory's time lazily.
				lines = append(lines, filepath.ToSlash(rel)+"/")
				return nil
			}
			lines = append(lines, fmt.Sprintf("%s %d %d", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestServeOrderWhileStarting: serve holds its address from the probe on (ADR 0027, amendment
// of 2026-11-25, (f)). With the gateway's open held: a second serve on the root is refused
// start-control and has written nothing, setup's bind is running, control echo answers, status
// and stop are starting; once open, one stop ends the bot.
func TestServeOrderWhileStarting(t *testing.T) {
	root, addr := inProcessScratch(t)
	opened, release := make(chan struct{}), make(chan struct{})
	testOpen = func(ctx context.Context) error {
		close(opened)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var serveOut, serveErr strings.Builder // read only after the exit
	exit := make(chan int, 1)
	go func() {
		exit <- Run([]string{"--root", root, "serve"}, strings.NewReader(""), &serveOut, &serveErr)
	}()
	released := false
	defer func() {
		if !released {
			close(release)
		}
		select {
		case <-exit:
		case <-time.After(60 * time.Second):
			t.Error("serve did not exit")
		}
		testOpen = nil
	}()
	select {
	case <-opened:
	case code := <-exit:
		exit <- code
		t.Fatalf("serve exited %d before the open: %q", code, serveErr.String())
	case <-time.After(60 * time.Second):
		t.Fatal("serve did not reach the open")
	}

	before := listing(t, root)
	code, _, stderr := run(t, "--root", root, "serve")
	if code != ExitFailure || !strings.HasPrefix(stderr, "error: start-control: another bot owns "+addr) {
		t.Errorf("a second serve: exit %d %q", code, stderr)
	}
	if after := listing(t, root); after != before {
		t.Errorf("the second serve wrote:\nbefore\n%s\nafter\n%s", before, after)
	}
	code, _, stderr = run(t, "--root", root, "setup", "--discord", "dry-run", "--yes")
	if code != ExitFailure || !strings.HasPrefix(stderr, "error: running: a bot answers at "+addr) {
		t.Errorf("setup beside a starting bot: exit %d %q", code, stderr)
	}
	if after := listing(t, root); after != before {
		t.Errorf("the setup wrote:\nbefore\n%s\nafter\n%s", before, after)
	}
	if code, _, stderr := run(t, "--root", root, "control", "echo"); code != ExitOK {
		t.Errorf("control echo while starting: exit %d %q", code, stderr)
	}
	starting := "error: starting: the bot at " + addr + " is still starting\n"
	check(t, []string{"--root", root, "status"}, ExitFailure, "", starting)
	check(t, []string{"--root", root, "status", "--expect", "starting"}, ExitOK, "", "")
	check(t, []string{"--root", root, "stop"}, ExitFailure, "", starting)

	close(release)
	released = true
	if code, stdout, stderr := run(t, "--root", root, "status", "--wait", "30", "--expect", "ok"); code != ExitOK {
		t.Fatalf("status once open: exit %d %q %q", code, stdout, stderr)
	}
	check(t, []string{"--root", root, "stop"}, ExitOK, "stopped  0\n", "")
	select {
	case code := <-exit:
		exit <- code
		if code != ExitOK || !strings.HasPrefix(serveOut.String(), "serving  ") {
			t.Errorf("serve exited %d, printed %q %q", code, serveOut.String(), serveErr.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not exit after stop")
	}
	check(t, []string{"--root", root, "status"}, ExitFailure, "", "error: not-running: no bot at "+addr+"\n")
}

// TestServeOrderStopSlot: a stop served before the main loop reaches its select waits in
// stopReq's one slot (never "the bot is stopping already"); a second stop is shutting-down.
func TestServeOrderStopSlot(t *testing.T) {
	b := &bot{stopReq: make(chan stopRequest, 1)}
	done := make(chan error, 1)
	go func() {
		_, err := b.stop(context.Background(), &control.Call{Args: []byte(`{}`)})
		done <- err
	}()
	var req stopRequest
	select {
	case req = <-b.stopReq:
	case err := <-done:
		t.Fatalf("the first stop returned %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the stop did not wait in stopReq")
	}
	_, err := b.stop(context.Background(), &control.Call{Args: []byte(`{}`)})
	var ce *control.Error
	if !errors.As(err, &ce) || ce.Code != session.CodeShuttingDown {
		t.Errorf("a second stop: %v", err)
	}
	req.outcome <- stopOutcome{}
	if err := <-done; err != nil {
		t.Errorf("the first stop: %v", err)
	}
}

// TestEndLine: session end's line keeps a handoff's count and prints an escape's unknown count
// as null, `-` on the text line.
func TestEndLine(t *testing.T) {
	for _, c := range []struct {
		out  git.Outcome
		want string
	}{
		{git.Outcome{Outcome: git.OutcomeNone, Mode: git.ModePush, Remote: "origin", Commits: 0, Removed: true},
			`{"outcome":"none","mode":"push","remote":"origin","commits":0,"url":null,"request":null,"removed":true}`},
		{git.Outcome{Outcome: session.OutcomeTreeMissing, Mode: git.ModePush, Remote: "origin", Commits: session.CommitsUnknown},
			`{"outcome":"tree-missing","mode":"push","remote":"origin","commits":null,"url":null,"request":null,"removed":false}`},
	} {
		raw, err := encodeWorktree(endLineOf(c.out))
		if err != nil || string(raw) != c.want {
			t.Errorf("end line\n got %s %v\nwant %s", raw, err, c.want)
		}
		plain, _ := encodeWorktree(c.out)
		var a, b map[string]json.RawMessage
		_ = json.Unmarshal(raw, &a)
		_ = json.Unmarshal(plain, &b)
		if len(a) != len(b) {
			t.Errorf("the end line's keys %v differ from git.Outcome's %v", a, b)
		}
	}
	if got := strings.Join(textFields(mustEnd(t, session.OutcomeTreeMissing), sessionEnd.Columns), "  "); got != "tree-missing  origin  -  -  -  -" {
		t.Errorf("text line: %s", got)
	}
}

func mustEnd(t *testing.T, outcome string) json.RawMessage {
	t.Helper()
	raw, err := encodeWorktree(endLineOf(git.Outcome{Outcome: outcome, Mode: git.ModePush, Remote: "origin", Commits: session.CommitsUnknown}))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
