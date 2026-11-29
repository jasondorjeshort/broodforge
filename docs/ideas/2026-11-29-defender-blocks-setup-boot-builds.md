---
date: 2026-11-29
kind: bug
---

# Windows Defender blocks the build after `setup boot` runs

During P49's owner step 1 on the PC, Defender raised `Behavior:Win32/Execution.A!ml`, a machine-learning
behaviour detection, against the repo build (`bin/` of the checkout). It fired while `setup boot` raised the admin prompt,
registered the task and copied itself. The task did register, running the installed copy with
`serve --restart`. Then the same build was refused at launch from both paths, the repo copy and the
installed copy under `~/AppData/Local/Programs/Broodforge/<instance>/bin/`. At filing the bot is down until the
owner allows it in Defender.

Anchor: `internal/setup/boot.go` (the elevation through ShellExecuteExW, schtasks /Create, the self-copy)
and `internal/setup/host_windows.go` (`HostBoot`).

## Open

- Which behaviour trips it: the self-elevation, the copy into Programs, or the task creation.
- Whether `setup boot` should leave registration to the owner by default, through the paste line it
  already prints, instead of raising the prompt itself.
- Whether a false-positive submission to Microsoft clears later builds, or each new build's hash
  trips it again.
