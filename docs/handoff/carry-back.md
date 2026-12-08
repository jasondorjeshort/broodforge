# Carry-back and base updates

Updated: 2026-12-08 by main session (the update to da09e2a and the tidy after it)
Summary: active; changes to base-owned files on their way back to Hatchery, and what each update from Hatchery leaves

## Now

- Hatchery base `da09e2a` (update `33df9d7`, reviewed, fast-forwarded onto main 2026-12-08). The base declined
  `carry-back/git-guard-quoted-git` and `carry-back/adr-amendments`; their worktrees are removed and both branches stay
  on origin. Their local branches remain: the guard refuses `branch -D`, so the owner deletes them or leaves them.
- Branches sent and not yet answered by the base: `carry-back/brief-escape-classes`,
  `carry-back/commit-skill-main-session-push-check-5`, `carry-back/imports-js-backslash-device-outside`.

## Next

1. `docs/ideas/2026-12-08-merge-the-base-harness-hunks-into-test-hooks-keeping-group-oc.md`: until it lands,
   `node .claude/hooks/test-hooks.js` fails 13 cases.
2. The pending Sends in ADR 0024's departure table (`pending Send` cells).
