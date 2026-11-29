// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import "strings"

// The guided run's texts (docs/design/04-ux-setup.md, 04-ux-setup-start-and-sign-in.md; 04
// below), every text of those files, each constant commented with its 04 id and status as 04
// marks it. A string 04 does not give is marked `not 04:`. A fenced block of
// 04 is kept here as 04 wraps it; a text 04 gives in a table or a sentence is one paragraph,
// wrapped to 78 columns when printed (wrap). A `<...>` value of 04 is a %s or %d here, filled in
// the order 04 names them. The owner's earlier prompts (decisions/0027-setup-commands.md, The
// owner's texts) stay in steps.go and discord.go.

// width is the column a printed paragraph wraps at.
const width = 78

// S0.number, approved 2026-11-25: an answer that is no number of the list nor its letter.
const (
	textNumber  = "Type a number from 1 to %d."
	textNumberR = "Type a number from 1 to %d, or r."
)

// not 04: the wrong answer at an empty list, which takes r alone (S5.nochannel and its kin).
const textOnlyR = "Type r."

// S0.yesno, approved 2026-11-25.
const textYesNo = "Type y or n."

// S0.stopped, approved 2026-11-25: Ctrl-C.
const textStopped = "Stopped. Nothing is half-written. Run the setup again to continue."

// S0.failed, approved 2026-11-26: a step fails for a reason no text below covers, after its
// error line. The step's number, the one line, the log's path.
const textFailed = "Step %d failed: %s. Run the setup again to continue; the log is %s."

// S0.intro, approved 2026-11-26: once, before the run's first step title.
const textIntro = `Broodforge setup: a live Discord bot on this computer

This takes about 25 minutes the first time. You will choose where the bot
keeps its data and which repository sessions work on, create a Discord bot
(or use one you have), give Broodforge its token and add the bot to your
server, where Broodforge makes its own channels and role. Then the setup
starts the bot and takes you through signing in.

Stop at any time with Ctrl-C and run this again: it continues where it
stopped and keeps whatever you have changed by hand.`

// The step title (04, Conventions): a blank line, then `Step <n> of <N>. <title>`.
const textTitle = "Step %d of %d. %s"

// stepTitles are 04's step headings by number, 1 first; 0 is unused.
var stepTitles = []string{"",
	"Where the bot keeps its data",
	"The repository",
	"The key",
	"The engine",
	"The Discord application and its bot token",
	"The server",
	"The channels",
	"The role",
	"The token for pushes, and the repository",
	"Check",
	"Start the bot",
	"Registering and signing in",
}

// S1.ask, approved 2026-11-26, then its two prompts (approved 2026-11-26), each with its default.
const (
	textRootAsk = `Broodforge keeps its configuration, its database and every session's files
in one folder, the root. Each installation also has a short name, the
instance: session branches are named broodforge/<instance>/<session>.
Press Enter to take what is shown.`
	textInstancePrompt = "Instance name"
	textRootPrompt     = "Folder for the root"
)

// S1.temp, approved 2026-11-26: the folder asked for is inside the temp directory; asks again.
const textTemp = "%s is inside the temporary folder %s, which a cleanup may empty. Name another folder."

// S1.gittree, approved 2026-11-27: the root, or the key file beside it, is inside a git
// working tree, where a commit could carry the key or the stored tokens; asks again when the
// folder was asked for. The folder or the key file, the working tree's top.
const (
	textGitTree    = "%s is inside the git working tree %s, where a commit could carry the key or the stored tokens. Name a folder outside it."
	textGitTreeKey = "The key file %s would be inside the git working tree %s, where a commit could carry it. Name another folder for the root, or set credentials.keyFile outside it."
)

// S1.tilde, approved 2026-11-28 (new 2026-11-27): the folder still starts with ~ once a leading ~, ~/ or ~\
// is read as the home folder (~user/x, or ~ where the home folder is unknown); asks again when the
// folder was asked for. The folder as given.
const textTilde = `%s starts with a ~ that the setup cannot read as your home folder: only ~, ~/ or ~\ at the start is. Name the folder in full.`

// S1.home, approved 2026-11-28 (new 2026-11-27): the folder is the home folder itself (--root ~); asks again
// when the folder was asked for. The folder, then it again for the example.
const textHome = "%s is your home folder itself; the root needs a folder of its own, for example %s/broodforge. Name another folder."

// The root step's refusals as records (`fix  root  ...`): the temp one (decisions/
// 0027-setup-guided.md, The guided run), the git working tree's (approved 2026-11-27 with
// S1.gittree), and, approved 2026-11-28 (new 2026-11-27), the ~ left over and the home folder.
const (
	recordTemp       = "%s is inside the temporary folder %s"
	recordGitTree    = "%s is inside the git working tree %s"
	recordGitTreeKey = "the key file %s is inside the git working tree %s"
	recordTilde      = "%s starts with a ~ that names no home folder; name the folder in full"
	recordHome       = "%s is the home folder itself; name a folder inside it"
)

// S1.root, approved 2026-11-26: the root is made. The root; the log's path.
const (
	textRoot    = "Root: %s"
	textRootLog = "What the setup does is logged in %s (never a token or the key)."
)

// S1.repo, approved 2026-11-27 (rewritten from the owner's notes of 2026-11-26): asked only on a root that has no project; Enter
// takes the practice repository. Its prompt is textRepoPrompt with the default.
const textRepoAsk = `Which repository should sessions work on?

Each session works in its own copy of it and, when the session ends, hands
its commits back as a new branch. Press Enter for a practice repository the
setup makes inside the root: nothing leaves this computer. Or name a real
one, by its folder on this computer or by its clone address, which ends in
.git. On GitHub the clone address is under the green "Code" button of the
repository's page, on the "HTTPS" or the "SSH" tab:
https://github.com/<owner>/<name>.git or git@github.com:<owner>/<name>.git.
You can add a real one later by running the setup again with --repo.`

// The prompt after S1.repo, approved 2026-11-27.
const textRepoPrompt = "Repository"

// S1.repo-secret, approved 2026-11-26: the typed address carries a password, or a user part on
// an http or https address; the prompt again.
const textRepoSecret = "That address has a password or token in it. Broodforge would have to keep it in plain text, so it is refused and was not saved anywhere. Name the repository without one; the setup asks for the token separately and stores it encrypted."

// not 04: the project id question when the repository's name gives no valid id (the second
// setup design's wording, kept).
const textProjectID = "Project id (a letter, then letters, digits and -, at most 32):"

// S1.key, approved 2026-11-26: before the key record and the approved pause.
const textKeyAbout = `Broodforge encrypts the tokens it stores with a key it makes now and keeps
in a file outside the root. The key is shown once, on the next line. Keep a
copy in your password manager: if that file is lost, the stored tokens
cannot be read again and each has to be given anew.`

// S6.what, approved 2026-11-26: the engine step's opening, once, when the step prints anything.
const textEngineWhat = `The engine is what does the work in a session: Claude Code, on this
computer. Each person uses their own Claude login or API key, and what a
session uses counts against that person's plan.`

// S6.missing, approved 2026-11-26: no program found; Enter looks again, a typed line is taken
// as --engine-path. The home folder, the install page; its last line is the prompt.
const textEngineMissing = `Claude Code was not found (looked on PATH and in %s/.local/bin).
Install it with the native installer from %s, then press Enter
to look again. Or type the full path of the claude program:`

// not 04: S6.missing's form when only a given path was judged (--engine-path, or a line typed
// at S6.missing), so no search is claimed; Enter judges that path again. The coder's wording
// (P46), approved 2026-11-28. The path, the install page.
const textEngineMissingGiven = `Claude Code was not found at %s.
Install it with the native installer from %s, then press Enter
to look again. Or type the full path of the claude program:`

// installPage is S6.missing's <install page>, the engine's own install page with its native
// installers; checked 2026-11-28 (it answers 200 and has the native installer section).
const installPage = "https://code.claude.com/docs/en/setup"

// not 04: S6.refused's <the check's reason>, one short phrase per spawn.EnginePath reason code,
// and for a program whose --version failed; the record line keeps the check's full text. The
// coder's wording (P46), approved 2026-11-28.
const (
	textReasonUnset       = "no path is given"
	textReasonNotAbsolute = "it is not a full path"
	textReasonNotExe      = "it is not the engine's .exe"
	textReasonAbsent      = "it is not there"
	textReasonUnreadable  = "it cannot be read"
	textReasonNotFile     = "it is not a file"
	textReasonVersion     = "it did not answer --version"
)

// S6.found, approved 2026-11-25 (its question is not asked): a program is found. The version,
// the path.
const textEngineFound = "Found Claude Code %s at %s."

// S6.refused, approved 2026-11-25: the engine-path check refuses a path found or typed. The
// path, the check's reason.
const textEngineRefused = "%s cannot be used: %s."

// S6.shim, approved 2026-11-25: after S6.refused, only for the reason not-exe. The home folder.
const textEngineShim = "Broodforge needs the program file itself, claude.exe, not a launcher script. The native installer puts it in %s/.local/bin."

// S6.version, approved 2026-11-26: the engine is written. The version, then HostCommand.
const textEngineVersion = "Broodforge records the version it was set up with (%s) and will not start when Claude Code has been updated since. After an update, run:  %s setup engine"

// S6.login, approved 2026-11-25: after S6.version.
const textEngineLogin = "Each person also needs a Claude login before their first session; the last step shows how."

// S2.ask, approved 2026-11-25: printed only when no stored token works; its last line is the
// question, default no.
const (
	textAppAsk = `A Discord bot belongs to an application in Discord's Developer Portal.
Broodforge signs in to Discord as that bot.
`
	textAppQuestion = "Do you already have a Discord application and bot for Broodforge? [y/N]:"
)

// S2.have, approved 2026-11-25: on yes.
const textAppHave = "Good. The next step needs its bot token."

// S2.create, approved 2026-11-25: on no, waiting for Enter (its last line).
const (
	textAppCreate = `Create the application:
  1. Open https://discord.com/developers/applications and sign in.
  2. Click "New Application", name it (for example Broodforge), accept the
     terms and click "Create".
`
	textAppCreatePrompt = "Press Enter when the application exists:"
)

// S3.ask, approved 2026-11-25; its last line alone, S3.again, is the prompt after a refused
// paste. textTokenWhere is its part from "Where to get it", which S3.stale's run prints.
const (
	textTokenAbout = `The token is the bot's password: whoever has it can act as your bot.
Broodforge stores it encrypted in the root and uses it only to connect to
Discord. It is never shown again, never written to the configuration or a
log, and what you paste here does not appear on the screen.

`
	textTokenWhere = `Where to get it: Developer Portal, your application, "Bot", "Reset Token",
then "Copy". Discord shows a token only once; resetting makes a new one and
the old one stops working.
`
	textTokenAgain = "Paste the bot token and press Enter (nothing will show):"
)

// The rest of step 5, each approved 2026-11-25 but S3.intent (approved 2026-11-26).
const (
	// S3.shape: the paste is not shaped like a token.
	textTokenShape = `That is not a bot token: a token is three parts joined by dots. Use the "Copy" button under "Reset Token". (The "Client Secret" on the OAuth2 page is something else.)`
	// S3.refused: Discord answers 401.
	textTokenRefused = `Discord refused that token. It was reset after you copied it, or it belongs to another bot. Click "Reset Token" again and paste the new one.`
	// S3.offline: Discord cannot be reached; Enter tries again with the token still held.
	textTokenOffline = "Could not reach Discord: %s. Nothing was stored. Check the connection, then press Enter to try again:"
	// S3.ok: accepted and stored. The bot's name, the application's; the credential id.
	textTokenOK     = `Token accepted: this is the bot "%s" of the application "%s".`
	textTokenStored = "Stored as %s."
	// S3.stale: a rerun, Discord answers 401 for the stored token; S3.ask from "Where to get it"
	// follows.
	textTokenStale = "The stored token no longer works: it was reset in the Developer Portal. The setup replaces it."
	// S3.intent: Discord refuses setup's switch of the message-content flag; it waits.
	textIntentOff = `Message Content Intent is off for "%s" and Discord would not let the setup switch it on. Switch it on yourself: Developer Portal, your application, "Bot", "Privileged Gateway Intents", "Message Content Intent", then "Save Changes". The setup is waiting and goes on by itself.`
)

// not 04: Discord refuses a pasted token with another status than 401.
const textTokenRefusedOther = "Discord refused that token: %s."

// 5d, approved 2026-11-25 with ", which is you" (the same-account form), approved 2026-11-26
// without it and for its heading; before the role question. The account the bot runs as, then
// the clause.
const textRoleWho = `The role that may use the bot

People with this role may start sessions, write in them and answer the
bot's permission questions.

`

// textRoleCareful is 5d's last paragraph, one paragraph wrapped when printed (the account's
// length moves its breaks). The account; ", which is you" or "".
const textRoleCareful = "Be careful who gets it. A session can read and change files and run programs on this computer as %s, the user the bot runs as%s. Broodforge checks what a session does and keeps it to its own copy of the project, but that is a check, not a wall. Give this role only to people you would trust at this keyboard."

const textWhichIsYou = ", which is you"

// The role question asked at step 8, when the bot is in the server already and the invite link is
// behind: the approved question (discord.go, textRoleAsk) without its sentence on the link,
// approved 2026-11-28 (new 2026-11-27). The role's name.
const textRoleAskLater = `Let setup create the role "%s"? [Y/n]`

// S4.none, approved 2026-11-26: the bot is in no server. Its head, then the invite link
// indented, then its fourth paragraph (wrapped when printed; with a yes to the role question
// textNoneManage follows it), then its last line.
const (
	textNoneHead = `The bot "%s" is not in any server yet.

If you have no server for it, make one: in Discord, click the "+" at the
bottom of the server list, "Create My Own", "For me and my friends", name it
and click "Create".

Then add the bot. Open this link, choose the server, click "Continue", then
"Authorize":
`
	textNonePerms  = "The link asks for exactly what Broodforge uses: View Channels, Send Messages, Embed Links, Attach Files, Add Reactions, Read Message History, Manage Messages, Pin Messages, and Manage Channels (it makes its own channels, and a private channel for each session)."
	textNoneManage = " It also asks for Manage Roles, which the setup uses once to make the role and then asks you to remove."
	textNoneWait   = "The setup is waiting; it goes on by itself when the bot has joined."
)

// S4.pick, approved 2026-11-26: the bot is in several servers. Its head, then `  <n>. <server
// name>` each, then the question.
const (
	textPickGuildHead = `The bot "%s" is in:`
	textPickGuild     = "Which server should Broodforge work in?"
)

// S5.what, approved 2026-11-26: before the channels are made or picked.
const textChannelsWhat = `Broodforge works in four places in the server: a project channel (the
lobby, where people start sessions and each session's summary is posted),
a private notice channel for its own news, a category where every session
gets a private channel of its own, and a category where an ended session's
channel waits until it is deleted.`

// S5.makes, approved 2026-11-26: in a server with no channels. The project id twice.
const textChannelsMakes = "It makes them now: Sessions, #%s, #%s-notices and Ended sessions."

// S5.picks, approved 2026-11-26: on no to the channels question.
const textChannelsPicks = "Then pick the ones to use."

// The four picks' explanations, approved 2026-11-26 (the sessions category's second sentence
// and the ended-sessions one among them).
const (
	textPickLobby = `The project channel

This is the lobby. People start sessions here, with a button or /session
start, and each session's summary is posted here when it ends. Pick a text
channel that the people who may use the bot can see.`
	textPickNotice = `The notice channel

Broodforge posts its own news here: a line each time the bot starts, and
problems such as a configuration it could not load. It is for whoever runs
the bot, so a channel only you can see is fine.`
	textPickSessions = `The sessions category

Every session gets a private channel of its own, created in this category.
When the session ends, the channel moves to the ended-sessions category.`
	textPickEnded = `The ended-sessions category

An ended session's channel waits here until it is deleted. Pick another
category than the sessions one.`
)

// not 04: the ended-sessions pick naming the sessions category (the explanation's own sentence),
// and the notice pick naming the project channel.
const (
	textPickEndedSame  = "Pick another category than the sessions one."
	textPickNoticeSame = "Pick another channel than the project channel."
)

// not 04: the channels step's refusal of one channel or category for two slots, by flag or by
// name. The id.
const (
	recordSameChannel  = "the project channel and the notice channel are both %s; they must differ"
	recordSameCategory = "the sessions and the ended-sessions categories are both %s; they must differ"
)

// The picks' heads, approved 2026-11-26, and prompts: the first three approved 2026-11-25,
// the ended-sessions one approved 2026-11-26. A list's entries: `  <n>. #<name>` with ` (in
// <category>)`, an entry the bot cannot use followed by textCannotUse, and last textReadAgain.
const (
	textHeadChannels   = "Text channels of %s:"
	textHeadCategories = "Categories of %s:"
	textPromptLobby    = "Project channel:"
	textPromptNotice   = "Notice channel:"
	textPromptSessions = "Sessions category:"
	textPromptEnded    = "Ended-sessions category:"
	textCannotUse      = "the bot cannot use it: no %s"
	textReadAgain      = "  r. Read the list again"
)

// The picks' answers, each approved 2026-11-25.
const (
	// S5.perms: a pick the bot cannot use; the list again. The name, the permissions, the bot's
	// role, the permissions.
	textPickPerms = `The bot cannot use %s for this yet: it has no %s there. In Discord: right-click it, "Edit Channel" (or "Edit Category"), "Permissions", add the role "%s" and allow %s. Then type r.`
	// S5.nochannel: no text channel listed.
	textNoChannel = `%s has no text channel to pick. Create one (beside "Text Channels" click "+", choose "Text"), then type r.`
	// S5.nocategory: no category.
	textNoCategory = `%s has no category. Create one (right-click the channel list, "Create Category"), then type r.`
	// S5.norole: no role that can be given to people.
	textNoRole = `%s has no role you can give to people. Create one (the server's name, "Server Settings", "Roles", "Create Role"), then type r.`
	// S5.hold: after the role pick.
	textRoleHold = `Hold this role yourself, or the bot will refuse you: "Server Settings", "Members", the "+" beside your name.`
)

// Step 8's pick, approved 2026-11-25: its head and prompt.
const (
	textHeadRoles  = "Roles of %s:"
	textPromptRole = "Role:"
)

// S1.token, approved 2026-11-27 (rewritten from the owner's notes of 2026-11-26): before the approved prompt for the git
// credential (gitCredentialPrompt), not for the practice repository. The repository URL.
const textPushToken = `The bot pushes each session's branch to %s.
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
  - Click "Generate token" and copy it.`

// S1.repo-ok, approved 2026-11-26: after the clone and the push check, its first line, then one
// second line by case.
const (
	textRepoOK         = "Repository: %s, branch %s, from %s."
	textRepoOKPractice = "Repository: the practice repository, %s."
	// The instance name, in each.
	textRepoOKPracticeNext = "Each session's branch appears there as broodforge/%s/<session>; nothing leaves this computer."
	textRepoOKFolder       = "Each session's branch appears in that folder's repository as broodforge/%s/<session>; nothing is pushed further."
	textRepoOKAddress      = "Each session's branch is pushed there as broodforge/%s/<session>. Before a session starts, the bot fetches the newest commits itself."
	textRepoOKGitHub       = "On GitHub the bot also opens a pull request for the branch."
)

// The project step's refusals, each approved 2026-11-26 but S1.repo-ssh (approved 2026-11-25).
// S1.repo-empty is the record itself (steps.go, emptyClone), so it is not printed again.
const (
	// S1.repo-clone: what was named, git's line, the host command.
	textRepoClone = "Could not clone %s: %s. The bot runs git without asking anything. A private repository over https needs a token: run  %s setup git-credential  and then the setup again."
	// S1.repo-push: the remote is not an https address. The origin, git's line.
	textRepoPush = "The bot cannot push to %s: %s. Give this computer's account write access (for GitHub over SSH: its key must be allowed to push), then run the setup again."
	// S1.repo-push-https: the origin, git's line, the host command.
	textRepoPushHTTPS = "The bot cannot push to %s: %s. Over https the bot uses only the token you gave the setup, never a password saved on this computer. Add or replace the token: run  %s setup git-credential  and then the setup again."
	// S1.repo-ssh: after S1.repo-clone or S1.repo-push on an SSH address. The host.
	textRepoSSH = "Over SSH the bot cannot be asked anything: the key must work without a passphrase being typed (an ssh agent holds it), and the host must already be known to this account. To accept a host's key once, run:  ssh -T git@%s"
)

// S8.ok, approved 2026-11-25: every check line passing.
const textCheckOK = "Everything checks out."

// Step 11, the start: S9.*, each approved 2026-11-26, printed after the start record.
const (
	// S9.live's first paragraph: the bot's name, the server's.
	textStartLive = `The bot is live: "%s" shows online in %s.`
	// S9.live's second paragraph: the host command twice, the log.
	textStartCommands = "  Stop it:         %s stop\n  Start it again:  %s setup start\n  Its output:      %s"
	// S9.live's last paragraph.
	textStartBackground = `It runs in the background and keeps running after you close this window,
until this computer restarts or you stop it.`
	// S9.held, in place of S9.live's last paragraph when the window's job would not let the bot go.
	textStartHeld = `It runs in the background until this computer restarts or you stop it.
This window may be holding it: if the bot stops when you close the window,
start it again from a window you keep open.`
	// S9.task, in place of S9.live's last two paragraphs when an installed task or unit started
	// it: its commands (the host command twice), then its last paragraph, the task or unit, wrapped.
	textStartTask     = "  Stop it:         %s stop\n  Start it again:  %s setup start"
	textStartTaskRuns = "It runs as %s, which starts it again when this computer restarts."
	// S9.failed, after the fix line: the error line, the log.
	textStartFailed = "The bot did not start: %s. Its output is in %s."
	// S9.job, the text of the warning: line on stderr.
	textStartJob = "this window's job holds the bot; closing the window may end it"
)

// not 04: the coder's wording (P47), approved 2026-11-28.
const (
	// S9.live's first paragraph when the run could not learn the bot's or the server's name.
	textStartLiveUnnamed = "The bot is live: it shows online in Discord."
	// The start record's reason when the bot exited without an error: line: its exit code.
	textStartExited = "it exited with code %d before it answered"
	// The start record's reasons when a bound of the wait passed: the address, the bound in s.
	textStartNoAnswer      = "no answer at %s within %d s"
	textStartStillStarting = "still starting at %s after %d s"
	// Added to a bound's reason when the child could not be ended after it: its pid.
	textStartNotEnded = "; it could not be ended, pid %d"
)

// Step 11, the boot start (boot.go): S11.*, each approved 2026-11-27. A fenced block of 04 is
// kept as 04 wraps it; one holding a value that moves its breaks is split into its paragraphs
// (wrapped when printed) and its indented lines.
const (
	// S11.ask, then its question (default no).
	textBootAsk = `The bot can also start by itself whenever this computer starts, before
anyone logs in, and start again if it stops with an error.
`
	textBootQuestion = "Start the bot when this computer starts? [y/N]:"
	// S11.on, after the ok  boot record: its first paragraph (what, the install folder), its
	// commands (the host command twice), its last paragraph (the host command).
	textBootOn         = "The bot will start with this computer, as %s. It runs its own copy of the program, kept in %s."
	textBootOnCommands = "  How it is doing:  %s setup boot --status\n  Turn this off:    %s setup boot --remove"
	textBootOnUpdate   = "After you update Broodforge, run  %s setup boot  again, then stop the bot and start it."
	// S11.on's <what>, by mechanism: the instance.
	textBootWhatTask    = "the task Broodforge-%s in Task Scheduler"
	textBootWhatSystemd = "the systemd unit broodforge-%s.service"
	textBootWhatCron    = "an @reboot line in your crontab"
	// S11.refused: its paragraph, then its line (the host command).
	textBootRefused = `Not set up: adding the task needs an administrator, and Windows did not
give the permission. To do it later, open a terminal with "Run as
administrator" and run:`
	textBootRefusedLine = "  %s setup boot --register"
	// S11.linger: its paragraph (the user), then its line (the user).
	textBootLinger     = "For now the bot will start when %s logs in, not when this computer starts. To have it start with the computer, an administrator runs once:"
	textBootLingerLine = "  sudo loginctl enable-linger %s"
	// S11.uac: Windows, after a yes, before the prompt the setup raises.
	textBootUAC = `Windows now asks for an administrator's permission to let broodforge.exe make changes to this computer, or for an administrator's password if your account is not one: adding a task that runs at startup needs it. Click "Yes".`
	// S11.space: after S11.refused's line, when the program's path holds a space.
	textBootSpace = "In PowerShell, type & and a space before that line."
	// S11.sudo: Linux, after a yes, before sudo asks in its own words.
	textBootSudo = "Starting before anyone logs in needs an administrator once. sudo may ask for your password now."
	// S11.refreshed: the install folder.
	textBootRefreshed = "The copy the bot starts from, in %s, was updated to this version."
	// S11.nouser: the user twice, the host command.
	textBootNoUser = "systemd does not answer for %s in this terminal (a su or sudo shell has no session of its own). Log in as %s and run:  %s setup boot"
	// S11.none.
	textBootNone = "This computer has neither systemd nor cron, so the setup cannot make the bot start with it."
	// S11.other: the name, that root, the host command on that root.
	textBootOther = "%s already starts the bot of another root, %s. Remove it there first:  %s setup boot --remove"
	// S11.failed: the one line, the host command.
	textBootFailed = "The bot could not be set up to start with this computer: %s. To try again later, run  %s setup boot"
	// S11.notrunning: the host command.
	textBootNotRunning = "It is not running yet. Start it now:  %s setup start"
	// S11.handover: what, the host command twice.
	textBootHandover = "The bot that is running now keeps running as it is. From the next restart of this computer, %s starts it. To hand it over now, run  %s stop  and then  %s setup start"
	// S11.removed: the host command.
	textBootRemoved = "The bot no longer starts with this computer. A bot that is running now keeps running until you stop it:  %s stop"
)

// The boot records' details as the companion words them (decisions/0027-setup-boot.md).
const (
	textBootNotPerson     = "%s cannot hold a boot start"
	textBootNoShare       = "%s/share is missing"
	textBootMissing       = "%s is missing"
	textBootNeither       = "neither systemd nor cron is here"
	textBootNoUserRecord  = "systemd does not answer for %s in this shell"
	textBootNeedsAdmin    = "needs an administrator: %s"
	textBootOtherRecord   = "%s starts %s; remove it there first"
	textBootRemovedRecord = "removed %s  kept %s"
	textBootLingerOff     = "linger is off for %s: %s"
)

// not 04: the coder's wording (P49), pending the owner's review. The boot records' details the
// companion does not word.
const (
	// The account could not be read: the error.
	recordBootAccount = "the account running setup cannot be read: %s"
	// <install> could not be found: the error.
	recordBootInstall = "the folder for the copy cannot be found: %s"
	// This binary's path could not be read: the error.
	recordBootExe = "this program's own path cannot be read: %s"
	// A file could not be written: its path, the error.
	recordBootCopy = "cannot write %s: %s"
	// A Linux form refusing a path: the path, the character, the mechanism.
	textBootChar = "%s holds %s, which the %s form cannot carry"
	// The warning when the PATH is left out: the character, the mechanism.
	textBootPathLeft = "the PATH holds %s, which the %s form cannot carry; it is left out"
	// --register: data/boot-task.xml missing (its path), not a task definition (its path), owned
	// by another (the path, its owner's SID, the principal's), an owner that cannot be read (the
	// path, the error), the command not the install's (the command, the one expected), the file
	// not the definition setup makes (its path).
	textBootNoFile       = "%s is missing; run setup boot first"
	textBootNotDef       = "%s is not a task definition"
	textBootOwner        = "%s is owned by %s, not by %s"
	textBootOwnerUnknown = "the owner of %s cannot be read: %s"
	textBootCommand      = "the command %s is not %s"
	textBootEdited       = "%s is not the definition setup makes for this root"
	// --check: P23's Broodforge naming this root too (the name), a unit not enabled (the name).
	textBootTwice      = "%s and Broodforge both start this root; remove one of them"
	textBootNotEnabled = "%s is not enabled"
	// --status: no bot answers.
	textBootNoAnswer = "no bot answers"
	// The warning when a run cannot refresh the copy of a registered boot start: the reason.
	textBootNotRefreshed = "the copy is not refreshed: %s"
	// --register: the checked definition cannot be put where only administrators can change it:
	// the error.
	textBootNoPrivate = "cannot hand schtasks.exe the checked definition: %s"
)

// Step 12, the sign-in on a same-account root: S10.*, each approved 2026-11-25 as written but
// S10.done, S10.later and S10.gone (approved 2026-11-26). A fenced block of 04 is kept as 04
// wraps it; a block holding a value that moves its breaks is split into its heading, its
// paragraph (wrapped when printed) and its prompt.
const (
	// S10.ask, then its question (default yes).
	textLoginAsk = `The bot is running, but nobody can start a session yet. Each person first
registers in Discord and adds a credential, and a Claude subscription needs
one sign-in on this computer. The setup can take you through yours now.
`
	textLoginAskQuestion = "Do it now? [Y/n]:"
	// S10.register: its heading, its paragraph (the server's name), its prompt.
	textRegisterHead   = "10a. Register"
	textRegister       = "In Discord, in any channel of %s, type /register and fill in the name and email your commits should carry. Only you see the bot's answer."
	textRegisterPrompt = `Press Enter when it says "Registered" (or type s to skip):`
	// S10.credential, then its prompt.
	textCredential = `10b. Your credential

In Discord, type /credential add, give it any label (for example pc), and
choose its kind:
  - "subscription" to use your Claude plan, or
  - "api-key" to use an Anthropic API key; a form opens for the key.
`
	textCredentialPrompt = "Press Enter when the bot has answered (or type s to skip):"
	// S10.signin, before what Claude Code prints; S10.code, once its link has gone by.
	textSignin = `10c. Sign in to Claude

Claude Code prints a sign-in link below. Open it in a browser, sign in with
the Claude account these sessions should use, and copy the code it shows.
If this is someone else's credential, send them the link and paste the code
they send back.`
	textCode = "Paste the code and press Enter:"
	// S10.done (approved 2026-11-26): the git name, the project channel's name, the host command,
	// the project channel's id, the host command.
	textLoginDone = `%s is ready: in #%s, type /session start.

For a "Start session" button there, run once:
  %s panel post %s

Other people do the same in Discord: /register, then /credential add; the
first credential a person adds becomes the one their sessions use. To
finish someone's subscription sign-in, run this while the bot is running:
  %s setup login`
	// S10.later (approved 2026-11-26): the host command, the project channel's name, the host
	// command, the project channel's id.
	textLoginLater = `Skipped. Until someone has registered and has a usable credential, nobody
can start a session. To do it later, run this while the bot is running:
  %s setup login

For a "Start session" button in #%s, run once while the bot
is running:
  %s panel post %s`
	// S10.noreg: Enter at 10a and still nobody is registered.
	textNoReg = "No registration has arrived yet. Check that the bot answered you in Discord, then press Enter (or type s to skip):"
	// S10.one: the git name, the user id.
	textOne = "Registered: %s (Discord user %s). Is this you? [Y/n]:"
	// S10.who: its head, an entry (the git name, the user id), its prompt.
	textWhoHead   = "Registered people:"
	textWhoEntry  = "%s   (Discord user %s)"
	textWhoPrompt = "Who is signing in?"
	// S10.nocred: the git name.
	textNoCred = "%s has no credential yet. Add one in Discord, then press Enter (or type s to skip):"
	// S10.which: its head (the git name), an entry (the id, the kind, the label, the status), its
	// prompt.
	textWhichHead   = "Credentials of %s:"
	textWhichEntry  = `%s   %s, "%s", %s`
	textWhichPrompt = "Which one?"
	// S10.signedin: the credential id.
	textSignedIn = "Signed in. %s is ready to use."
	// S10.failed: the one line.
	textSignInFailed = "The sign-in did not finish: %s. Press Enter to try again (or type s to skip):"
	// S10.default: the git name, the credential id.
	textDefault = "Sessions %s starts will use %s."
	// S10.default-kept: the git name, the other credential id.
	textDefaultKept = "%s's sessions keep using %s; /credential default in Discord changes that."
	// S10.kept: one line per person ready already (the git name, the credential id), then the
	// question in place of S10.ask (default no).
	textKept         = "kept (%s: %s)"
	textKeptQuestion = "Take someone else through it now? [y/N]:"
	// S10.refused: the bot's message, the credential id.
	textLoginRefused = "The bot refused: %s. Nothing was recorded for %s. Press Enter to choose again (or type s to skip):"
	// S10.gone (approved 2026-11-26): the host command twice.
	textLoginGone = "The bot stopped answering, so this step cannot go on. Start it with  %s setup start  and then run  %s setup login"
)

// not 04: the coder's wording (P48), approved 2026-11-28.
const (
	// S10.register's <server name> when the run has not learned it (setup login alone asks
	// Discord nothing).
	textServerUnknown = "your server"
	// S10.done's and S10.later's <project channel id> when no project names a lobby, and its
	// <project channel> (the name, after the #) when the root has no project.
	textLobbyUnknown     = "<project channel id>"
	textLobbyNameUnknown = "project"
	// setup login <id> naming an instance credential (the bot token, a project's git credential):
	// its id.
	textInstanceCredential = "%s is an instance credential; it has no sign-in"
	// S10.failed's <one line>, by how the sign-in ended: the exit code; exit 0 with auth status
	// failing; the ten-minute bound; a child that could not start (its error).
	textSignInExit     = "Claude Code exited %s"
	textSignInStatus   = "Claude Code exited 0 but does not report a sign-in"
	textSignInTimeout  = "Claude Code did not finish within 10 minutes"
	textSignInNotStart = "Claude Code could not start (%s)"
)

// login-account's text is spawn.CheckLogin's, shared with credential login.

// wrap folds text to width columns at spaces, paragraph by paragraph (a paragraph is a line of
// text; a blank line is kept). A command set off by two spaces on each side, as 04 writes
// one inside a sentence, is never broken: it stays whole on one line, the two spaces kept
// around it within the line.
func wrap(text string) string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		out = append(out, wrapLine(para)...)
	}
	return strings.Join(out, "\n")
}

// wrapLine folds one paragraph. Its words are split at single spaces, except that the part
// between two double spaces (a command) is one word joined to its neighbours by two spaces.
func wrapLine(para string) []string {
	if len(para) <= width {
		return []string{para}
	}
	type word struct {
		text string
		sep  string // what joins it to the word before it on a line
	}
	var words []word
	for i, seg := range strings.Split(para, "  ") {
		if i%2 == 1 { // a command
			words = append(words, word{seg, "  "})
			continue
		}
		for j, w := range strings.Fields(seg) {
			sep := " "
			if j == 0 && i > 0 {
				sep = "  "
			}
			words = append(words, word{w, sep})
		}
	}
	var lines []string
	cur := ""
	for _, w := range words {
		switch {
		case cur == "":
			cur = w.text
		case len(cur)+len(w.sep)+len(w.text) <= width:
			cur += w.sep + w.text
		default:
			lines = append(lines, cur)
			cur = w.text
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
