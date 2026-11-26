# Handoff

Coordinator state. Subagents follow their brief, not this file.
Updated: 2026-11-26 by main session (P41-P44 and P45's first half committed and reviewed; push in flight)

## Now

- P41-P44 (4179383, 66d5257, 1445400, 5c93a44) and P45's first half (the mid-pass commit: practice repo,
  setup.log, token rule, temp refusal, WriteDoc) are committed and reviewed. The owner asked for the push
  on 2026-11-26. The first pusher stopped at `-race` (this session's shells predate gcc on PATH); relaunched.
- This PC now has MSYS2 MinGW64 gcc, with `C:\msys64\mingw64\bin` on the user PATH (2026-11-25). A shell older
  than that change rebuilds PATH from the registry (Machine + User) before `-race`.
- LOCAL `setup-redo-2026-11-25`: reference, never pushed, kept till P48. dev-live: old binary; `b15362c` unlanded.

## Next

1. If the push did not land: a fresh `pusher` (the owner asked 2026-11-26) with the go-on-windows PATH bridge.
2. P45's second half (prompts, picks, text.go; mark the 04 texts `approved 2026-11-26`) once Q7 is answered; then P46, P47, P48.
3. From 2026-11-07: resolve the 2026-10-23/11-07 spike findings (ADR 0029); P40 gaps; carry-back Sends
   (now also the origin-check idea); `auto` under the scrub; the transcript renderer; triage (an ADR
   prediction falls due 2026-11-30).
4. W6: the owner re-runs `spike/setup-host/`; then P23, P25. Land `b15362c` and the five carry-back branches.
5. A stray scratch `serve` from a 2026-11-25 test run may still be running; stop it through its root.

## Waiting on user

- Owner steps (block nothing). P43: `bin/broodforge --root <dev-live root> setup --check` prints
  `ok  check  push  <project id>  ok`. P44, with the dev-live bot running: `bin/broodforge --root <dev-live root> discord list`,
  then `... discord list --guild <id> --all`. The rows go to the coordinator.
- The 04 `pending` texts: approved by the owner 2026-11-26. New, to review: `textPracticeTaken` in `internal/setup/state.go`.
- Q7: run main's `setup --root ~/broodforge-live --instance pc2 --repo <repo>` in Git Bash; does the token
  step ask (hidden) or print `needs-input-token`? Stop there. Stop the other bot before any live run here.
- From 2026-11-07: ADR 0029 placeholders (rule 7's header, rule 8); the critic on ADR 0028's amendment;
  auto mode shape B or the relay; ended sessions' lock; `git show 3db52ab:docs/HANDOFF.md` for older items.

## Open findings

`node .claude/hooks/queue-list.js findings --status open`. Newest: `2026-11-25-a-second-setup-built-on-a-stale-checkout.md`
(bugs 1-4 fixed by P41-P43; promote once P48 lands). Live: `2026-11-07-spike-...-adr-0029.md`; `2026-10-23-subagents-...`;
the 2026-10-31 auto spike; `2026-10-26-spike-windows-...`; the 2026-10-24 ones; the 2026-10-17 privacy scan (owner).
