---
date: 2026-11-26
kind: feature
related: [2026-10-31-broodforge-deploys-broodforge.md]
---

# The guided setup offers to start the bot when the computer starts

The owner, during the guided setup on the PC: an option in the setup's closing steps to add the bot as a
scheduled task, Task Scheduler on Windows and cron on Linux. This differs from the related idea, which is about
deploying new builds; this one is only about starting the installed bot at boot or logon.

Most of it is designed and unbuilt: `setup host` installs the Windows task `Broodforge-<instance>` (ADR 0027's
host part, plan pass P23, after the W6 spike), the Linux service is P26 (a systemd unit, which restarts the bot
and keeps its log; cron `@reboot` only starts it once, so it would be the fallback), and P47's `start` step starts
an installed task. What is new is asking it inside the guided run (`internal/setup/`, after `next`, beside P47's
start): a yes/no, then the host part, which may need an elevated prompt on Windows.

## The owner's answers, 2026-11-27

- Account: the owner's own, now, as `scripts/dev-task.ps1 install` registers it (boot trigger, S4U, the
  run loop's restarts); P23's separate `broodforge` account stays the later route, not a prerequisite.
- Elevation: the guided run raises the UAC prompt itself after the yes; printing the line is the fallback
  when the prompt is refused or cannot be shown.
- Linux: a systemd unit where systemd exists; cron `@reboot` as the fallback where it does not.

Plan: P49, `docs/design/08-implementation-plan-setup-boot.md`, one coder pass after P47, briefed from that
pass and its companion `docs/design/decisions/0027-setup-boot.md` (ADR 0027, Amendments, 2026-11-27): the
run loop of `scripts/dev-task.ps1` moves into the binary as `serve --restart`; `setup boot` (with `--status`,
`--remove`, `--print`, `--register`) installs the boot start under the owner's account and a copy of the
binary outside the checkout; a yes/no before the `start` step (`--boot yes|no`, default no) asks it in the
guided run, so `start` starts the bot through the new task; on Windows setup raises the administrator prompt
itself and prints the same command as the fallback; on Linux a systemd user unit with linger, cron where
there is no systemd. The texts are `S11.*` in `docs/design/04-ux-setup-start-and-sign-in.md`, Step 11,
approved by the owner 2026-11-27; he confirmed on 2026-11-27 the default, the asking again in each run, the
loop's one lift of the engine pin and the question's place. He accepted ADR 0022's
Windows gap for a live bot the computer starts by itself, until P23 (2026-11-27); owner step 1 waits for nothing. Verify: the pass's
Proof and its four owner steps (the first settles whether `schtasks.exe` registers the definition as written). Out of scope: P23, P26
and the W6 spike; deleting `scripts/dev-task.ps1`, which follows owner step 1. The runner deletes this file
in the commit that lands P49.
