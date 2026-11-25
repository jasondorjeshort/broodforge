# Handoff

Coordinator state. Subagents follow their brief, not this file.
Updated: 2026-11-25 by main session (account dystopo; stopped at the owner's request, no new work)

## Now

- This checkout was a month stale: 2026-11-24/25 built a second setup on it, now parked on the LOCAL
  branch `setup-redo-2026-11-25` (never pushed; keep until P48 lands). `main` moved to origin (0458ca4)
  by the owner; the comparison and port plan: `docs/findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md`.
- Unpushed on main: 7590418 (SessionStart origin-check hook, a departure) and 506a491 (port design: ADR
  0027 amendment, `0027-setup-guided.md`, 0020/0021/0022 amendments, plan `08-implementation-plan-setup-guided.md`
  P41-P48). Both reviewed. Push them first (pusher, on the owner's ask).
- From 2026-11-07, unchanged: dev-live runs the old binary (policy mode there till redeployed); s000g's
  `b15362c` unlanded on `broodforge/dev-live/s000g`; engine 2.1.319.

## Next

1. `pusher` (owner's ask): 7590418 and 506a491. Then the hook fires at every session start.
2. `coder`: P41 (reader open), P42 (serve listens at its probe; `starting`; dev-task.ps1, run skill),
   P43 (no-prompt git at four sites), P44 (`discord list`) — none needs the owner but P43/P44's one run each.
3. P45-P48 after the owner approves the `pending` texts and answers Q7; P45 then P46, P47, P48.
4. From 2026-11-07: resolve the 2026-10-23/11-07 spike findings (ADR 0029); P40 gaps; carry-back Sends
   (now also the origin-check idea); `auto` under the scrub; the transcript renderer; triage.
5. W6: the owner re-runs `spike/setup-host/`; then P23, P25. Land `b15362c` and the five carry-back branches.

## Waiting on user

- The `pending` texts in `docs/design/04-ux-setup.md` and `04-ux-setup-start-and-sign-in.md` (S9.held new).
- Q7: run main's `setup --root ~/broodforge-live --instance pc2 --repo <repo>` in Git Bash; does the token
  step ask (hidden) or print `needs-input-token`? Stop there. Stop the other bot before any live run here.
- From 2026-11-07: ADR 0029 placeholders (rule 7's header, rule 8); the critic on ADR 0028's amendment;
  auto mode shape B or the relay; ended sessions' lock; `git show 3db52ab:docs/HANDOFF.md` for older items.

## Open findings

`node .claude/hooks/queue-list.js findings --status open`. New: `2026-11-25-a-second-setup-built-on-a-stale-checkout.md`.
Live: `2026-11-07-spike-...-adr-0029.md`; `2026-10-23-subagents-...`; the 2026-10-31 auto spike;
`2026-10-26-spike-windows-...`; the 2026-10-24 session findings; the 2026-10-17 privacy scan finding (owner).
