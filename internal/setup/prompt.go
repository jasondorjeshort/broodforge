// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/control"
)

// prompter asks the owner (decisions/0027-setup-commands.md, `broodforge setup`; the guided run
// of decisions/0027-setup-guided.md): every question has a flag; --yes takes the shown default
// and refuses needs-input-<step> naming the flag where there is none; off a terminal a question
// is refused the same way, so a script never blocks on one. --guided reads the answers from
// stdin though it is no terminal, one per line, a hidden answer read plain; the end of stdin at a
// question is refused needs-input-<step>. Questions go to stderr, so --json's stdout stays one
// object per line. Reading stdin off a terminal without --guided is for the key's pause (a
// line, or its end) and `setup git-credential`'s value only.
type prompter struct {
	ctx     context.Context
	in      *lineReader
	out     io.Writer
	tty     bool // a terminal, or --guided
	yes     bool
	echoOff func() (restore func())
}

// errStopped is a read ended by the run's context: Ctrl-C (S0.stopped).
var errStopped = errors.New("stopped at a prompt")

// CodeStopped is the refusal of a run stopped by Ctrl-C (S0.stopped). not 04: the code.
const CodeStopped = "stopped"

// endOfInput is the end of stdin at a question that has no flag: a hidden answer, an Enter.
func endOfInput(step string) error {
	return control.NewError("needs-input-"+step, "stdin ended at the question")
}

// read is the next answer line: errStopped when the run is stopped, io.EOF when stdin ended
// before any byte of it.
func (p *prompter) read() (string, error) {
	ctx := p.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return p.in.line(ctx)
}

func (p *prompter) print(text string) {
	if p.out != nil {
		fmt.Fprint(p.out, text)
	}
}

func (p *prompter) println(text string) {
	if p.out != nil {
		fmt.Fprintln(p.out, text)
	}
}

// Prompt asks text and returns the answer, its spaces trimmed, def on an empty one: shown as
// `<text> [<def>]:` when def is set (04's `Instance name [main]:`), else as text; flag and step
// name the refusal.
func (p *prompter) Prompt(step, flag, text, def string) (string, error) {
	if p.yes {
		if def != "" {
			return def, nil
		}
		return "", needsInput(step, flag)
	}
	if !p.tty {
		return "", needsInput(step, flag)
	}
	shown := text
	if def != "" {
		shown += " [" + def + "]:"
	}
	p.print(shown + " ")
	line, err := p.read()
	if errors.Is(err, io.EOF) {
		return "", needsInput(step, flag)
	}
	if err != nil {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		if def != "" {
			return def, nil
		}
		return "", needsInput(step, flag)
	}
	return line, nil
}

// Hidden asks text with the terminal's echo off (read plain under --guided off a terminal); off
// a terminal without --guided it answers "". The end of stdin is needs-input-<step>.
func (p *prompter) Hidden(step, text string) (string, error) {
	if !p.tty {
		return "", nil
	}
	p.print(text + " ")
	if p.echoOff != nil {
		if restore := p.echoOff(); restore != nil {
			defer func() {
				restore()
				p.println("")
			}()
		}
	}
	line, err := p.read()
	if errors.Is(err, io.EOF) {
		return "", endOfInput(step)
	}
	return line, err
}

// Pause prints text and waits for a line on stdin, or its end; --yes does not wait.
func (p *prompter) Pause(text string) error {
	if p.yes {
		return nil
	}
	p.println(text)
	_, err := p.read()
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// Enter prints text and waits for one line, a guided wait (S2.create, S3.offline): the end of
// stdin is needs-input-<step>.
func (p *prompter) Enter(step, text string) error {
	p.print(text + " ")
	_, err := p.read()
	if errors.Is(err, io.EOF) {
		return endOfInput(step)
	}
	return err
}

// Confirm asks a yes-or-no question whose default is no; --yes answers yes; off a terminal it
// is refused needs-input-<step>, pass --yes.
func (p *prompter) Confirm(step, text string) (bool, error) {
	if p.yes {
		return true, nil
	}
	if !p.tty {
		return false, needsInput(step, "yes")
	}
	return p.ask(step, "yes", text, false)
}

// YesNo asks a question whose text shows its own [Y/n] or [y/N]: --yes takes def; off a
// terminal it is refused needs-input-<step> naming flag; an empty answer is def.
func (p *prompter) YesNo(step, flag, text string, def bool) (bool, error) {
	if p.yes {
		return def, nil
	}
	if !p.tty {
		return false, needsInput(step, flag)
	}
	return p.ask(step, flag, text, def)
}

// ask reads a yes or no in any case, Enter for def; any other answer gets S0.yesno and the
// same question again; the end of stdin is needs-input-<step>.
func (p *prompter) ask(step, flag, text string, def bool) (bool, error) {
	for {
		p.print(text + " ")
		line, err := p.read()
		if errors.Is(err, io.EOF) {
			return false, needsInput(step, flag)
		}
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		p.println(textYesNo)
	}
}

// Pick asks for a number from 1 to n (04's numbered list, printed by the caller), or r when
// again is set (the list read again: again true, number 0); Enter takes def when def is not 0.
// Any other answer gets S0.number and the same prompt. --yes and a run off a terminal are
// refused needs-input-<step> naming flag.
func (p *prompter) Pick(step, flag, text string, n int, again bool, def int) (int, bool, error) {
	if p.yes || !p.tty {
		return 0, false, needsInput(step, flag)
	}
	for {
		p.print(text + " ")
		line, err := p.read()
		if errors.Is(err, io.EOF) {
			return 0, false, needsInput(step, flag)
		}
		if err != nil {
			return 0, false, err
		}
		s := strings.ToLower(strings.TrimSpace(line))
		switch {
		case s == "" && def != 0:
			return def, false, nil
		case s == "r" && again:
			return 0, true, nil
		}
		if v, err := strconv.Atoi(s); err == nil && v >= 1 && v <= n {
			return v, false, nil
		}
		switch {
		case n == 0:
			p.println(textOnlyR)
		case again:
			p.println(fmt.Sprintf(textNumberR, n))
		default:
			p.println(fmt.Sprintf(textNumber, n))
		}
	}
}

// All reads the rest of stdin, one trailing newline dropped: `setup git-credential`'s value off
// a terminal.
func (p *prompter) All() (string, error) {
	b, err := io.ReadAll(p.in.r)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

// lineReader reads stdin a line at a time, created on first use, so a run that asks nothing
// never touches stdin. A read waits in its own goroutine, so a stopped run is not held by it;
// the next read takes that pending one's line first.
type lineReader struct {
	src     io.Reader
	r       *bufio.Reader
	pending chan lineResult
}

type lineResult struct {
	s   string
	err error
}

func newLineReader(src io.Reader) *lineReader {
	if src == nil {
		src = strings.NewReader("")
	}
	return &lineReader{src: src, r: bufio.NewReader(src)}
}

// line is the next line without its newline; at the end of input the text before it, or
// io.EOF when there is none; errStopped once ctx is done.
func (l *lineReader) line(ctx context.Context) (string, error) {
	if l.pending == nil {
		ch := make(chan lineResult, 1)
		go func() {
			s, err := l.r.ReadString('\n')
			ch <- lineResult{s, err}
		}()
		l.pending = ch
	}
	select {
	case r := <-l.pending:
		l.pending = nil
		s := strings.TrimRight(r.s, "\r\n")
		if r.err != nil && s != "" && errors.Is(r.err, io.EOF) {
			return s, nil
		}
		return s, r.err
	case <-ctx.Done():
		return "", errStopped
	}
}
