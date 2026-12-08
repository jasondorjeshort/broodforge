# Deployed

Updated: 2026-12-08 by main session (the switch to the split shape)
Summary: waiting on owner; what runs on each PC, and the bot on the pc2 PC is down until Defender lets its build run
Waiting: on the pc2 PC, Defender blocks the P49 build (both copies) after `setup boot` registered the task; the owner's Allow or exclusion, then `setup start` from the installed copy (`docs/ideas/2026-11-29-defender-blocks-setup-boot-builds.md`).

## Now

- The PC with pc2: the live root is `~/broodforge-live`; its boot task `Broodforge-pc2` was re-registered by
  `setup boot` 2026-11-29 and is not running (Defender, above); credentials signed in, the DM relay switched on by the owner 2026-11-28. Leftovers untracked in its repo
  folder: `server-root/`, `try.key` and a folder literally named `~` (hidden by `.gitignore`'s `*~`), each a root or a key.
- The other PC (seen 2026-12-08): roots `dev-live` and `dev` in `%LOCALAPPDATA%\Broodforge`, neither running; the repo
  folder's `bin/` predates P41; boot task `Broodforge-dev-live` runs dev-task.ps1 (`Broodforge-serve` disabled).

## Next

1. On the PC with pc2, once the bot runs again: `runner` checks the live root answers and both old roots do not, then
   `rm -rf server-root try.key './~'` (always `'./~'`, never a bare `~`).
