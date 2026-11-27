---
date: 2026-11-26
kind: bug
related: [2026-11-26-printed-commands-mix-backslash-and-slash-paths.md]
---

# setup takes a `~` root literally and makes a folder named `~` in the working directory

Seen on the PC, 2026-11-26: `setup --root ~/broodforge-live` reached the binary with the `~` unexpanded (a shell
that expands `~` only at the start of a word: `--root=~/...` in bash, or PowerShell and cmd), and setup made
`<working directory>/~/broodforge-live` plus the key `<working directory>/~/pc2.key`. Run from the repository
folder, both landed inside the checkout, and the checkout's `.gitignore` pattern `*~` hides the folder from
`git status`, key included.

The owner wants `~` to work in every shell, PowerShell included: setup expands a leading `~`, `~/` or `~\`
against the home directory itself, for `--root` and every other path flag, rather than refusing it. Separately, a root or key path inside a git working tree
is worth a refusal or a warning, as the temp root is (`internal/setup/state.go`, `tempRoot`). A tidy-up must
quote the folder (`'./~'`): a bare `~` in a shell is the home directory.
