// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/control"
)

// logName is setup's own log under the root's data/ (decisions/0027-setup-guided.md, The guided
// run): every run that writes appends each record after a UTC time, and its refusal as
// `<time>  error  <code>  <message>`. serve never writes it.
const logName = "setup.log"

// logPath is root's setup log.
func logPath(root string) string { return filepath.ToSlash(filepath.Join(root, "data", logName)) }

// runLog is one run's setup log. Lines come before the file is opened (open is called once the
// control address is held) and are kept in memory until then; a run that never opens it, one
// refused at the bind or a --check, logs nothing. A line never holds a secret: the key record is
// logged without the key, and no record carries a token.
type runLog struct {
	clock Clock
	held  []string
	f     *os.File
}

// record logs one line as stdout prints it.
func (l *runLog) record(text string) {
	if l == nil {
		return
	}
	// One line per record, its double-space columns kept.
	text = strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimRight(text, "\r\n"))
	line := l.clock.Now().UTC().Format(time.RFC3339) + "  " + text + "\n"
	if l.f == nil {
		l.held = append(l.held, line)
		return
	}
	_, _ = l.f.WriteString(line)
}

// refusal logs the run's refusal; nil logs nothing.
func (l *runLog) refusal(err error) {
	if l == nil || err == nil {
		return
	}
	var ce *control.Error
	if !asControl(err, &ce) {
		ce = control.NewError(control.CodeInternal, err.Error())
	}
	l.record("error  " + ce.Code + "  " + ce.Message)
}

// open starts writing at <root>/data/setup.log, appending, the held lines first.
func (l *runLog) open(root string) error {
	if l.f != nil {
		return nil
	}
	path := filepath.FromSlash(logPath(root))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	l.f = f
	for _, s := range l.held {
		_, _ = f.WriteString(s)
	}
	l.held = nil
	return nil
}

// close closes the file and forgets what was never written.
func (l *runLog) close() {
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
	l.held = nil
}
