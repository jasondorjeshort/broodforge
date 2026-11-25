# Debug interface: `discord list`

Sibling of `05-debug-interface-discord.md`, under `05-cli-conventions.md`: the command that reads what the bot
can see. It is the source of the guided setup's picks (`decisions/0027-setup-guided.md`, The picks) and the
debug surface for them and for a `mismatch-channels` or a venue the sweep did not bind; the decision is ADR
0027's amendment of 2026-11-25. Built by P44 (`08-implementation-plan-setup-guided.md`). Taken from the
second setup design (`../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md`), where it was built
and reviewed once; its code is the reference, not a patch.

Surface. `broodforge discord list [--guild <id>] [--kind <kind>[,<kind>]] [--credential <id>] [--expect
<value>] [--json] (file)`: over REST only, read-only, no gateway session, no bot needed.

Drive. Without `--guild` it prints the bot, then every guild the bot is in. With `--guild <id>` it prints the
bot, that guild, then the guild's categories, text channels and roles. Text rows, the first column the kind:

```
bot  <bot user id>  <bot name>  <application id>  <application name>  message-content:on|off
guild  <id>  <name>
category  <id>  <name>  <sessions>
channel  <id>  <name>  <category id or ->  <project>  <notice>  <venue mark or ->
role  <id>  <name>  assignable|everyone|bot|managed
```

`<sessions>`, `<project>` and `<notice>` are `discord check`'s tokens, `perms:ok` or `missing:<names>` (its
names: `view`, `send`, `embed`, `attach`, `add-reactions`, `read-history`, `manage-messages`, `pin`,
`manage-channels`): the bot's permissions in that channel, computed from the guild's roles and the channel's
overwrites by the function `check` uses, against what a sessions category (`categoryPerms`), a project channel
(`lobbyPerms`) and the notice channel (`noticePerms`) need; none of the three is copied. A category answers
for one use (the ended-sessions category needs what the sessions category needs) and a text channel for two,
since one text channel can serve as either. `<venue mark>` is the channel's whole topic when it has the form
every venue is created with, `<instanceName>:<session id>` (`05-debug-interface-discord-live.md`): any
instance's, not only this root's, since a guild may hold another instance's venues; the reader compares the
mark's first part with the root's `instanceName` to see which ones this root's sweep would bind. The form is
judged by one function in `discord`, `VenueMark(topic)`, that splits at the first colon and checks an
instance name and a session id by their own rules; a test holds that the topic the gateway writes parses
under it. A role is `everyone` (its id is the guild's), `bot` (this bot's own managed role), `managed`
(another integration's) or `assignable`. `message-content` is `on` when the application's flags carry either
message-content bit, as `check` reads them.

`--json` prints one object per row; ids are strings, a missing value `null`:

```
{"kind":"bot","id":"…","name":"…","applicationId":"…","applicationName":"…","messageContent":true}
{"kind":"guild","id":"…","name":"…"}
{"kind":"category","id":"…","name":"…","position":1,"sessions":"perms:ok"}
{"kind":"channel","id":"…","name":"…","parent":"…","parentName":"…","position":0,"project":"perms:ok","notice":"missing:send","venue":null}
{"kind":"role","id":"…","name":"…","position":3,"use":"assignable"}
```

Order: guilds by name, then id; categories by position, then id; channels as the client shows them, those
outside a category first, then by their category's position, by position within it, then id (a channel whose
parent is not among the guild's categories keeps that parent's id and sorts as if its category stood at
position 0); roles from the highest position down, roles of one position by id ascending, `@everyone` last.
Listed as channels: guild text channels (type 0) only; voice, stage, announcement and forum channels and
threads are left out. `--kind` keeps the named kinds (`bot`, `guild`, `category`, `channel`, `role`),
filtering before the limit. It is a list under N-10: 20 rows unless `--limit <n>` or `--all`, the bot row
counted; a script passes `--all`.

The token is the credential `--credential` names, else `discord.botCredentialId`, found by the function
`discord check` uses; with neither it is `start-discord` as `check` gives it (setup's `token` step writes the
id as it stores the token, so a root that has a token has the id). REST calls: `GET /oauth2/applications/@me`
always; without `--guild`, `GET /users/@me/guilds` in pages of 200 until a short page, each next page asked
after the highest id seen so far (the endpoint setup's `guild` step asks one page of, with an empty bearer
so the bot's own token is sent; `List` does the paging); with it, `GET /guilds/<id>` (the name and the roles), `GET /guilds/<id>/members/<bot
user id>` (the bot's roles) and `GET /guilds/<id>/channels`, the calls `check` makes. Sixty seconds for the
whole command, as `check`. In process, setup calls the same function, `discord.List(ctx, token, guild)`.

Refusals, exit 1: `start-discord` as `check` gives it (no credential id; the key; a value without a token's
shape, checked before anything connects; a connection or any other failed call); `discord-unauthorized` when
Discord answers 401; `discord-no-guild` when `--guild` names a guild the bot is not in or that does not exist
(Discord's 404 with code 10004, or 403 with 50001), read from the `GET /guilds/<id>` call alone: the same
answers to the member or the channels call are `start-discord`, since the guild was there a moment before. A
`--guild` that is not decimal digits or overflows an id, or an unknown `--kind`, is `error: usage`, exit 2. A
bot in no guild prints its `bot` row alone, exit 0. The outcome token `--expect` compares is `bot`, or the
refusal's code. The token is never printed: an error's text has the token's literal replaced by `[masked]`
(`discord.Masked`, the outbound mask's word) before it is shown. The messages, after the code:

| Code | When | Message |
|---|---|---|
| `discord-unauthorized` | a 401 on any call | `Discord answered 401 for the bot token: it was reset since it was stored, or it is not a bot's` |
| `discord-no-guild` | the guild call's 404 or 403 above | `<id>: the bot is not in that guild, or it does not exist` |

Observe. The rows; `discord check` for the configured channels alone; `credential list` for which token.
Reproduce. A wrong pick, a missing permission or a venue the sweep did not bind is one line: `discord list
--guild <id> --kind channel --all --json`. In tests [no-check: written by P44], `go test ./internal/discord
-run 'TestList|TestVenueMark'` feeds the package's fake REST a guild page of 200 and a short one, a guild with
a channel outside any category, a category with two channels, one denied view by an overwrite, a channel
carrying a venue mark, a voice channel, `@everyone`, the bot's managed role, another managed role and an
assignable one, two roles at one position, a channel whose parent is unknown, then a 401 and an unknown
guild; `go test ./internal/cli -run TestDiscordListPrinting` prints a result's rows as text and as JSON, with
`--kind` filtering before the limit and the outcome token `bot`.
Isolation. It only reads, and only what the bot's token may read; it lists no members (that needs a
privileged intent the bot does not ask for) and no message. It may run beside a serving bot, so it reads the
token through the reader's open of the credential store (P41), which removes no temporary file. On a scratch
root it is `start-discord`: the root has no bot-token credential.
