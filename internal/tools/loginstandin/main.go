// SPDX-License-Identifier: GPL-3.0-or-later

// Command loginstandin is a stand-in engine for the sign-in's tests and repro scripts
// (08-implementation-plan-credential-login.md, P50), never part of the binary: it answers the
// three engine invocations the sign-in makes, in the directory CLAUDE_CONFIG_DIR names, and
// signs nothing in anywhere.
//
//		go build -o <dir>/ ./internal/tools/loginstandin
//
//	  - `auth login` first writes standin-env.txt there, the names of its environment variables
//	    one per line and never a value; then prints `Open https://example.invalid/authorize?...`
//	    on stdout and reads one line of stdin: `good-code` writes standin-login.json and exits 0,
//	    `hang` sleeps until killed, anything else prints `Invalid code` and exits 1. A file
//	    standin-no-link in the directory makes it print nothing and sleep until killed; a file
//	    standin-no-marker makes `good-code` exit 0 without writing standin-login.json (an engine
//	    that exits 0 without a sign-in).
//	  - `auth status` exits 0 when standin-login.json is there, else 1, and prints nothing.
//	  - `--version` prints `0.0.0 (stand-in)`.
//
// Anything else exits 2 with a line on stderr.
package main

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The files the stand-in reads and writes in CLAUDE_CONFIG_DIR.
const (
	envFile      = "standin-env.txt"
	loginFile    = "standin-login.json"
	noLinkFile   = "standin-no-link"
	noMarkerFile = "standin-no-marker"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	switch strings.Join(args, " ") {
	case "--version":
		fmt.Println("0.0.0 (stand-in)")
		return 0
	case "auth login":
		return login()
	case "auth status":
		if exists(filepath.Join(configDir(), loginFile)) {
			return 0
		}
		return 1
	}
	fmt.Fprintf(os.Stderr, "loginstandin: unknown invocation %q\n", args)
	return 2
}

func configDir() string { return os.Getenv("CLAUDE_CONFIG_DIR") }

func login() int {
	dir := configDir()
	if dir == "" {
		fmt.Fprintln(os.Stderr, "loginstandin: CLAUDE_CONFIG_DIR is not set")
		return 2
	}
	var names []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "" {
			names = append(names, name)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, envFile), []byte(strings.Join(names, "\n")+"\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "loginstandin:", err)
		return 2
	}
	if exists(filepath.Join(dir, noLinkFile)) {
		sleepForever()
	}
	fmt.Println("Open https://example.invalid/authorize?code_challenge=" + letters(64) + "&state=" + letters(32))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.TrimRight(line, "\r\n") {
	case "good-code":
		if exists(filepath.Join(dir, noMarkerFile)) {
			return 0
		}
		if err := os.WriteFile(filepath.Join(dir, loginFile), []byte(`{"standin":true}`+"\n"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "loginstandin:", err)
			return 2
		}
		return 0
	case "hang":
		sleepForever()
	}
	fmt.Println("Invalid code")
	return 1
}

// letters is n random ASCII letters, the shape of the engine's link parameters.
func letters(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// sleepForever waits to be killed; a bare select{} would be a deadlock panic.
func sleepForever() {
	for {
		time.Sleep(time.Hour)
	}
}
