# Setup and boot

Updated: 2026-12-08 by main session (the switch to the split shape)
Summary: waiting on owner; P43-P49's owner steps for `setup` and the boot task (plan `08-implementation-plan-setup-boot.md`)
Waiting: the owner steps below, and wording to review: `textPracticeTaken` in `internal/setup/state.go`, and P49's pending texts.

## Now

- Pushed: P41-P51 (P49 = f1ebffc). P49's step 1 registered `Broodforge-pc2` under `setup boot` 2026-11-29; its start is
  blocked by Defender (the `deployed` stream).

## Next

1. Owner steps (block nothing): P43, `setup --check` on dev-live prints `ok  check  push  <project id>  ok`. P44, with
   the dev-live bot running: `discord list`, then `discord list --guild <id> --all`; send the rows. P47's need a root with
   no task. P48's `setup login` on pc2's live root. P49's steps 1-4.
2. Still to confirm from P49: UserId read back as SID, no ProgramData `broodforge-boot-*` dir left,
   `System32\Tasks\<name>` readable unelevated.
3. After P49 step 1, and once no PC's boot task runs it (`Broodforge-dev-live` does): delete `scripts/dev-task.ps1`,
   rewrite run skill 2c, drop the dev-live operator entry.
