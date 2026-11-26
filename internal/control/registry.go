// SPDX-License-Identifier: GPL-3.0-or-later

package control

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Handler serves one command. Args is the request's args object ({} when the request sent
// none). It may call call.Emit any number of times before returning; the returned value is the
// final result (nil means null). An *Error chooses the wire error code; any other error is sent
// as "internal". ctx is cancelled when the client disconnects or the server closes.
type Handler func(ctx context.Context, call *Call) (json.RawMessage, error)

// Call is one request in flight on the server.
type Call struct {
	ID   int64
	Cmd  string
	Args json.RawMessage

	mu    sync.Mutex
	done  bool
	emit  func(json.RawMessage) error
	after []func()
}

// AfterResponse runs f once the call's final line has been written to the client (or failed
// to be): how `stop` answers before the bot closes its own server. f runs on the call's own
// goroutine, which Server.Close waits for, so it must signal, never wait for Close itself.
func (c *Call) AfterResponse(f func()) {
	c.mu.Lock()
	c.after = append(c.after, f)
	c.mu.Unlock()
}

// responded runs the AfterResponse functions, in order.
func (c *Call) responded() {
	c.mu.Lock()
	after := c.after
	c.after = nil
	c.mu.Unlock()
	for _, f := range after {
		f()
	}
}

// ErrCallDone is returned by Emit after the handler has returned.
var ErrCallDone = errors.New("control: emit after the final response")

// Emit sends one {"id":n,"event":{...}} line. event must be one JSON value.
func (c *Call) Emit(event json.RawMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return ErrCallDone
	}
	return c.emit(event)
}

func (c *Call) finish() {
	c.mu.Lock()
	c.done = true
	c.mu.Unlock()
}

// Registry maps "<group>.<command>" to its handler. Every registry holds the built-in
// control.echo; a service adds its commands with Handle, before the server starts or while it
// serves: `serve` listens right after its probe in the starting state (Starting) and registers
// its handlers once it is up, then calls Ready.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
	starting bool
	message  string // the starting answer's message
}

// Starting puts the registry in the starting state: a command with no handler is answered
// with code starting and message, not unknown-command, until Ready.
func (r *Registry) Starting(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starting, r.message = true, OneLine(message)
}

// Ready ends the starting state: a command with no handler is unknown-command again.
func (r *Registry) Ready() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starting, r.message = false, ""
}

// NewRegistry returns a registry holding the built-in commands.
func NewRegistry() *Registry {
	r := &Registry{handlers: map[string]Handler{}}
	r.Handle(CmdEcho, echo)
	return r
}

// Handle registers h for cmd. It panics on a duplicate or an empty name: both are programming
// errors found by the first test that builds the registry.
func (r *Registry) Handle(cmd string, h Handler) {
	if cmd == "" || h == nil {
		panic("control: Handle with an empty command or a nil handler")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.handlers[cmd]; dup {
		panic("control: command registered twice: " + cmd)
	}
	r.handlers[cmd] = h
}

// Commands lists the registered command names, sorted.
func (r *Registry) Commands() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.handlers))
	for n := range r.handlers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// resolve is the dispatch's question: cmd's handler, or the error that answers it instead,
// starting while the registry starts and unknown-command after.
func (r *Registry) resolve(cmd string) (Handler, *Error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if h := r.handlers[cmd]; h != nil {
		return h, nil
	}
	if r.starting {
		return nil, NewError(CodeStarting, r.message)
	}
	return nil, NewError(CodeUnknownCommand, cmd)
}
