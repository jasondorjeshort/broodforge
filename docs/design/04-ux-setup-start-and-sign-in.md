# UX: the guided setup's role, push token, check, start and first sign-in

Date: 2026-11-25. The second half of `04-ux-setup.md`, split by topic at the size threshold: that file holds
the conventions, the status marks and steps 1 to 7 (the host side and the server); this one holds steps 8 to
12 and the record of what the owner decided and what waits for his review. The surface is
`decisions/0027-setup-guided.md` and, for the boot start, `decisions/0027-setup-boot.md`; the passes are P45
to P48 (`08-implementation-plan-setup-guided.md`) and P49 (`08-implementation-plan-setup-boot.md`).

## Step 8. The role (`role`)

After a yes at step 6, setup makes the role and the records say so; the approved `fix` lines (the removal of
Manage Roles among them) are unchanged. After a no, one pick: head `Roles of <server name>:`, prompt `Role:`
(approved 2026-11-25); `@everyone` and roles that belong to a bot or an integration are not listed. Asked here
because step 6 did not ask it, the role question drops its sentence on the invite link: `Let setup create the
role "<name>"? [Y/n]` (approved 2026-11-28). `--role-id` answers it no, so the invite asks for no Manage Roles.

| Id | Status | When | Text |
|---|---|---|---|
| `S5.norole` | approved 2026-11-25 | no role that can be given to people | `<server name> has no role you can give to people. Create one (the server's name, "Server Settings", "Roles", "Create Role"), then type r.` |
| `S5.hold` | approved 2026-11-25 | after the role pick | `Hold this role yourself, or the bot will refuse you: "Server Settings", "Members", the "+" beside your name.` |

## Step 9. The token for pushes, and the repository (`git-credential`, `project`)

Not printed for the practice repository. `S1.token` (approved 2026-11-27, from his notes), before the approved
prompt `Token for pushes to <repository URL> (not shown; Enter to add later with setup git-credential):`.

```
The bot pushes each session's branch to <repository URL>.
Over https that needs a token, which is stored encrypted like the bot token.
Over SSH, or for a folder on this computer, press Enter: no token is needed
to push. Opening pull requests on GitHub needs one either way: without it a
session's branch is still pushed over SSH, but its pull request is not
opened.

For GitHub, make a fine-grained token for this one repository. Open
https://github.com/settings/personal-access-tokens/new (or: your profile
picture, "Settings", "Developer settings" at the bottom of the sidebar,
"Personal access tokens", "Fine-grained tokens", "Generate new token"):
  - Expiration: a year at most. GitHub allows no longer, and with a longer
    one "Generate token" does nothing you can see.
  - Repository access: "Only select repositories", then this repository.
  - Permissions: "Contents" and "Pull requests", both "Read and write".
    GitHub adds "Metadata" (read-only) by itself. Add "Workflows" only if
    sessions will change files under .github/workflows/.
  - Click "Generate token" and copy it.
```

After the clone and the push check, `S1.repo-ok` (approved 2026-11-26): its first line, then one second line.

```
Repository: <name>, branch <default branch>, from <origin>.
```

| Case | Second line (approved 2026-11-26) |
|---|---|
| the practice repository | `Each session's branch appears there as broodforge/<instance>/<session>; nothing leaves this computer.` (the first line reads `Repository: the practice repository, <root>/projects/practice.git.`) |
| a folder | `Each session's branch appears in that folder's repository as broodforge/<instance>/<session>; nothing is pushed further.` |
| an address | `Each session's branch is pushed there as broodforge/<instance>/<session>. Before a session starts, the bot fetches the newest commits itself.` |
| an address on GitHub with a token stored | the line above, then `On GitHub the bot also opens a pull request for the branch.` |

A refusal ends the run with its `fix` line and `refused-project`; the next run continues from this step.

| Id | Status | When | Text |
|---|---|---|---|
| `S1.repo-clone` | approved 2026-11-26 | the clone fails | `Could not clone <what was named>: <git's line>. The bot runs git without asking anything. A private repository over https needs a token: run  <binary> --root <root> setup git-credential  and then the setup again.` |
| `S1.repo-empty` | approved 2026-11-25 | the clone has no branch with a commit | `<name> has no commit on a branch yet; a session needs one to start from.` |
| `S1.repo-push` | approved 2026-11-26 | the push check is refused and the remote is not an https address | `The bot cannot push to <origin>: <git's line>. Give this computer's account write access (for GitHub over SSH: its key must be allowed to push), then run the setup again.` |
| `S1.repo-push-https` | approved 2026-11-26 | the same refusal on an https address | `The bot cannot push to <origin>: <git's line>. Over https the bot uses only the token you gave the setup, never a password saved on this computer. Add or replace the token: run  <binary> --root <root> setup git-credential  and then the setup again.` |
| `S1.repo-ssh` | approved 2026-11-25 | after `S1.repo-clone` or `S1.repo-push`, when the address is an SSH one | `Over SSH the bot cannot be asked anything: the key must work without a passphrase being typed (an ssh agent holds it), and the host must already be known to this account. To accept a host's key once, run:  ssh -T git@<host>` |

## Step 10. Check (`check`)

The lines `config check`, `spawn preflight`, `discord check` and the push check print are echoed as today.
All passing, `S8.ok` (approved 2026-11-25): `Everything checks out.` A failing line ends the run
`check-failed` as today; the second design's "press Enter to check again" is not offered.

## Step 11. Start the bot (`boot`, `start`)

One question first, on a same-account root that is live and has no boot start yet (`boot`, P49); the step's
title is printed once, above it. The owner, 2026-11-27: it comes before the start, its default is no, and
it is asked again in each later guided run while none is registered, the one question a finished root still
asks, since nothing records a no. `S11.ask` (approved 2026-11-27):

```
The bot can also start by itself whenever this computer starts, before
anyone logs in, and start again if it stops with an error.

Start the bot when this computer starts? [y/N]:
```

`S11.on` (approved 2026-11-27), after the `ok  boot` record. `<what>` is `the task Broodforge-<instance> in Task Scheduler`, `the
systemd unit broodforge-<instance>.service` or `an @reboot line in your crontab`:

```
The bot will start with this computer, as <what>. It runs its own copy of
the program, kept in <install>.

  How it is doing:  <binary> --root <root> setup boot --status
  Turn this off:    <binary> --root <root> setup boot --remove

After you update Broodforge, run  <binary> --root <root> setup boot  again,
then stop the bot and start it.
```

`S11.refused` (approved 2026-11-27), on Windows when the prompt was refused, could not be shown or did not register
the task; the run goes on and starts the bot as below:

```
Not set up: adding the task needs an administrator, and Windows did not
give the permission. To do it later, open a terminal with "Run as
administrator" and run:

  <binary> --root <root> setup boot --register
```

`S11.linger` (approved 2026-11-27), on Linux with systemd when the unit is in place and linger stayed off:

```
For now the bot will start when <user> logs in, not when this computer
starts. To have it start with the computer, an administrator runs once:

  sudo loginctl enable-linger <user>
```

| Id | Status | When | Text |
|---|---|---|---|
| `S11.uac` | approved 2026-11-27 | Windows, after a yes, before the prompt the setup raises | `Windows now asks for an administrator's permission to let broodforge.exe make changes to this computer, or for an administrator's password if your account is not one: adding a task that runs at startup needs it. Click "Yes".` |
| `S11.space` | approved 2026-11-27 | after `S11.refused`'s line, when the program's path holds a space | `In PowerShell, type & and a space before that line.` |
| `S11.sudo` | approved 2026-11-27 | Linux, after a yes, before sudo asks in its own words | `Starting before anyone logs in needs an administrator once. sudo may ask for your password now.` |
| `S11.refreshed` | approved 2026-11-27 | a later run from a newer program, the boot start registered already; no question | `The copy the bot starts from, in <install>, was updated to this version.` |
| `S11.nouser` | approved 2026-11-27 | Linux: systemd does not answer for the account in this terminal | `systemd does not answer for <user> in this terminal (a su or sudo shell has no session of its own). Log in as <user> and run:  <binary> --root <root> setup boot` |
| `S11.none` | approved 2026-11-27 | Linux: neither systemd nor cron | `This computer has neither systemd nor cron, so the setup cannot make the bot start with it.` |
| `S11.other` | approved 2026-11-27 | the name already starts another root | `<name> already starts the bot of another root, <that root>. Remove it there first:  <binary> --root <that root> setup boot --remove` |
| `S11.failed` | approved 2026-11-27 | a yes that could not be carried out for any other reason, after its `skip  boot` record | `The bot could not be set up to start with this computer: <one line>. To try again later, run  <binary> --root <root> setup boot` |
| `S11.notrunning` | approved 2026-11-27 | `setup boot` run alone, after `S11.on`, when no bot answers | `It is not running yet. Start it now:  <binary> --root <root> setup start` |
| `S11.handover` | approved 2026-11-27 | `setup boot` run alone, after `S11.on`, when a bot answers | `The bot that is running now keeps running as it is. From the next restart of this computer, <what> starts it. To hand it over now, run  <binary> --root <root> stop  and then  <binary> --root <root> setup start` |
| `S11.removed` | approved 2026-11-27 | `setup boot --remove` | `The bot no longer starts with this computer. A bot that is running now keeps running until you stop it:  <binary> --root <root> stop` |

The start itself has no question (the owner, 2026-11-25: the bot is always started in the background at the
end; `--start no` is for scripts); after a yes above it is started through the boot start and `S9.task`
follows. `S9.live` (approved 2026-11-26), after the `ok  start` record, when setup started the bot itself:

```
The bot is live: "<bot name>" shows online in <server name>.

  Stop it:         <binary> --root <root> stop
  Start it again:  <binary> --root <root> setup start
  Its output:      <root>/data/serve.out.log

It runs in the background and keeps running after you close this window,
until this computer restarts or you stop it.
```

`S9.held` (approved 2026-11-26), in place of `S9.live`'s last paragraph when the window's job would not let the
bot go (the `S9.job` warning is printed with it), since the bot may then end with the window:

```
It runs in the background until this computer restarts or you stop it.
This window may be holding it: if the bot stops when you close the window,
start it again from a window you keep open.
```

`S9.task` (approved 2026-11-26), in place of `S9.live`'s last two paragraphs when an installed task or unit started it:

```
  Stop it:         <binary> --root <root> stop
  Start it again:  <binary> --root <root> setup start

It runs as <task or unit>, which starts it again when this computer
restarts.
```

| Id | Status | When | Text |
|---|---|---|---|
| `S9.failed` | approved 2026-11-26 | the bot exits, or is not serving when the wait runs out (60 s to a first answer, 180 s overall), after the `fix  start` line | `The bot did not start: <the error line>. Its output is in <root>/data/serve.out.log.` |
| `S9.job` | approved 2026-11-26 | the window's job refused to let the bot go; a `warning:` line on stderr | `this window's job holds the bot; closing the window may end it` |

Then the `next` record, with the approved closing text "the bot is running. In Discord: /register, then
/credential add kind:subscription; then here: broodforge setup login <credential id>"; with `--start no`, the
approved "Setup done. Nothing is running yet: start the bot with <path> serve, ...".

## Step 12. Registering and signing in (`setup login` on a same-account root)

Printed by a guided `setup` after `next` when it started the bot, and by `setup login` run alone while the
bot runs. People who are ready already are printed first, one `S10.kept` line each; then `S10.ask` when
nobody is ready, or `S10.kept`'s question when somebody is. Every wait takes `s` to skip, which prints
`S10.later`; a part already done for the person is passed over without a word. Signing in for someone else,
the owner passing the link and the code, is allowed by ADR 0020's amendment of 2026-11-25. Every text of
this step is approved 2026-11-25 as written but for `S10.done`, `S10.later` and `S10.gone`, whose commands
changed; the second design's fake-engine variant of `10b` is not printed (a live root runs Claude Code).

`S10.ask`:

```
The bot is running, but nobody can start a session yet. Each person first
registers in Discord and adds a credential, and a Claude subscription needs
one sign-in on this computer. The setup can take you through yours now.

Do it now? [Y/n]:
```

`S10.register`, when nobody is registered; `S10.credential`, when the person has no credential that is usable
or waiting for its sign-in:

```
10a. Register

In Discord, in any channel of <server name>, type /register and fill in the
name and email your commits should carry. Only you see the bot's answer.

Press Enter when it says "Registered" (or type s to skip):
```

```
10b. Your credential

In Discord, type /credential add, give it any label (for example pc), and
choose its kind:
  - "subscription" to use your Claude plan, or
  - "api-key" to use an Anthropic API key; a form opens for the key.

Press Enter when the bot has answered (or type s to skip):
```

`S10.signin`, for a subscription that waits for its sign-in; then what Claude Code prints is shown as it
comes, and once its link has gone by, the prompt `S10.code`: `Paste the code and press Enter:`

```
10c. Sign in to Claude

Claude Code prints a sign-in link below. Open it in a browser, sign in with
the Claude account these sessions should use, and copy the code it shows.
If this is someone else's credential, send them the link and paste the code
they send back.
```

`S10.done` (approved 2026-11-26), when the person has a usable default credential:

```
<git name> is ready: in #<project channel>, type /session start.

For a "Start session" button there, run once:
  <binary> --root <root> panel post <project channel id>

Other people do the same in Discord: /register, then /credential add; the
first credential a person adds becomes the one their sessions use. To
finish someone's subscription sign-in, run this while the bot is running:
  <binary> --root <root> setup login
```

`S10.later` (approved 2026-11-26), on a skip or on no at either question:

```
Skipped. Until someone has registered and has a usable credential, nobody
can start a session. To do it later, run this while the bot is running:
  <binary> --root <root> setup login

For a "Start session" button in #<project channel>, run once while the bot
is running:
  <binary> --root <root> panel post <project channel id>
```

| Id | When | Text |
|---|---|---|
| `S10.noreg` | Enter at `10a` and still nobody is registered | `No registration has arrived yet. Check that the bot answered you in Discord, then press Enter (or type s to skip):` |
| `S10.one` | one person is registered | `Registered: <git name> (Discord user <user id>). Is this you? [Y/n]:`; on no, `S10.register` again |
| `S10.who` | several are registered: a list of `<git name>   (Discord user <user id>)`, ending `  r. Read the list again` | head `Registered people:`, prompt `Who is signing in?` |
| `S10.nocred` | Enter at `10b` and still no credential | `<git name> has no credential yet. Add one in Discord, then press Enter (or type s to skip):` |
| `S10.which` | several credentials could serve: a list of `<credential id>   <kind>, "<label>", <status>` ending `  r. Read the list again` | head `Credentials of <git name>:`, prompt `Which one?` |
| `S10.signedin` | the sign-in ended well and the bot recorded it | `Signed in. <credential id> is ready to use.` |
| `S10.failed` | the sign-in ended badly, or Claude Code does not report a login afterwards | `The sign-in did not finish: <one line>. Press Enter to try again (or type s to skip):` |
| `S10.default` | the setup made the credential the person's default | `Sessions <git name> starts will use <credential id>.` |
| `S10.default-kept` | another usable credential is already the default | `<git name>'s sessions keep using <other credential id>; /credential default in Discord changes that.` |
| `S10.kept` | people who are ready already: one line each, first; the question in place of `S10.ask` | `kept (<git name>: <credential id>)` then `Take someone else through it now? [y/N]:` |
| `S10.refused` | the bot refuses to record the sign-in or to set the default; the lists are read again | `The bot refused: <its message>. Nothing was recorded for <credential id>. Press Enter to choose again (or type s to skip):` |
| `S10.gone` (approved 2026-11-26) | the bot stops answering during the step | `The bot stopped answering, so this step cannot go on. Start it with  <binary> --root <root> setup start  and then run  <binary> --root <root> setup login` |

## The owner's record

2026-11-24 and 2026-11-25, for the second setup design: the flow guided and numbered; nine answers and the
texts approved, among them the stronger warning at the role, the first sign-in guided and skippable, the
panel command printed and none posted, the notice channel required
(`../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md` has the list and what each met here).

2026-11-25, for this command, after that finding's comparison: channels and role created by name as before,
picked from lists where he declines the create; the guided prose wraps this command's steps, the texts that fit
kept as approved; the mode not asked (`prompt`, ADR 0027 Decision 2); a practice repository the repository
question's default; the bot always started in the background at the end; ADR 0020's relay hold lifted for the host.

2026-11-27, for the boot start: under his own account now, the `broodforge` account the later route; the
setup raises the administrator prompt itself and prints the line when it is refused or cannot be shown;
systemd on Linux, cron where there is none; the question's default is no, it is asked again in each run and
comes before the start; a boot-started bot lifts the engine pin by itself once after an update. He accepted
ADR 0022's Windows gap for it and approved every `S11` text's wording on 2026-11-27.

2026-11-26: he approved every text then pending (`approved 2026-11-26`); 2026-11-27, `S1.repo` and `S1.token`,
rewritten from his notes after his first guided run, and `S1.gittree` (`approved 2026-11-27`). Not carried
from the second design (ADR 0027's amendment of 2026-11-25 says why): the engine question and the fake engine's
texts, the mode question, the review before the write, `S2.intent`, `S4.needs`, `S1.found`, `S1.running`,
`S1.repo-other`, the start question, the check's "press Enter to check again", and every "kept" line.
