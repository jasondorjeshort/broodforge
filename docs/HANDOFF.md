# Handoff

Coordinator state. Subagents follow their brief, not this file.
Updated: 2026-12-08 by main session (chores: the 2026-11-25 finding resolved, `hatchery-0030` merged and removed)

## Now

- origin/main: P41-P51 (P49 = f1ebffc) and the Hatchery update (ca1cca4..173bf9c, `51077cc`); this handoff goes with the 2026-12-08 chores.
- On the PC with pc2: the live root is `~/broodforge-live`, served by the boot task `Broodforge-pc2` (dev-task.ps1);
  registered, credentials signed in, the DM relay switched on by the owner 2026-11-28. Leftovers untracked in its repo folder:
  `server-root/`, `try.key` and a folder literally named `~` (hidden by `.gitignore`'s `*~`), each a root or a key.
- The other PC (seen 2026-12-08): roots `dev-live` and `dev` in `%LOCALAPPDATA%\Broodforge`, neither running; the repo folder's `bin/`
  predates P41; boot task `Broodforge-dev-live` runs dev-task.ps1 (`Broodforge-serve` disabled).

## Next

1. On the PC with pc2: `runner` checks the live root answers and both old roots do not, then `rm -rf server-root try.key './~'`
   (always `'./~'`, never a bare `~`).
2. Owner steps: P47's need a root with no task; P48's `setup login` on pc2's live root; P49's steps 1-4 (plan
   `08-implementation-plan-setup-boot.md`; step 1 moves `Broodforge-pc2` from dev-task.ps1 to `setup boot`; registered 2026-11-29,
   start blocked by Defender). Still to confirm: UserId read back as SID, no ProgramData `broodforge-boot-*` dir left,
   `System32\Tasks\<name>` readable unelevated. After step 1, and once no PC's boot task runs it (`Broodforge-dev-live` does): delete `scripts/dev-task.ps1`, rewrite run skill 2c, drop the dev-live operator entry.
3. Triage (an ADR prediction due 2026-11-30). Open: `status` carrying a pid would close start's last race. From 2026-11-07: the ADR 0029
   spike findings; P40 gaps; carry-back Sends (and the origin-check one); `auto` under the scrub; the renderer.
4. W6: the owner re-runs `spike/setup-host/`; then P23, P25. Land `b15362c` and the five carry-back branches.

## Waiting on user

- Owner steps (block nothing). P43: `setup --check` on dev-live prints `ok  check  push  <project id>  ok`.
  P44, with the dev-live bot running: `discord list`, then `discord list --guild <id> --all`; send the rows.
- BOT DOWN (the pc2 PC): Defender blocks the P49 build (both copies) after `setup boot` registered the task;
  the owner's Allow or exclusion, then `setup start` from the installed copy. `docs/ideas/2026-11-29-defender-blocks-setup-boot-builds.md`.
- Wording to review: `textPracticeTaken` in `internal/setup/state.go`; P49's pending texts.
- From 2026-11-07: ADR 0029 placeholders (rule 7's header, rule 8); the critic on ADR 0028's amendment;
  auto mode shape B or the relay; ended sessions' lock; `git show 3db52ab:docs/HANDOFF.md` for older items.

## Open findings

`node .claude/hooks/queue-list.js findings --status open`. Live: `2026-11-07-spike-...-adr-0029.md`; `2026-10-23-subagents-...`;
the 2026-10-31 auto spike; `2026-10-26-spike-windows-...`; the 2026-10-24 ones; the 2026-10-17 privacy scan (owner).
