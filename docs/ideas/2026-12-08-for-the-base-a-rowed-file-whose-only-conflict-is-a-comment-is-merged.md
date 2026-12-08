---
date: 2026-12-08
kind: chore
---

# For the base: a rowed file whose only conflict is a comment is merged, not kept whole

Source: coordinator (claude-opus-5-5), an update; offered and accepted by the owner; not sanity-checked.

`.claude/skills/update-from-hatchery/SKILL.md` step 4 settles a conflict on a path with a departure row by
`git checkout HEAD -- <path>`: the project's whole copy, every base hunk dropped. At the update 173bf9c..da09e2a,
`.claude/hooks/test-hooks.js` conflicted in one place, the header comment listing harness groups, and the rule threw
away about 1,500 lines of the base's new cases (ADR 0035 and 0036 groups). The live guard and scan then ran untested
here and 13 of this project's cases failed against the base's new texts. A narrower rule: when the three-way merge
leaves conflicts only in lines the row does not name (a comment, an index list), resolve those by hand keeping both
sides and take the merge; keep HEAD's whole only when a conflict touches what the row describes. (Strictly, that
header comment names group OC, which the row names, so the test is whether the conflict is in the row's substance or
only in a list that mentions it.) Three other rowed files lost base text at that update, `adr/SKILL.md`,
`commit/SKILL.md` and `claude-code-on-windows.md`, but each conflicted inside the text its row names, so this rule
would not have saved them; for those the keep-whole rule needs a hand-merge step after it.
