# Handoff

Coordinator state. Subagents follow their brief, not this file.
Updated: 2026-11-27 by main session (weekly meter reset to 12%; account jdorje)

## Now

- Pushed: origin/main is 627b9da (P41-P44, P45's first half). Unpushed: the ideas, P49's plan, this handoff.
- The live root is `~/broodforge-live`, instance pc2, served by the boot task `Broodforge-pc2` (dev-task.ps1);
  `/register` and `/credential add` still to do. Leftovers untracked in the repo folder: `server-root/`,
  `try.key` and a folder literally named `~` (hidden by `.gitignore`'s `*~`), each a root or a key.

## Next

1. `runner`: check the live root answers and both old roots do not, then `rm -rf server-root try.key './~'`
   (always `'./~'`, never a bare `~`).
2. P45's second half: prompts, picks, `text.go`, the 04 texts marked `approved 2026-11-26`. Fold in the ideas
   `2026-11-26-setup-texts-explain-each-step-more.md` (owner's notes; new wording goes to the owner),
   `...-printed-commands-mix-backslash-and-slash-paths.md` and `...-setup-takes-a-tilde-root-literally.md`.
3. P46, P47, P48, then P49 (the boot start, `docs/design/08-implementation-plan-setup-boot.md`, planned and
   reviewed 2026-11-27). Triage (an ADR prediction due 2026-11-30). From 2026-11-07: the ADR 0029
   spike findings; P40 gaps; carry-back Sends (and the origin-check one); `auto` under the scrub; the renderer.
5. W6: the owner re-runs `spike/setup-host/`; then P23, P25. Land `b15362c` and the five carry-back branches.

## Waiting on user

- Owner steps (block nothing). P43: `setup --check` on dev-live prints `ok  check  push  <project id>  ok`.
  P44, with the dev-live bot running: `discord list`, then `discord list --guild <id> --all`; send the rows.
- Wording to review: `textPracticeTaken` in `internal/setup/state.go`.
- From 2026-11-07: ADR 0029 placeholders (rule 7's header, rule 8); the critic on ADR 0028's amendment;
  auto mode shape B or the relay; ended sessions' lock; `git show 3db52ab:docs/HANDOFF.md` for older items.

## Open findings

`node .claude/hooks/queue-list.js findings --status open`. Newest: `2026-11-25-a-second-setup-built-on-a-stale-checkout.md`
(bugs 1-4 fixed by P41-P43; promote it once P48 lands). Live: `2026-11-07-spike-...-adr-0029.md`; `2026-10-23-subagents-...`;
the 2026-10-31 auto spike; `2026-10-26-spike-windows-...`; the 2026-10-24 ones; the 2026-10-17 privacy scan (owner).
