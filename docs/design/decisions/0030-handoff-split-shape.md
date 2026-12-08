# 0030. Handoff: the split shape

Date: 2026-12-08
Status: accepted

Record: no proposal; a coordinator decision on the owner's word. Takes up the shape of
`../../../.claude/skills/handoff/split.md`; answers the writer-count question of Hatchery's
`../../hatchery/decisions/0015-handoff-shape-at-decant.md`.

## Context

Several coordinator sessions, in two checkouts on two PCs, work `main` at once (the owner,
2026-12-08). At decant, ADR 0015's writer-count question was read as being about worktrees, so the
single-file `docs/HANDOFF.md` was taken. That reading no longer holds: the sessions edit one file
and conflict on it.

## Decision

Take the split shape of `split.md` as written.

1. `docs/HANDOFF.md` becomes the map. Each stream is `docs/handoff/<stream>.md`.
2. No fixed file and no `@` line above the marker.
3. The streams at the switch: `deployed` (what runs on each PC), `setup-boot` (P43-P49 and the
   owner steps), `triage`, `w6`, `carry-back`.

No base file changes.

## Consequences

- A session reads the stream it works on, and edits only that one.
- A conflict on a stream file means two sessions share a stream: split it or hand it to one session
  (`split.md`, step 5).
- If one session runs alone for a month, fold back per `split.md`, step 6, and add a line here.

Predictions (the trigger scan reads these).
- Prediction, check by 2027-01-08: no stream file has a merge conflict; a conflict would show two sessions sharing a stream.
- Prediction, check when one session has run alone for a month: the streams are folded back per `split.md`, step 6.
