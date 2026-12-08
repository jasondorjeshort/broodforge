---
date: 2026-12-08
kind: chore
related: [2026-11-25-carry-back-session-start-origin-check.md]
---

# The base's harness hunks merged into `test-hooks.js`, keeping group OC

Source: coordinator (claude-opus-5-5), an update; offered and accepted by the owner; not sanity-checked.

At the update 173bf9c..da09e2a (`33df9d7`) `.claude/hooks/test-hooks.js` kept this project's copy by its departure row,
so the base's harness additions are missing: about 1,500 lines of ADR 0035 guard groups, ADR 0036 scan cases, the
`env -S` and git replay cases, groups TP and WK. Lever: `node .claude/hooks/test-hooks.js` fails 13 cases until then
(PV19, PV27a, PV30a, PV37a, PV40a, PV48e, PV48m, PV48o, PV48q, PV48s, PV48t, PV48u, PV48v), because the guard and
scan took the base's new texts and this project's cases still expect the old ones; and the new guard and scan
behaviour has no coverage here. The reviewer of `33df9d7` found the three-way merge
(`git merge-file` with ours `593286d`, base `173bf9c`, theirs `da09e2a`) conflicts only in the header comment naming
group OC against TP/WK. Keep group OC, the H cases' cwd outside any repository and the PS2 fixture's
`session: { originCheck: false }` (the origin-check row in ADR 0024). Done when the harness passes with 0 failed.
