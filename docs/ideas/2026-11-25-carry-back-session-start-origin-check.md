---
date: 2026-11-25
kind: feature
---

# Carry back: a SessionStart hook stops a session on a stale or diverged checkout

Anchor: `.claude/hooks/origin-check.js` (new), `session.originCheck` in `.claude/hooks/policy.js`,
the SessionStart entry of `.claude/settings.json`, and group OC of `.claude/hooks/test-hooks.js`.

On 2026-11-24/25 a main session here worked a full day on a checkout whose `origin/main` was a month
stale: another checkout had pushed many commits, and nothing in this one fetched, because the base
gives `git fetch` to the pusher alone (`docs/hatchery/decisions/0002-repository-layout.md`). Every
project decanted from the base has the same gap the moment it has two checkouts.

The hook, at session start (`startup`, `resume`, `clear`): for the current branch's upstream, one
`git ls-remote <remote> <merge ref>` under an 8-second timeout that kills its whole process tree,
then local reads only. It never prompts (no terminal prompt, an empty `GIT_ASKPASS` over any
configured askpass, no GCM dialog, ssh in `BatchMode` unless the user names their own ssh command;
plink or a wrapper may still wait for the timeout) and never lazily fetches from a partial clone's
promisor (`GIT_NO_LAZY_FETCH`; on git before 2.45 a partial clone counts origin's tip as absent). Origin's tip not in HEAD's history: SessionStart `additionalContext` saying the
checkout is behind or diverged, with the sha and counts where the objects are present, and that the
session does no work, tells the owner first, and does not fetch, pull, merge or rebase; beside it,
a one-line SessionStart `systemMessage` the owner sees directly, in the wording shown to the owner
2026-11-25: `Broodforge: origin/<branch> has commits this checkout lacks (<behind|diverged>,
origin at <short sha>). The session will wait for you before doing any work.` ("behind or diverged"
when there is no recorded remote-tracking ref to tell by). HEAD has origin's tip but the recorded
remote-tracking ref differs: a one-line note to the session (out of date, or origin moved back), no
stop, nothing to the owner. Silent when level, when `session.originCheck` is false, outside a repository,
on a detached HEAD, with no upstream or a local one, when ls-remote fails (offline, no access,
timeout), when the upstream branch is gone, and on any error: exit 0, no output. Debug:
`node .claude/hooks/origin-check.js --explain [dir]`; harness `--only OC` (scratch clones of a bare
origin, no network) and `--input <file> origin-check`.

The base would also take: a key-table row for `session.originCheck` in
`docs/hatchery/decisions/0006-hook-policy-file.md`, a section for the hook in
`docs/hatchery/decisions/0002-hook-specs.md` (fail mode: open, like `usage-gate`), and the H99 case
naming four hooks rather than three. The owner's line opens with this project's name
(`OWNER_LABEL` in the hook); the base needs a project-neutral label, such as the repository
directory's name or a policy key, and the owner of each project words its own line.

Departure row: `docs/design/decisions/0024-decanted-from-hatchery.md`; once sent it reads
`carry-back/<slug> at <sha7>` (`carry-back` skill).
