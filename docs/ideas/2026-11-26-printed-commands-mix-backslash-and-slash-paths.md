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

## Open

- The quoting rule for a path with a space that works in all three shells.
- Repro: run `setup` on a fresh root in Git Bash and paste its closing line.
