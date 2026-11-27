---
date: 2026-11-26
kind: feature
related: [2026-11-26-printed-commands-mix-backslash-and-slash-paths.md]
---

# The setup's texts explain each step more, with space between steps

The owner, after running the setup end to end on the PC (2026-11-26): each step needs a little more explanation,
with blank lines between steps. The texts are `docs/design/04-ux-setup.md` and
`04-ux-setup-start-and-sign-in.md`, built into `internal/setup/text.go` by P45; a change to them is the owner's
wording to approve. [no-check: text.go is written by P45's second half]

What the run showed was missing:

- The repository step (`S1.repo`): say plainly that the address is the clone address ending in `.git`, and where
  GitHub shows it (the green "Code" button, HTTPS or SSH).
- The token for pushes (`S1.token`), the step the owner found least clear: the direct link
  `https://github.com/settings/personal-access-tokens/new` and the click path (profile picture, Settings,
  Developer settings at the bottom of the sidebar, Personal access tokens, Fine-grained tokens); "Only select
  repositories" and the one repository; the permissions: Contents and Pull requests both "Read and write",
  Metadata read-only added by GitHub itself, Workflows only when a session changes `.github/workflows/`; a
  token lasts at most a year, and a longer expiry leaves "Generate token" doing nothing visible.
- The closing line's command must paste into the shell the person used (the related idea).
