---
date: 2026-12-08
kind: chore
---

# For the base: a prepared `hatchery-update` branch gets the one independent review before it is merged

Source: coordinator (claude-opus-5-5), an update; offered and accepted by the owner; not sanity-checked.

`.claude/skills/update-from-hatchery/SKILL.md` step 2 ("Prepared") merges a branch the base's workshop prepared
(`push-to-downstream`) `--ff-only`, then prints its `Left for` lines, runs step 9's checks and makes step 11's offer.
It does not say that the prepared commit gets the one independent review (`.claude/agreement/one-review.md`) before
the merge, and the merge puts it on the default branch, from where the next push takes it. At the update
173bf9c..da09e2a this project ran a `reviewer` on the prepared commit and merged it after the review; the skill
could say so in the "Prepared" bullet: review the tip commit, then merge. (The project's session ran the skill's
older copy at the start, which had no "Prepared" bullet at all; the owner had to name the branch.)
