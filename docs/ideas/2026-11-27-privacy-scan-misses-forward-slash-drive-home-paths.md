---
date: 2026-11-27
kind: bug
---

# The privacy scan passes a forward-slash drive home path

Seen 2026-11-27: a handoff line carried the owner's live root as a drive path with his home segment in
forward-slash form (`C:/Users/<name>/...`). `node .claude/hooks/privacy-scan.js` reported "clean"; only
the pusher's commit read under check 5 caught it, and the commit had to be remade. ADR 0018's rule
(`.claude/rules/docs.md`, Personal data) names a home path "in any spelling (drive, ...)", so the scan's
home-path pattern in `.claude/hooks/privacy-scan.js` should match `<drive>:/Users/<segment>` as well as
the backslash form, while still passing the elided placeholder `C:/Users/.../`. The hook is base-owned:
the fix is a departure row and a carry-back (`carry-back` skill), with a case in
`node .claude/hooks/test-hooks.js`.
