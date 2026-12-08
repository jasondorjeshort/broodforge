---
date: 2026-12-08
kind: question
---

# The adr skill's Amendments departure: keep it, or take the base's way

Source: coordinator (claude-opus-5-5), an update; offered 2026-12-08, not yet answered by the owner; not sanity-checked.

The base declined this project's carry-back of the dated `## Amendments` section (`5c536b8`: "the base amends a record
by a new ADR and an Amended-by line"). `.claude/skills/adr/SKILL.md` kept this project's copy by its row in ADR 0024,
so the base's other hunks are missing (step 1's "downstream clone" wording, step 3's Migration table rows, the Redact
section). Two ways:

- Take the base's skill and drop the row (recommended). Every later update stops conflicting on this file, the
  missing base text arrives, and ADRs 0020 and 0022 keep their Amendments sections as history. Cost: a small
  correction to a decision becomes a new short ADR with an `Amended-by:` line on the old one, more files for small fixes.
- Keep the departure and hand-merge the base's hunks around the Amendments step. Corrections stay next to the decision
  they correct. Cost: the row stays, and each update that touches the skill conflicts again (see
  `2026-12-08-for-the-base-a-rowed-file-whose-only-conflict-is-a-comment-is-merged.md`).

Question: offered 2026-12-08 and not answered: record, record at rest, fold into a named file, or no?
Answer:
