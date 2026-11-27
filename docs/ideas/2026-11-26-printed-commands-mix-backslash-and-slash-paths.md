---
date: 2026-11-26
kind: bug
---

# Printed commands mix backslash and forward-slash paths and fail in Git Bash

Seen by the owner on the PC, 2026-11-26. `setup`'s closing `next` line prints the binary as
`C:\Users\...\bin\broodforge.exe` beside a `--root C:/...` path; pasted into Git Bash the unquoted backslashes are
eaten and the command fails. The command `/credential add` prints in Discord has the same backslash form, and
running it prints paths in the forward-slash form.

Every command Broodforge prints for a person to paste (setup's records and texts, the bot's Discord replies)
should use one form that every shell on the host runs: forward slashes on Windows (`C:/Users/.../broodforge.exe`)
run as written in Git Bash, PowerShell and cmd, with quoting for a path that has a space. Anchors:
`internal/setup/steps.go` (`next`), the `/credential add` reply in `internal/discord/`, and wherever the binary's
path is formatted (`os.Executable`).

The login command `/credential add` prints is bash-only too: `CLAUDE_CONFIG_DIR=<dir> <claude> auth login` is
"not recognized" in PowerShell, which needs `$env:CLAUDE_CONFIG_DIR = '<dir>'; & '<claude>' auth login`. The
reply could give both forms, or the bot could offer a `broodforge credential login <id>` that sets the variable
itself and works in any shell.

The owner, 2026-11-26: requiring one shell on Windows, PowerShell or Git Bash, is acceptable (PowerShell would
mean printing a Windows-only form), but working smoothly in both is best. The smooth route: forward-slash paths,
and no environment prefix in any printed command (a Broodforge subcommand sets the variable itself). If one shell
must be required, Git Bash: the engine on Windows needs it installed anyway, and its syntax is Linux's.

## Setup's half: done (P45, 2026-11-27)

`setup.HostCommand` (`internal/setup/steps.go`), the prefix of every host command setup prints and of the
bot's Discord replies, now gives the binary and `--root` with forward slashes (`TestHostCommand`; P49's
plan takes it as a precondition).

The quoting rule, settled: a path is double-quoted only when it holds a space. No one form opens with a
quoted path and runs in all three shells: Git Bash and cmd run `"C:/Program Files/x.exe" args` as written,
while PowerShell reads a line that opens with a quoted string as a string and needs `& ` before it, which
bash and cmd refuse. So a command printed on a line of its own whose program path is quoted is followed by
04's `S11.space` ("In PowerShell, type & and a space before that line."), as the boot start's texts already
do; a command inside a sentence (a record, `S1.repo-clone`) is printed with the same quoting and no hint. The
default root under `%ProgramData%` holds no space; a home folder can (a user name with a space in it), and a
binary under `C:/Program Files/` does, and then the quotes and the PowerShell note apply.

Beside this half, the same pass made setup refuse a root or key file inside a git working tree (the deleted
tilde idea's second part). That check walks the path as written and again with its links resolved, and counts
the root as inside when either walk meets a `.git`. So a root reached through a junction that sits in a checkout
but points outside it is refused: the folder shows inside the checkout to everyone working there and to tools
that follow links, and the cost of erring that way is only naming another folder.

## Open: the bot's half

- The `/credential add` reply in `internal/discord/`: its login command keeps the bash-only
  `CLAUDE_CONFIG_DIR=<dir> <claude> auth login` prefix, "not recognized" in PowerShell. Give both forms, or a
  `broodforge credential login <id>` that sets the variable itself (the owner's smooth route above).
- Repro: `/credential add` on a dev-live root, paste the reply's command into PowerShell and Git Bash.
