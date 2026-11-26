// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/spawn"
)

// A git that can ask nothing (ADR 0027, Amendments 2026-11-25 (h); 05-debug-interface-git.md,
// Drive): the bot runs detached, where a question would hang, so every push, fetch and clone the
// bot or setup runs is made alike. The account's credential helpers are cleared on the command
// line (`-c credential.helper=`, at each call), the askpass helper answers only from the bot's
// own credential, git's terminal prompt is off (run), and ssh runs in batch mode with strict host
// key checking, so an unknown host is refused and no host key is recorded. What passes at the
// owner's terminal therefore passes for the detached bot.

// CodePushCheck is setup's dry-run push refused (decisions/0027-setup-guided.md, The push check).
const CodePushCheck = "push-check"

// sshOptions are inserted into an ssh client's command line right after its program, ahead of
// the client's own arguments, since ssh takes the first value it obtains for an option: no
// question asked (BatchMode), an
// unknown host refused and no key recorded whatever the account's ssh configuration says
// (StrictHostKeyChecking=yes, where `accept-new` would record one), and no key rotation written
// to known_hosts (UpdateHostKeys=no).
const sshOptions = "-o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no"

// NoPromptEnv is the environment of a git that can ask nothing, beside what run sets
// (GIT_TERMINAL_PROMPT=0): PushEnv's askpass and credential and, when the ssh client git would run
// is ssh itself, GIT_SSH_COMMAND set to that client with sshOptions inserted right after its
// program, ahead of its own arguments (ssh keeps the first value of an option). The client is found
// in git's own order: the environment's GIT_SSH_COMMAND, else core.sshCommand, else GIT_SSH, else
// ssh; it is ssh itself when its program's last path part is ssh or ssh.exe (git's rule). Another
// client (plink, TortoisePlink, a wrapper) takes other options and is left as it is (SSHWarning).
// dir is the repository the command runs in, whose configuration git reads; "" is a clone, for
// which core.sshCommand is read at global, then system, scope only, never from whatever
// repository the working directory is in.
func NoPromptEnv(ctx context.Context, dir, askpass string, token []byte) []spawn.Var {
	vars := PushEnv(askpass, token)
	if c := sshClient(ctx, dir); c.ssh {
		cmd := c.command[:c.end] + " " + sshOptions + c.command[c.end:]
		vars = append(vars, spawn.Var{Name: "GIT_SSH_COMMAND", Value: cmd})
	}
	return vars
}

// SSHWarning is the line a caller prints when remote is an ssh address whose client is not ssh
// itself, so batch mode cannot be asked of it: such a client may ask, and a detached bot cannot
// answer. "" for any other remote or client. dir is as NoPromptEnv's.
func SSHWarning(ctx context.Context, dir, remote string) string {
	if _, ok := SSHHost(remote); !ok {
		return ""
	}
	c := sshClient(ctx, dir)
	if c.ssh {
		return ""
	}
	// The program alone: the client's arguments may carry a password (plink -pw, sshpass -p).
	return c.source + " is " + c.program + ", not ssh: it is left as it is and may ask, which a detached bot cannot answer"
}

// sshChoice is the ssh client git would run and where it came from.
type sshChoice struct {
	command string // a command line, passed to git's shell as it stands
	end     int    // where the program word ends in command, its quotes included
	program string // the program, quotes removed; never its arguments
	source  string // GIT_SSH_COMMAND, core.sshCommand, GIT_SSH or ssh
	ssh     bool   // its program is ssh itself
}

// commandChoice is the choice of a command line from source.
func commandChoice(cmd, source string) sshChoice {
	program, end := firstWord(cmd)
	return sshChoice{command: cmd, end: end, program: program, source: source, ssh: isSSH(program)}
}

func sshClient(ctx context.Context, dir string) sshChoice {
	if v := strings.TrimSpace(os.Getenv("GIT_SSH_COMMAND")); v != "" {
		return commandChoice(v, "GIT_SSH_COMMAND")
	}
	if v := sshCommandConfig(ctx, dir); v != "" {
		return commandChoice(v, "core.sshCommand")
	}
	if v := strings.TrimSpace(os.Getenv("GIT_SSH")); v != "" {
		// GIT_SSH names a program, not a command line: quoted for git's shell, it can carry the
		// options, and a Windows path keeps its backslashes.
		q := shellQuote(v)
		return sshChoice{command: q, end: len(q), program: v, source: "GIT_SSH", ssh: isSSH(v)}
	}
	return sshChoice{command: "ssh", end: len("ssh"), program: "ssh", source: "ssh", ssh: true}
}

// sshCommandConfig is core.sshCommand as git would read it for a command in dir: `git -C dir
// config --get` for a repository, and for a clone (dir "") the global file, then the system file.
// "" when unset or unreadable.
func sshCommandConfig(ctx context.Context, dir string) string {
	scopes := [][]string{{"-C", dir, "config", "--get", "core.sshCommand"}}
	if dir == "" {
		scopes = [][]string{{"config", "--global", "--get", "core.sshCommand"}, {"config", "--system", "--get", "core.sshCommand"}}
	}
	for _, args := range scopes {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = spawn.Environment(os.Environ(), []spawn.Var{{Name: "GIT_TERMINAL_PROMPT", Value: "0"}})
		cmd.WaitDelay = waitDelay
		if out, err := cmd.Output(); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return ""
}

// shellQuote is s in single quotes for a POSIX shell, an inner one written '\”.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// firstWord is a command line's first word as git splits it (split_cmdline): single and double
// quotes removed, a backslash outside single quotes taking the next character as it is. end is
// the byte offset where the word ends in cmd, its closing quote included.
func firstWord(cmd string) (word string, end int) {
	var b strings.Builder
	started := false
	var quote byte
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case quote == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			if started {
				return b.String(), i
			}
		case quote == 0 && (c == '"' || c == '\''):
			quote, started = c, true
		case quote != 0 && c == quote:
			quote = 0
		case c == '\\' && quote != '\'':
			if i+1 < len(cmd) {
				i++
				b.WriteByte(cmd[i])
			}
			started = true
		default:
			b.WriteByte(c)
			started = true
		}
	}
	return b.String(), len(cmd)
}

// isSSH: a program whose last path part is ssh or ssh.exe, in any case (git's rule).
func isSSH(program string) bool {
	base := program
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.ToLower(base)
	return base == "ssh" || base == "ssh.exe"
}

// SSHHost is the host of an ssh address: `ssh://[user@]host[:port]/path` (or git's `git+ssh://`
// and `ssh+git://`), or scp-like `[user@]host:path` with no slash before the colon; false for any
// other address (a folder, a Windows drive, http, file, a `<transport>::<address>` remote helper).
func SSHHost(addr string) (string, bool) {
	addr = strings.TrimSpace(addr)
	if remoteHelper(addr) {
		return "", false
	}
	for _, scheme := range []string{"ssh://", "git+ssh://", "ssh+git://"} {
		if rest, ok := strings.CutPrefix(addr, scheme); ok {
			hostport, _, _ := strings.Cut(rest, "/")
			if i := strings.LastIndex(hostport, "@"); i >= 0 {
				hostport = hostport[i+1:]
			}
			host := hostOf(hostport)
			return host, host != ""
		}
	}
	if strings.Contains(addr, "://") {
		return "", false
	}
	before, _, found := cutHost(addr)
	if !found || len(before) <= 1 || strings.ContainsAny(before, `/\`) {
		return "", false // a folder, a Windows drive letter
	}
	if i := strings.LastIndex(before, "@"); i >= 0 {
		before = before[i+1:]
	}
	before = strings.TrimSuffix(strings.TrimPrefix(before, "["), "]")
	return before, before != ""
}

// remoteHelper reports git's `<transport>::<address>` form (ext::, fd::, a remote helper's): a
// leading run of letters, digits, `+`, `-` and `.` followed by `::`, as git's transport reads it.
func remoteHelper(addr string) bool {
	i := 0
	for i < len(addr) {
		c := addr[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			break
		}
		i++
	}
	return i > 0 && strings.HasPrefix(addr[i:], "::")
}

// cutHost splits an scp-like address at the colon after its host, a bracketed host's colons
// kept: `[::1]:path` is `[::1]` and `path`.
func cutHost(addr string) (before, after string, found bool) {
	if i := strings.Index(addr, "]:"); i >= 0 && strings.Contains(addr[:i], "[") && !strings.ContainsAny(addr[:i], `/\`) {
		return addr[:i+1], addr[i+2:], true
	}
	return strings.Cut(addr, ":")
}

// hostOf is the host of `host[:port]` or `[v6]:port`.
func hostOf(hostport string) string {
	if strings.HasPrefix(hostport, "[") {
		if end := strings.Index(hostport, "]"); end > 0 {
			return hostport[1:end]
		}
		return ""
	}
	host, _, _ := strings.Cut(hostport, ":")
	return host
}

// PushCheck is setup's push check (decisions/0027-setup-guided.md, The push check): the handoff's
// push line with --dry-run, ref of the canonical to refs/heads/<branch> on remote, the account's
// credential helpers cleared, the environment NoPromptEnv's with token (none when empty) for the
// askpass helper. It writes nothing at the remote; a refusal is CodePushCheck with git's line.
func PushCheck(ctx context.Context, canonical, remote, ref, branch, askpass string, token []byte) error {
	_, err := run(ctx, CodePushCheck, canonical, NoPromptEnv(ctx, canonical, askpass, token),
		"-c", "credential.helper=", "push", "--dry-run", "--quiet", remote, ref+":refs/heads/"+branch)
	return err
}
