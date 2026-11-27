# Implementation plan: the boot start of a same-account root (ADR 0027, amended 2026-11-27)

This file continues `08-implementation-plan.md` under the same conventions (the pass format, the size words,
the standing rules, `[no-check: ...]`), `08-implementation-plan-setup.md`'s standing rules for
`internal/setup/` and `08-implementation-plan-setup-guided.md`'s for its passes, whose P47 this follows. It
holds one pass, P49. The pass reads ADR 0027's amendment of 2026-11-27 and `decisions/0027-setup-boot.md` (the
companion below, all of it) before its Implements line, then `scripts/dev-task.ps1`, the behaviour moved into
Go, whose comments say why each setting stands, and `docs/reference/go-on-windows.md`. The texts are
`04-ux-setup-start-and-sign-in.md`'s, Step 11 (04 below), every one `approved 2026-11-27`.

Nothing waits on the owner. ADR 0027's amendment of 2026-11-27, (a): he accepted ADR 0022's Windows gap for
a live bot the computer starts by itself, under his own account, until P23's separate account closes it
(2026-11-27); owner step 1 does not wait.

Precondition, checked by the brief. `HostCommand` (`internal/setup/steps.go`) prints the binary in forward
slashes with no environment prefix, which P45's second half does when it folds in the idea of 2026-11-26 on
printed commands; every command 04 prints here goes through it. If it still prints backslashes, that fix is
made first, in this pass.

## P49. The boot start (large; owner sees the texts; owner steps)

Implements: ADR 0027 (Amendments, 2026-11-27); the companion (all); 04 (Step 11: the question and `S11.*`).
Reference: none on the branch; the script is the reference.

Decided here, each argued in the companion; (2), (4) and the loop's engine lift carry the owner's word of
2026-11-27. (1) The loop is in the binary, `serve --restart`, not a script the task calls: an installed bot
has no checkout and Linux no PowerShell, cron needs the restarts, and under systemd only the loop knows to
leave a setup or a bot that answers alone. (2) `boot` runs between `check` and `start` and shares Step 11's
title with it, so `start` starts the bot through the new task (one bot, restarted from its first minute,
never a detached one beside it) and no step is renumbered. (3) It is not built before P47: `start`,
`Env.ServiceInstalled`, `Env.ServiceStart`, the task read and `spawn.StartDetached` are P47's, and without
`start` a run would end with a task registered, nothing running and a closing text that says the bot is
running. Nothing is lost by waiting: a root that has `dev-task.ps1`'s task keeps it until owner step 1. (4)
`setup boot` is a two-word command with `--status`, `--remove`, `--print` and `--register`; the run's step
has `--boot yes|no`, default no, so `--yes` never registers anything, and it is asked again in each guided
run while none is registered. (5) Setup raises the prompt itself with `ShellExecuteExW` and `runas` on this
binary's own `setup boot --register`, on a terminal only; that same command is the printed fallback, and the
elevated half trusts nothing in the file it is handed. (6) Linux gets a user unit with linger, never a
system unit, and nothing but `loginctl enable-linger` needs sudo; cron is the fallback. (7) The task runs a
copy outside any checkout, so a new build needs no administrator. P23, P26 and the W6 spike are not needed:
no account is made, no password handled, no cmdlet run.

Files: `internal/cli/serveloop.go` and `serveloop_test.go` [no-check: written by this pass] (the loop as the
companion's table gives it, over an injectable clock, probe, child start and engine lift; the child by
`os/exec`, no host branching; the log's length noted before each start and only that child's bytes read);
`internal/cli/serve.go` (`--restart`, `--restart-delay`; the `engine.version` refusal's message prefix as a
constant the loop matches); `internal/setup/boot.go` and `boot_test.go` [no-check: written by this pass]
(`Env.Boot`, the struct of host functions; the step's rows and the command's four forms; the task
definition, the unit and the crontab edit as functions of instance, root, binary, account and `PATH` that
touch no host; the copy with its rename-aside and the missing `share/`; `--register`'s four checks; the
records, the `--status` lines and their `--json` object; the refused characters and accounts);
`internal/setup/host_windows.go` (the token's elevation bit and user SID through `x/sys/windows`; a file's
owner; `ProfileImagePath` through `x/sys/windows/registry`; `ShellExecuteExW` called through a lazy `shell32`
procedure with the process handle waited on) and `host_linux.go` (the `/run/systemd/system` test, the
account, the two directories, sudo with the terminal attached, `Env.ServiceInstalled` and `Env.ServiceStart`
for the unit and the crontab line); `internal/setup/setup.go` (`boot` in the step list before `start`; one
title for the two; a wish goes on, a demand does not; `refused-boot`, `mismatch-boot`);
`internal/setup/text.go` (`S11.*`; every command through `HostCommand`; `S11.space` after the fallback line
when the binary's path holds a space); `internal/cli/setup.go` (`setup boot`, two words, needing `--root` as
every command but `setup` does; `--boot`; `Env.Boot` wired); `tests/setup/boot-task.golden.xml`,
`boot-systemd.golden.service` and `boot-cron.golden` [no-check: written by this pass];
`tests/repro/serve-restart.sh` [no-check: written by this pass] and its `tests/README.md` row; the tests the
new step changes under: every run on the scripted Discord or a dry-run root gains one `skip  boot  dry-run`
line and `setup --check` one `boot` line (`internal/setup/setup_test.go`, `internal/cli/setup_test.go`'s
`TestProofSetup`, `tests/repro/setup.sh`, `tests/repro/dev-instance.sh`); `05-debug-interface-setup.md` (a
section `setup boot` from the companion's Drive, Observe, Reproduce and Isolation, nothing it does not say,
`serve --restart` with it); `05-debug-interface.md` (the Command tree's line alone: the file stands at its
threshold); `05-debug-interface-dev-instance.md` (the always-up task is `setup boot`'s once owner step 1 has
run); `03-architecture.md` (Process model: the boot start of a same-account root; Signals: the loop asks the
bot to stop; the file is nine lines under its threshold, so a clause in each place, no new paragraph).
Mid-pass commit after the loop and the Windows half of `setup boot` (`--print`, `--status`, `--register`,
`--remove`), all proven unattended; then Linux, the step in the run, the texts.

Proof: `GOOS=linux CGO_ENABLED=0 go build ./...` and `GOOS=linux go vet ./...` beside the standing lines. `go
test ./internal/cli -run TestServeLoop`: a setup answering, waited through; a bot answering, exit 0 and no
child; exit 0 ending the loop; exit 1 restarted after the delay; 99 in a row giving up; a ten-minute run
resetting the count; the engine refusal lifted once and retried at once, a second one counted; a log that
already holds an old refusal and a child that now exits 1 without one, counted and not lifted; a child that
cannot be started; an interrupt stopping the bot over the address; the log rotated; every `boot.log` line.
`go test ./internal/setup -run 'TestBoot|TestStart'` against a scripted `Env.Boot`, one case per row of the
companion's two tables and: the three goldens through `--print`; the copy made, left when equal, refreshed
over a file in use; no `share/` beside the binary, `refused-boot`; `paths.install` set; an account that is
the built-in Administrator, `refused-boot`, and an `S-1-12-1-` one accepted; `--register` unelevated and
with no file; `--register` refusing `mismatch-boot` for a file naming another account's SID, a file or a
`config` the named SID does not own, a file owned by `BUILTIN\Administrators` naming an account other than
the registering one, a command outside `<install>`, and a file edited by one character; the prompt refused,
timed out and never raised off a terminal; the fallback line with `S11.space` for a path with a space and
without it otherwise; a read-back that differs; a task of this name for another root; `dev-task.ps1`'s task
for this root left by a plain run, replaced by `--boot yes` and by `setup boot`, and `ok` under `--check`; a
guided rerun on a registered root whose copy differs, refreshed with no question; `--boot no` on a registered
root, nothing touched; the unit enabled with linger on, granted by sudo, left off (`ok ... linger off`, exit
0, `ok` under `--check`, the `fix` line under `--status`); `loginctl` called with `--no-ask-password`; a
user manager that does not answer, the unit file gone again; the crontab with other lines kept and its own
line replaced; a path with `%`; `--remove` on each mechanism and on none; `--status` installed, absent and
broken; after a yes `start` calls `Env.ServiceStart` and prints `ok  start  <name>`, after a no the detached
start. On the binary: `scratch run -- bash tests/repro/serve-restart.sh` exit 0 (`serve --restart
--restart-delay 1 --discord dry-run` in the background, `status --wait 10 --expect ok`, a second loop
exiting 0 with `a bot already answers`, `stop`, the loop gone and `clean stop` the last line of
`data/boot.log`); on a scratch root `setup boot` prints `skip  boot  dry-run` and exits 0, and `setup boot
--print --by task`, `--by systemd` and `--by cron` each print their golden's shape and register nothing.

Owner steps, on his live root on the PC, which has `dev-task.ps1`'s task today. (1) From a normal PowerShell, `setup boot`: he reads the texts and clicks "Yes"; then `stop` and
`setup start` print `ok  start  Broodforge-<instance>`, and an agent's `setup boot --status` from a normal
shell exits 0. An agent reads the owners of `data/boot-task.xml` and `config` (`Get-Acl`), which must be his
account and not `BUILTIN\Administrators`. That run settles the companion's claims about `schtasks.exe`; if it
asks for a password or the normal shell cannot read or run the task, the companion's fallback is built in
this pass and the step repeated. (2) With the bot running, `setup boot --remove`: an agent's `status --expect
ok` still passes afterwards, as `S11.removed` says. Then `setup boot` again with "No" at the prompt: the
printed line, pasted once into an administrator PowerShell and, after another `--remove`, once into an
administrator Git Bash. (3) He restarts the computer and does not log in: the bot answers in Discord;
afterwards an agent reads `data/boot.log`. (4) One session from start to end under that bot, its push
included. Linux, when P26's VM stands, blocking nothing: `setup boot` with the restart, once as it comes and
once with `--by cron`, and a `--remove` under a running bot. Wording goes to the handoff's Waiting on user.

Does not: create an account, ask or store a Windows password, or touch P23's `Broodforge` task or P26's unit;
start or stop a bot from `setup boot`; raise a prompt or run sudo off a terminal; replace another form's
registration in a run without `--boot yes`; scan the host's other tasks; register anything for a dry-run or
scratch root; delete `scripts/dev-task.ps1`, which a task it registered still runs (it goes, with the run
skill's 2c rewritten to this command and the operator entry for the `dev-live` task, in the commit that
follows owner step 1). Depends on: P47; the precondition above.
