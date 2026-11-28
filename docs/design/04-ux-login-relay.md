# UX: the login relay's other lines

Date: 2026-11-28. A sibling of `04-ux.md`, which words the direct-message login relay in Credentials; its
conventions apply (message text in fenced blocks exactly as posted, `<...>` a value filled in). These
lines were first written outside 04 (by the coder and the coordinator, 2026-11-27, with the relay's build, P51)
and are listed here so 04 stays the authoritative list of what people see. `approved 2026-11-28`: the owner
approved each as printed. They are refusals (ephemeral) or edits of the direct message; the rest of the
relay's texts are in `04-ux.md`, Credentials. Code: `internal/discord/text.go`, `internal/discord/login.go`.

| Status | When | Text |
|---|---|---|
| approved 2026-11-28 | a non-zero exit of the engine's sign-in with no output line to quote; the direct message becomes, or, when it exits before the link, the reply to `/credential login` is | `Login failed: the engine's sign-in exited without a message. Run /credential login to try again.` |
| approved 2026-11-28 | the bot is stopping while a login waits, or `/credential login` arrives as it stops; the message becomes, or the reply is | `Broodforge is stopping; run /credential login again once it is back.` |
| approved 2026-11-28 | a member presses the button, or submits the form, of a sign-in that is another member's | `This sign-in is another member's.` |
| approved 2026-11-28 | the host's status confirmed the sign-in but recording it failed; the direct message becomes | `Signed in, but the host could not record it. Run /credential login to try again.` |
| approved 2026-11-28 | a button whose custom id has the relay's prefix but not its shape | `This is not a sign-in button this bot sent.` |
| approved 2026-11-28 | a form whose custom id has the relay's prefix but not its shape | `This is not a sign-in form this bot sent.` |
