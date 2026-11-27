---
date: 2026-11-27
kind: bug
---

# `/register`'s reply loses its angle brackets and reports an unchanged pair as an update

Seen by the owner in Discord, 2026-11-27: re-running `/register` with the same name and email replied
`Updated: was <name> <email>, now <name> <email>.` with the brackets missing. Two faults, both in
`internal/discord/text.go` (the register texts, ~640) and `docs/design/04-ux.md` (R-02):

- Discord reads `<...>` around an address as its own markup, shows a bare link and drops the brackets.
  The owner wants the brackets shown, as git writes them: escape them (`\<`, `\>`) in every reply that
  prints `Name <email>`, the `Registered.` line included.
- A pair equal to the stored one is not an update. Wording approved by the owner 2026-11-27:
  - unchanged: `Already registered as <name> <email>; nothing changed.`
  - changed: `Updated. Commits you drive are now authored as <new name> <new email> (was <old name> <old email>).`

Plan: a small `tester` pass after P45's second half lands (it shares the tree): the texts, the equal-pair branch in the register
handler, the 04 lines, and tests asserting the escaped brackets and the unchanged case.
