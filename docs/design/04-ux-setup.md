# UX: the guided setup in the terminal

Date: 2026-11-25. A sibling of `04-ux.md`, which is Discord's wording; this is what `broodforge setup` prints
in a guided run (`decisions/0027-setup-guided.md`, The guided run): the conventions and steps 1 to 7 here,
steps 8 to 12 and the record of what the owner approved in `04-ux-setup-start-and-sign-in.md`. Built by P45 to
P48 (`08-implementation-plan-setup-guided.md`).

Status of each text, marked where it stands. `approved 2026-11-25`: the owner approved it that day for the
second setup design (`../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md`) and it is printed as
he approved it. `approved 2026-11-26`: written for this command's steps, or new, and approved by the owner that
day with every text then pending. `approved 2026-11-27`: rewritten from his notes after his first guided run,
or new then, and approved that day. `approved 2026-11-28`: the texts then pending, approved as printed. `pending`:
new since, waiting for his review; the code prints it meanwhile. A prompt line the owner approved earlier for
`setup` (the key's pause, the role and channels questions, the token for pushes, the closing lines) is `decisions/0027-setup-commands.md`'s (The owner's texts), named, not repeated.

Conventions. A fenced block is printed exactly as written, wrapped by hand to 78 columns; a text given in a
table or a sentence is one paragraph, wrapped the same way when printed; `<...>` is a value filled in. Each
text has an id (`S3.ask`) that `internal/setup/text.go` cites; the ids are labels
kept from the second design so its approval can be traced, not step numbers. A string the code needs and
these files do not give is marked `not 04:` there. Prose and prompts go where questions go, to stderr; the
records (`ok`, `skip`, `fix`) stay on stdout as they are. A step that asks or explains opens with a blank
line, `Step <n> of <N>. <title>` and a blank line, `<N>` being 12 on a same-account root and 11 elsewhere; a
step whose record is `skip` prints nothing but that record, and `S8.ok` closes only a run that titled a step,
so a rerun on a finished root is records alone. `[Y/n]` and
`[y/N]` take Enter as the capital and accept `y`, `yes`, `n`, `no` in any case; a list takes a number, Enter
for a bracketed default when one is shown, and `r` (read the list again) where the list shows it. A wrong
answer gets `S0.number` or `S0.yesno` and the same prompt again. Where a step waits for something done in
Discord, setup polls as it does today and goes on by itself; no text asks for Enter there. The labels of
Discord's portal and client are quoted as its pages show them; P45's coder reads them off the pages on the day.

| Id | Status | When | Text |
|---|---|---|---|
| `S0.number` | approved 2026-11-25 | an answer that is no number of the list nor its letter | `Type a number from 1 to <n>.`, or `Type a number from 1 to <n>, or r.` where the list shows `r` |
| `S0.yesno` | approved 2026-11-25 | an answer that is neither yes nor no | `Type y or n.` |
| `S0.stopped` | approved 2026-11-25 | Ctrl-C | `Stopped. Nothing is half-written. Run the setup again to continue.` |
| `S0.failed` | approved 2026-11-26 | a step fails for a reason no text below covers, after its `error:` line | `Step <n> failed: <one line>. Run the setup again to continue; the log is <root>/data/setup.log.` |

`S0.intro`, once, before the run's first step title (approved 2026-11-26):

```
Broodforge setup: a live Discord bot on this computer

This takes about 25 minutes the first time. You will choose where the bot
keeps its data and which repository sessions work on, create a Discord bot
(or use one you have), give Broodforge its token and add the bot to your
server, where Broodforge makes its own channels and role. Then the setup
starts the bot and takes you through signing in.

Stop at any time with Ctrl-C and run this again: it continues where it
stopped and keeps whatever you have changed by hand.
```

## Step 1. Where the bot keeps its data (`root`)

`S1.ask` (approved 2026-11-26), then the two prompts, each with its default in brackets: `Instance name [main]:` and
`Folder for the root [<default root>]:` (approved 2026-11-26).

```
Broodforge keeps its configuration, its database and every session's files
in one folder, the root. Each installation also has a short name, the
instance: session branches are named broodforge/<instance>/<session>.
Press Enter to take what is shown.
```

| Id | Status | When | Text |
|---|---|---|---|
| `S1.temp` | approved 2026-11-26 | the folder is inside the temp directory; asks again | `<folder> is inside the temporary folder <temp>, which a cleanup may empty. Name another folder.` |
| `S1.root` | approved 2026-11-26 | the root is made | `Root: <root>` then `What the setup does is logged in <root>/data/setup.log (never a token or the key).` |
| `S1.gittree` | approved 2026-11-27 | the folder, or its key file, is inside a git working tree (a `.git` in it or above), where a commit could carry the key; the record is `fix  root  <root> is inside the git working tree <top>`, or `the key file <path> is ...`; guided, asks again | `<folder> is inside the git working tree <top>, where a commit could carry the key or the stored tokens. Name a folder outside it.`; for the key file, `The key file <path> would be inside the git working tree <top>, where a commit could carry it. Name another folder for the root, or set credentials.keyFile outside it.` |
| `S1.tilde`, `S1.home` | approved 2026-11-28 | the folder still starts with `~` once a leading `~`, `~/` or `~\` is read as the home folder (`~user/x`, or no home known), or is the home folder itself; records `fix  root  <folder> starts with a ~ that names no home folder; name the folder in full` and `fix  root  <folder> is the home folder itself; name a folder inside it`; guided, asks again | `<folder> starts with a ~ that the setup cannot read as your home folder: only ~, ~/ or ~\ at the start is. Name the folder in full.`; `<folder> is your home folder itself; the root needs a folder of its own, for example <folder>/broodforge. Name another folder.` |

## Step 2. The repository (`config`)

`S1.repo` (approved 2026-11-27, from his notes: the address ends in `.git`, and where GitHub shows it), asked
only on a root that has no project; Enter takes the practice repository:

```
Which repository should sessions work on?

Each session works in its own copy of it and, when the session ends, hands
its commits back as a new branch. Press Enter for a practice repository the
setup makes inside the root: nothing leaves this computer. Or name a real
one, by its folder on this computer or by its clone address, which ends in
.git. On GitHub the clone address is under the green "Code" button of the
repository's page, on the "HTTPS" or the "SSH" tab:
https://github.com/<owner>/<name>.git or git@github.com:<owner>/<name>.git.
You can add a real one later by running the setup again with --repo.

Repository [practice]:
```

`S1.repo-secret` (approved 2026-11-26), when the typed address carries a password, or a user part on an http or https
address; the address is never shown or kept; the prompt again: `That address has a password or token in it.
Broodforge would have to keep it in plain text, so it is refused and was not saved anywhere. Name the
repository without one; the setup asks for the token separately and stores it encrypted.`

What the clone and the push check print is in the sibling (Step 9), where `project` runs.

## Step 3. The key (`key`)

`S1.key` (approved 2026-11-26), before the `ok  key  <hex>  <path>` record and the approved pause, "Copy the key
into your password manager, then press Enter.":

```
Broodforge encrypts the tokens it stores with a key it makes now and keeps
in a file outside the root. The key is shown once, on the next line. Keep a
copy in your password manager: if that file is lost, the stored tokens
cannot be read again and each has to be given anew.
```

## Step 4. The engine (`engine`)

`S6.what` (approved 2026-11-26; the first item of the second design's engine question, which is not asked here: a live
root runs Claude Code, and the fake engine is the dry-run form's):

```
The engine is what does the work in a session: Claude Code, on this
computer. Each person uses their own Claude login or API key, and what a
session uses counts against that person's plan.
```

`S6.missing` (approved 2026-11-26), when no program is found; `<install page>` is the engine's own install page, checked
by the coder on the day; Enter looks again, a typed line is taken as the path:

```
Claude Code was not found (looked on PATH and in <home>/.local/bin).
Install it with the native installer from <install page>, then press Enter
to look again. Or type the full path of the claude program:
```

| Id | Status | When | Text |
|---|---|---|---|
| `S6.found` | approved 2026-11-25 (its question `Use it? [Y/n]:` is not asked) | a program is found | `Found Claude Code <version> at <path>.` |
| `S6.refused` | approved 2026-11-25 | the engine-path check refuses a path found or typed | `<path> cannot be used: <the check's reason>.` |
| `S6.shim` | approved 2026-11-25 | after `S6.refused`, only for the reason `not-exe` | `Broodforge needs the program file itself, claude.exe, not a launcher script. The native installer puts it in <home>/.local/bin.` |
| `S6.version` | approved 2026-11-26 | the engine is written | `Broodforge records the version it was set up with (<version>) and will not start when Claude Code has been updated since. After an update, run:  <binary> --root <root> setup engine` |
| `S6.login` | approved 2026-11-25 | after `S6.version` | `Each person also needs a Claude login before their first session; the last step shows how.` |

## Step 5. The Discord application and its bot token (`token`, `application`)

Printed only when no stored token works. `S2.ask` (approved 2026-11-25):

```
A Discord bot belongs to an application in Discord's Developer Portal.
Broodforge signs in to Discord as that bot.

Do you already have a Discord application and bot for Broodforge? [y/N]:
```

On yes, `S2.have` (approved 2026-11-25): `Good. The next step needs its bot token.` On no, `S2.create`
(approved 2026-11-25), waiting for Enter. The second design's `S2.intent` walk is not printed: setup switches
Message Content on itself, and `S3.intent` below covers a refusal.

```
Create the application:
  1. Open https://discord.com/developers/applications and sign in.
  2. Click "New Application", name it (for example Broodforge), accept the
     terms and click "Create".

Press Enter when the application exists:
```

`S3.ask` (approved 2026-11-25); its last line alone, `S3.again`, is the prompt after a refused paste:

```
The token is the bot's password: whoever has it can act as your bot.
Broodforge stores it encrypted in the root and uses it only to connect to
Discord. It is never shown again, never written to the configuration or a
log, and what you paste here does not appear on the screen.

Where to get it: Developer Portal, your application, "Bot", "Reset Token",
then "Copy". Discord shows a token only once; resetting makes a new one and
the old one stops working.

Paste the bot token and press Enter (nothing will show):
```

| Id | Status | When | Text |
|---|---|---|---|
| `S3.shape` | approved 2026-11-25 | the paste is not shaped like a token | `That is not a bot token: a token is three parts joined by dots. Use the "Copy" button under "Reset Token". (The "Client Secret" on the OAuth2 page is something else.)` |
| `S3.refused` | approved 2026-11-25 | Discord answers 401 | `Discord refused that token. It was reset after you copied it, or it belongs to another bot. Click "Reset Token" again and paste the new one.` |
| `S3.offline` | approved 2026-11-25 | Discord cannot be reached; Enter tries again with the token still held | `Could not reach Discord: <one line>. Nothing was stored. Check the connection, then press Enter to try again:` |
| `S3.ok` | approved 2026-11-25 | accepted and stored | `Token accepted: this is the bot "<bot name>" of the application "<application name>".` then `Stored as <credential id>.` |
| `S3.stale` | approved 2026-11-25 | a rerun, Discord answers 401 for the stored token; `S3.ask` from "Where to get it" follows | `The stored token no longer works: it was reset in the Developer Portal. The setup replaces it.` |
| `S3.intent` | approved 2026-11-26 (it waits; no Enter) | Discord refuses setup's switch of the message-content flag | `Message Content Intent is off for "<application name>" and Discord would not let the setup switch it on. Switch it on yourself: Developer Portal, your application, "Bot", "Privileged Gateway Intents", "Message Content Intent", then "Save Changes". The setup is waiting and goes on by itself.` |

## Step 6. The server (`guild`)

The role comes first, because the answer decides what the invite link asks for. `5d` (approved 2026-11-25 with
`, which is you`; approved 2026-11-26 without that clause, the form printed when the backend is not `same-account`,
and for its heading, which loses the `5d.` prefix); `<account>` is the account the bot runs as. After it,
the approved question `Let setup create the role "Trusted"? ... [Y/n]`.

```
The role that may use the bot

People with this role may start sessions, write in them and answer the
bot's permission questions.

Be careful who gets it. A session can read and change files and run
programs on this computer as <account>, the user the bot runs as, which is
you. Broodforge checks what a session does and keeps it to its own copy of
the project, but that is a check, not a wall. Give this role only to people
you would trust at this keyboard.
```

`S4.none` (approved 2026-11-26), when the bot is in no server; with a yes to the role question its fourth paragraph ends
`... for each session). It also asks for Manage Roles, which the setup uses once to make the role and then
asks you to remove.`

```
The bot "<bot name>" is not in any server yet.

If you have no server for it, make one: in Discord, click the "+" at the
bottom of the server list, "Create My Own", "For me and my friends", name it
and click "Create".

Then add the bot. Open this link, choose the server, click "Continue", then
"Authorize":

  <invite link>

The link asks for exactly what Broodforge uses: View Channels, Send
Messages, Embed Links, Attach Files, Add Reactions, Read Message History,
Manage Messages, Pin Messages, and Manage Channels (it makes its own
channels, and a private channel for each session).

The setup is waiting; it goes on by itself when the bot has joined.
```

`S4.pick` (approved 2026-11-26: no default, no `a` line), when the bot is in several servers:

```
The bot "<bot name>" is in:
  1. <server name>
  2. <server name>
Which server should Broodforge work in?
```

## Step 7. The channels (`channels`)

`S5.what` (approved 2026-11-26). In a server with no channels it is followed by `S5.makes` (approved 2026-11-26): `It makes
them now: Sessions, #<project id>, #<project id>-notices and Ended sessions.` In a server that has channels,
by the approved question `This server already has channels. Create Sessions, #<project id> and #<project
id>-notices in it? [y/N]`.

```
Broodforge works in four places in the server: a project channel (the
lobby, where people start sessions and each session's summary is posted),
a private notice channel for its own news, a category where every session
gets a private channel of its own, and a category where an ended session's
channel waits until it is deleted.
```

On no, `S5.picks` (approved 2026-11-26), `Then pick the ones to use.`, and four picks, each an explanation, a list
and its prompt. A text channel shows as `#<name>`, with `(in <category>)` when it has one; an entry the bot
cannot use for that purpose stays in the list with `the bot cannot use it: no <permissions>`, the permissions
by Discord's labels (`discord.PermissionLabel`, `View Channels` in the plural); a session's own channel (one
carrying a venue mark) is not listed; every list ends with `  r. Read the list again`. The heads are `Text
channels of <server name>:` and `Categories of <server name>:`; the prompts `Project channel:`, `Notice
channel:`, `Sessions category:` (approved 2026-11-25) and `Ended-sessions category:` (approved 2026-11-26). The
explanations are printed without the second design's `5a.` to `5c.` prefixes (approved 2026-11-26).

```
The project channel

This is the lobby. People start sessions here, with a button or /session
start, and each session's summary is posted here when it ends. Pick a text
channel that the people who may use the bot can see.
```

```
The notice channel

Broodforge posts its own news here: a line each time the bot starts, and
problems such as a configuration it could not load. It is for whoever runs
the bot, so a channel only you can see is fine.
```

The third and the fourth (approved 2026-11-26):

```
The sessions category

Every session gets a private channel of its own, created in this category.
When the session ends, the channel moves to the ended-sessions category.
```

```
The ended-sessions category

An ended session's channel waits here until it is deleted. Pick another
category than the sessions one.
```

| Id | Status | When | Text |
|---|---|---|---|
| `S5.perms` | approved 2026-11-25 | a pick the bot cannot use; the list again | `The bot cannot use <name> for this yet: it has no <permissions> there. In Discord: right-click it, "Edit Channel" (or "Edit Category"), "Permissions", add the role "<the bot's role>" and allow <permissions>. Then type r.` |
| `S5.nochannel` | approved 2026-11-25 | no text channel listed | `<server name> has no text channel to pick. Create one (beside "Text Channels" click "+", choose "Text"), then type r.` |
| `S5.nocategory` | approved 2026-11-25 | no category | `<server name> has no category. Create one (right-click the channel list, "Create Category"), then type r.` |
