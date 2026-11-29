# Debug interface: setup

This is the setup part of `05-debug-interface.md` and shares its Conventions. The surface is the
companion of ADR 0027, `decisions/0027-setup-commands.md`: the flags, the steps in order, the rerun
rule per key, the refusal table and the owner's texts are there and are not repeated here.

## `broodforge setup`

Drive. `broodforge setup [<step>] [--root <path>] [--instance <name>] [--repo <url>] [--project
<id>] [--guild <id>] [--channels yes|no] [--project-channel <id>] [--notice-channel <id>] [--category
<id>] [--ended-category <id>] [--create-role yes|no] [--role <name>] [--role-id <id>] [--engine-path <path>] [--from <export>]
[--discord live|dry-run] [--guided] [--boot yes|no] [--start yes|no] [--check] [--yes] [--wait <seconds>] [--json]` runs the steps in the companion's order (`root`,
`config`, `key`, `engine`, `token`, `application`, `guild`, `channels`, `role`, `git-credential`,
`project`, `defaults`, `check`, `boot`, `start`, `next`; `boot` is `setup boot`'s, `05-debug-interface-setup-boot.md`), one line each: `ok  <step>  <detail>`, `skip  <step>
<already>` or `fix  <step>  <what the owner does>`; `--json` one object each,
`{"result":"ok|skip|fix","step":"<step>","detail":"<text>"}`, the `key` step's object adding
`"key"` and `"path"`, the one print. Every prompt has a flag; `--yes` takes every shown default and
refuses `needs-input-<step>` (`pass --<flag>`) where there is none. The repository question has a
default on a root with no project (`decisions/0027-setup-guided.md`, The practice repository):
Enter, `--repo practice` or `--yes` without `--repo` makes the bare `<root>/projects/practice.git`
with one commit by `Broodforge setup` and clones the canonical from it; the project id is
`practice` unless `--project` gives one, `git-credential` prints `skip  git-credential  practice`,
and nothing leaves the computer. `needs-input-repo` stays for a project file with no `//url` and
no clone. A repository named by a relative path is made absolute against the working directory
before it is cloned or written (a folder named practice is `./practice`). A clone with no commit
on a branch is `fix  project  <name> has no commit on a branch yet; a session needs one to start
from` and `refused-project`, the clone removed. A run against the real Discord refuses a root
inside the OS temporary directory before anything is made: `fix  root  <root> is inside the
temporary folder <temp>`, `refused-root` (the scripted Discord and `--discord dry-run` are
exempt). A new bot token is stored only once Discord accepts it: while Discord does not answer it
is held in memory, and `timeout-token` leaves nothing stored. `setup <step>` runs that step
alone and may replace its keys after `old  <value>` and `new  <value>` records (`--json`:
`{"step":"<step>","old":<value>,"new":<value>}`) and a yes (`--yes` accepts): the only overwrite of
a present key; for `token`, `git-credential` and `key` the values are the credential id and the key
path. A `fix` that needs a hand polls until the step passes or `--wait` (default 900, `0`
unbounded) runs out, `timeout-<step>`. Exit 0 every step `ok` or `skip`; 1 a step failed, its `fix`
line on stdout and one stderr `error: <code>: <message>` from the refusal table (`--json`: the wire
error object); 2 usage. With no `--root` and no `BROODFORGE_ROOT` the default root applies
(`%ProgramData%\Broodforge\<instance>` or `/srv/broodforge/<instance>`, instance `main`). The bot
token is read hidden on a terminal, or from stdin with `--yes` (off a terminal stdin is otherwise the
key's Enter alone, so without `--yes` the token step is `needs-input-token`); with no token stored, the
token step's `fix` line names the Developer Portal steps. A waiting `fix` may add one stderr line
before its poll (`waiting for the bot to join` after the invite; none under `--json`). In the first
run in which every Discord id is present and the role is held, `discord.mode` is switched from
`dry-run` to `live`. The role goes to the guild's `owner_id`, not to whoever runs setup; the `role`
line names it: `ok  role  <name> <role id>  held by <member id>`. `--discord dry-run` (default
`live`) is the development form (companion, The dry-run form; the instance it makes:
`05-debug-interface-dev-instance.md`): no Discord call; `token`, `application` and `guild` print
`skip  <step>  dry-run`; `channels` writes the placeholder channels `100` (harness `fake`) and
`200` (`claude-code`) when the project has none, and `engine.fakeFixtures`; `role` writes the
placeholder role `10` as `trusted` when the list is empty; the `engine` step looks on `PATH` before
the pinned place; `check` has no `discord check` line; `discord.mode` stays `dry-run`; `next` is
the dry-run closing line. On a live root it is refused `live-instance` before anything is written;
another value is a usage error, exit 2; set beside `BROODFORGE_SETUP_FAKE_DISCORD`, `dry-run` wins.
A later run with `--discord live` counts the placeholders as no id and replaces them, asking
nothing, so a dry-run root the owner chooses to promote goes live with one more `setup` and no
`mismatch` (the `dev` root itself is never promoted: `05-debug-interface-dev-instance.md`).
The push check (`decisions/0027-setup-guided.md`, The push check; P43): `project`, after a clone it
made and on a present clone, and `check` run `git.PushCheck`, `git push --dry-run` of the default
branch's tip to `refs/heads/broodforge/<instanceName>/setup-check` on the project's remote from the
canonical, the stored git credential passed when the project names one, in the environment that
asks nothing (`05-debug-interface-git.md`, Drive), for every `handoff` value. It writes nothing at
the remote, and cannot see a refusal the remote makes only on receipt. Refused in `project`: `fix
project  the bot cannot push to <remote URL>: <git's line>` and `refused-project`, the clone kept so
the next run meets the check again there; under `--check` the `project` step leaves it to `check`.
In `check`, one line per project whose canonical exists: `ok  check  push  <project id>  ok`, or a
failing `push  <project id>  <git's line>` and `check-failed`; `--check` reads the credential as a
reader (no store write, no sweep), so it still runs beside a bot.
The engine search (`decisions/0027-setup-guided.md`, The engine; P46): `--engine-path <path>` is judged
alone and never searched past; otherwise the pinned place, `engine.path` and `PATH` (reversed under
`--discord dry-run`), then `claude.exe` and `claude` in `~/.local/bin`. Each candidate is judged by
`spawn.EnginePath`, preflight's engine-path check, whose reason codes are `unset`, `not-absolute`,
`not-exe` (Windows: a launcher, not the `.exe`), `unreadable` and `not-file`; a candidate is passed
over only when nothing is at its path, so one that is there but cannot be read is named. A refused `--engine-path` is `fix  engine  <the check's text>` and `refused-engine`;
nothing found is `fix  engine  install Claude Code`, with `; refused: <the check's text>; ...` naming each
refused candidate, and waits (`timeout-engine`). Guided, no engine found prints `S6.refused` per refused
candidate with a short reason (the record keeps the check's text; `S6.shim` after a `not-exe`), then
waits at `S6.missing`, in a form naming the given path when only a given path was judged: Enter looks
again, judging a given path again, a typed line (quotes stripped, `~` expanded) replaces it, the end of
stdin is `needs-input-engine`; a written engine prints `S6.found`, `S6.version` and `S6.login`. Tests
replace the pinned place through `Env.PinnedEngine`, so a host's pinned engine is never run. `engine.gitBashPath`, when empty, is
written with Git's `bin/bash.exe` one or two directories above the `git` on `PATH`; a miss leaves it
empty. The version rule is unchanged: a rerun reads `--version` and an updated engine is
`mismatch-engine`, lifted by `setup engine`.
The guided run (`decisions/0027-setup-guided.md`, The guided run; the texts by id in `04-ux-setup.md`
and `04-ux-setup-start-and-sign-in.md`, built in `internal/setup/text.go`): a run on a terminal without
`--yes`, or any run with `--guided`, prints 04's prose and step titles and asks its questions on stderr,
the records on stdout unchanged; `--guided` reads the answers from stdin though it is no terminal, one per
line, a hidden answer read plain, and the end of stdin at a question is `needs-input-<step>`; `--guided`
with `--yes`, `--check` or `--json` is a usage error, exit 2. Under `--discord dry-run` or `--json` no
prose is printed. A refusal no step's text covers is followed on stderr, after its `error:` line, by
`S0.failed` naming the step and the log; Ctrl-C ends the run `stopped` with `S0.stopped`. The picks
(companion, The picks): the bot in several servers is a numbered list; a no to creating channels in a
server that has some is followed by four picks (project channel, notice channel, sessions category,
ended-sessions category) from `discord list`'s rows, an entry the bot cannot use shown with what it lacks
and refused with `S5.perms`, `r` reading the list again; a no to creating the role by one pick among the
roles a person can be given, which setup gives to nobody (`ok  role  <name>  <id>`, no holder). The
flags `--project-channel`, `--notice-channel`, `--category`, `--ended-category` take a slot that has no
id yet, before the search by name; under `--yes --channels no` the slots without one are waited for by
name. A flag naming no such text channel or category, a session's own channel, or one the bot cannot use
is `fix  channels  <name>: the bot has no <permissions> there` (or `... is not a text channel of
<server>`) and `refused-channels`; `--role-id` naming a role nobody can be given is `refused-role`. A
leading `~`, `~/` or `~\` of `--root`, `--repo`, `--from` or a typed folder or repository is the home
directory in every shell; a `~` left over (`~user/x`, or no home known) is refused, `refused-root` for
the root and `bad-args` otherwise, as is the home folder itself as the root, never made as a folder.
One id for both the project and the notice channel, or for both categories, set by a flag, a pick or
found by name in the run, is `refused-channels`. A root, or its key file, inside a git working tree is refused at the `root`
step like the temp root: `fix  root  <root> is inside the git working tree <top>` (or `the key file
<path> is ...`) and `refused-root`, nothing made. Every command setup prints for pasting (`next`,
`S1.repo-clone`'s) names the binary and the root with forward slashes, double-quoted when they hold a
space, so it runs as written in Git Bash and cmd, and in PowerShell too unless it opens with a quoted
path, which PowerShell runs only after `& ` (04's `S11.space` says so under such a line).
The start (`decisions/0027-setup-guided.md`, The start; P47): on a root whose `discord.mode` is `live`
the `start` step releases the control address, then starts the installed service (Windows: the task
`Broodforge-<instance>` or `Broodforge` whose action names this root, read with `schtasks.exe /Query
/TN <name> /XML` and started with `/Run`; Linux: `setup boot`'s user unit, `systemctl --user start`, or its
crontab line's action started detached), `ok  start  <task>  <address>`, or else a
detached `<this binary> --root <root> serve`, `ok  start  serving  <address>  pid <n>  <log>` (the log
is `<root>/data/serve.out.log`), and waits on `status` every 200 ms: 60 s to a first answer, 180 s overall while it
answers `starting` and the child lives. A child that exits is `fix  start  the bot did not start:
<the log's first error: line>; its output is <log>` and `refused-start`; a bound passing kills
the detached child, waits for its exit and is `timeout-start` (a service's bot is left alone; through a boot
start of `setup boot`'s form, whose loop writes the same log, the record reads as the detached one's); a task the host will not run is `fix  start  <its line>; start the task from an
elevated shell`. A breakaway the window's job refused adds `warning: this window's job holds the bot;
closing the window may end it` on stderr. `skip  start` otherwise: `dry-run` (the flag, or a root not
`live`, as the scripted Discord leaves it), `--start no`, `no starter` (a test's Env), under `--check`
`serving` or `not running`. `next` says the bot is running after `ok  start`, or under `--check`
after `skip  start  serving`. `setup start` runs the step alone and binds nothing: a bot that answers, `starting` included, is `skip  start
serving  <address>`, exit 0; another setup is `setup-running`.
Observe. `setup --check` prints every step's line, changes nothing, binds nothing, polls nothing,
and exits 1 with `error: check-failed: <steps>` naming the steps that printed `fix`; it is
`(file)` and runs beside a bot. While a setup runs it holds the control address: `status` answers
`config: setup` with `-` for every other line (`status --expect setup` matches), `serve` on the
root fails `start-control`, a second `setup` is `setup-running`. A bot answering at the address is
`running`, with the owner's text. Afterwards `config check` and `config show` read the files setup
wrote, and `credential list` shows the git credential it added by id. The project file keeps the
repository URL as the comment key `//url` of its `repo` object, which config ignores, so a rerun
after a refused clone needs no `--repo`. On a dry-run root, `setup --check` without the flag prints
`fix` for the five Discord steps and no `mismatch` line (the placeholders count as no id), and
`config show --project <id>` shows `100` and `200` under `channels`. Every run that writes appends
its records to `<root>/data/setup.log`, setup's own file, each after a UTC time, the `old` and
`new` records too, the `key` record without the key, and its refusal as `<time>  error  <code>
<message>`; the file is opened once the control address is held, so `--check` and a run refused at
the bind log nothing. It is how an agent reads a run the owner made at his own terminal. The `start`
record is appended after the hold is released, and `setup start` appends its own once it starts a
bot. A bot setup started detached writes its output to `<root>/data/serve.out.log`, appended to on
every start; `status --expect ok` and that file are how an agent reads it afterwards.

Reproduce. Discord without Discord: `BROODFORGE_SETUP_FAKE_DISCORD=<script>` makes the five
Discord steps and `check`'s `discord check` call a scripted Discord in place of the real one, the
script a JSON `discord.FakeScript` (the token it accepts, the application and its flags, the
guilds the bot is in, the guild it joins on the poll after the invite, and the owner's hand steps
after a number of polls); every change is written back to the file, so a rerun sees what the first
run created, and its `calls` list records every write. It is refused `live-instance` on a root whose
`discord.mode` is `live`, and a run on it leaves `discord.mode` `dry-run`.
`bin/broodforge scratch run -- bash tests/repro/setup.sh` drives the steps against it on roots under
a scratch root, the scratch root's `remote/scratch.git` as the repository and a stand-in engine on
`PATH`: a fresh `--yes` run with the token on stdin (the invite and the Manage Roles removal `fix`,
then `ok`; `check`'s `push  scratch  ok` line, no branch written at the remote), the rerun (only `ok` and `skip`, `config/` unchanged, nothing written to Discord),
`--check` on an empty root and on a half-written config, `--yes` without `--repo` making the
practice repository, no secret in any file under the root or in the log, `needs-input-token`
with the portal `fix`, `setup key` on a present key then `key-in-use`, `mismatch-key`, `running`
with a bot on the root, a setup paused at the key (`start-control`, `setup-running`, `status
--expect setup`), `--json`, a server with channels under `--channels no` (`timeout-channels`,
nothing created), two servers without `--guild` (`needs-input-guild`), the bot keeping Manage
Roles (the removal `fix` on two runs), a configured channel gone (`mismatch-channels`), and the
script on a live root (`live-instance`). The dry-run form and the placeholder rule: `bash
tests/repro/dev-instance.sh` (a dry-run root made, driven, rerun, then
turned live against the scripted Discord with `100`, `200` and `10` gone) and `go test
./internal/setup -run 'TestDryRun|TestPlaceholders'`. The Go proofs: `go test ./internal/setup -run
'TestSteps|TestRerun|TestRefusals|TestSingleWriter|TestJSON|TestDiscordSteps|TestRole|TestChannels'`,
`go test ./internal/discord -run 'TestSetupAPI|TestInviteURL|TestFakeSetup'` and `go test
./internal/cli -run TestProofSetup`. The practice repository, the log, the token held, the temp
refusal and a relative repository: `go test ./internal/setup -run
'TestPractice|TestTempRoot|TestTokenHeld|TestLog|TestRepoRelative|TestEmptyCloneRefused'` and `go
test ./internal/git -run TestPracticeCreate`. The push check: `go test ./internal/setup -run TestPushCheck` (an
ssh stand-in that serves the clone and refuses the push: `refused-project` twice, then, allowed, the
stored token reaching it on every check; a remote gone before `--check`: `check-failed`). A guided run is
`setup --guided` with its answers in a file on stdin, one per line (`tests/repro/setup.sh`, 5a: the
practice repository, the token, the four picks and the role pick against a scripted server, then
`--guided --yes` exit 2); the Go proof: `go test ./internal/setup -run
'TestGuided|TestPractice|TestPick|TestTempRoot|TestTokenHeld|TestLog|TestTilde|TestGitTreeRoot'` (the walk
with its texts asserted by their constants and its records equal to a `--yes` run's with the picks' flags,
the rerun records alone, the picks' flags alone, `~`, the git working tree). The engine search: `go test
./internal/setup -run TestEngine` (a stand-in found only in the test's home `.local/bin`; a launcher refused
`not-exe` with `S6.shim`, Enter at `S6.missing` judging the flag's path again and a typed path; a folder given,
`refused-engine`; an updated engine still `mismatch-engine`; `engine.gitBashPath`) and `go test ./internal/spawn -run TestEnginePath` (each reason code).
The start: `go test ./internal/setup -run 'TestStart|TestTaskXMLFromPipe'` (each row of the companion's
table against a stand-in bot, an in-process control server answering `status` by an injectable
clock: a child that exits, none answering at 60 s, `starting` for 65 s then `ok`, `starting` past 180 s,
the host refusing the task; the task's XML as a pipe gives it and as UTF-16) and `go test
./internal/spawn -run TestStartDetached` (the child outlives its starter, its exit arrives on the
channel, its own child shares its hidden console). No test starts a bot through `setup`; the
scripted runs (`tests/repro/setup.sh`, `dev-instance.sh`) stay `dry-run` and print `skip  boot  dry-run` and
`skip  start  dry-run`.

Isolation. No line prints a secret: the key once, in the `key` step's line, never again; the bot
token and the git credential are read hidden or from stdin and stored by id. One secret per
command: the bot token on `setup`'s stdin, the git credential hidden in the interactive run or on
`setup git-credential`'s stdin alone. `setup` binds the control address before its first write and
holds it until exit, so the store keeps one writer (ADR 0022 as amended by ADR 0027); `--check`
binds nothing. A rerun never overwrites a present config key, a valid key file, a stored
credential or a channel or role it found, and never deletes or renames a channel or role. The
Discord steps build their client from the stored token for one step and close it after; the
scripted Discord never runs on a live root.

## `setup login`

The sign-in on a same-account root (`decisions/0027-setup-guided.md`, The sign-in on a same-account root;
04's Step 12; P48). Drive. `broodforge setup login [<credential id>] [--print] [--guided]`, standalone
(the default root applies), holding nothing: a client of the running bot. Guided only, a terminal or
`--guided` with the answers on stdin one per line; off both `error: needs-input-login: run setup login at a
terminal`; the end of stdin at a question is `needs-input-login`; `--json` is a usage error, as are
`--print` without an id and `--print` with `--guided`. On another backend than `same-account` it prints
`fix  login  held` and refuses `refused-login` (P25 adds the service form). With no bot `error:
not-running`, nothing logged. A guided `setup` on a same-account root whose `start` printed `ok` goes on
into it after `next`, Step 12 of 12. The walk: people ready already (a registration whose default
credential is `usable`) one `S10.kept` line each, then `S10.ask` (default yes) or `S10.kept`'s question
(default no); the person (nobody: `10a`, then `S10.noreg`; one: `S10.one`; several: `S10.who`, `r` reads
the list again); that person's credentials that are `usable` or `needs-login` (none: `10b`, then
`S10.nocred`; several: `S10.which`); a `needs-login` subscription whose directory `spawn.OwnsDir` does not
find this account's is refused before anything starts, `error: login-account: <dir> belongs to another
account; sign it in from that account` (an unreadable one names the OS error), as `credential login` is;
otherwise it gets `10c`: `spawn.EngineLogin`,
`<engine.path> auth login` with `CLAUDE_CONFIG_DIR` the credential's directory on three pipes, its output
on stderr as it comes, `S10.code` after a line holding `https://` or 15 s, one line written to its stdin,
ten minutes to its exit; exit 0 is confirmed by `auth status`'s exit code, then `credential.login` with
`done`; a failure is `S10.failed`, Enter to try again; then the default (`register.set-default` when the
default is not usable, `S10.default`; a usable other default kept, `S10.default-kept`) and `S10.done`. With
an id it starts at that credential, no question; an instance credential's id (no user) is `error: bad-kind`.
S10.done and S10.later name the lobby as the run's channels step found it in the guild, else the project
id and the lobby id in the project file. Ctrl-C ends the sign-in's child and waits for it, `stopped`. Every wait takes `s` (`S10.later`, exit 0); a refusal by
the bot is `S10.refused` and Enter reads the lists again; the bot gone is `S10.gone` and the client's
`not-running` or `connection-lost`, exit 1. `--print <id>` runs nothing and prints `sh  <command>` and
`powershell  <command>` as `credential login <id> --print` does. Observe. Records on stdout and appended to
`<root>/data/setup.log`: `login  done|kept|skipped|refused  <credential id or ->  <user id or ->`; then
`credential list` (`usable`), `register list` (the default), `audit --kind credential-login`. Never in
the log or on stdout: the link, the code, the engine's output, a person's name or email. Reproduce. `go
test ./internal/setup -run TestLogin` against a test root's bot serving the real register and credential
handlers, the login stand-in (`internal/tools/loginstandin`) as `engine.path`, stdin a pipe the test
writes between its own acts: each wait, `s` at each, `bad-code`, `standin-no-marker`, an `api-key`, a
removed credential, another account's directory, an instance credential, Ctrl-C during the sign-in, a
stand-in that prints no link (`S10.code` at 15 s on the run's clock), the bot closed, the guided run after
`next` with the lobby renamed in the guild. Isolation. The stand-in signs nothing in;
with the real engine the sign-in is a person's and an agent never runs it.

## `config export`, `config import`, `setup --from`

Drive. `broodforge config export [--out <file>] (file)` writes the root's `config/` as one JSON
document to `--out`, default `<root>/data/config-export.json`, and prints `written  <path>`
(`--json`: `{"path":...,"result":"written"}`); the configuration must load, else `bad-config` as
`config check`. `broodforge config import <file> (file)` writes an export into an empty root's
`config/`, one `written  <path>` per file; a root whose `config/instance.json` exists is
`config-exists`; an export `ParseExport` refuses (below) is `bad-config` naming the file, the part
and the key, before anything is written. `setup --from <file>` reads and checks the export before
the root is resolved (its `instanceName` the shown default for `--instance`). Once the address is
bound it settles the project over the files the import will leave (two or more and no
`--project`: `needs-input-project`, nothing written), copies the file to
`<root>/data/config-export.json` (unless `--from` names that file) and imports it, absent keys
only, `instanceName` set to the run's instance and the empty host-bound keys filled from this
host's templates as each file is written (`credentials.keyFile`, `paths.install`, each project's
`repo.canonical`); `engine.path` is the `engine` step's, the credential ids `token`'s and
`git-credential`'s. The `config` line names the import: `ok  config  imported
config/instance.json; config/projects/<id>.json from <file>`; a present key holding another value
than the export's is kept and named: `...; kept <file> <key> over the export's (setup <step>
replaces a key)`. The `project` step clones every other project whose canonical is missing from
its `repo.//url`, one `project` line each. A refused export is `error: mismatch-config: export
<file> has <part>: <problem>; fix the file or export it again with this version` (interim wording,
the owner's review pending); `--check --from` checks the export and writes nothing. A repository
URL carrying a credential (a password, or any user in an http or https URL) is refused
`bad-args` at `--repo` or the prompt, naming `setup git-credential`.

The export's shape: an object with a `//` comment, `instance` (the instance file as written,
comments kept) and `projects` (each project id to its file as written, comments kept), no other
member. The host-bound keys are present and empty: `""` for `engine.path`, `engine.gitBashPath`,
`credentials.keyFile`, `paths.install`, `discord.botCredentialId`, and per project
`repo.canonical` and `repo.gitCredentialId`; `null` for `engine.fakeFixtures` and
`audit.fileSink`. The project's `repo.//url` travels without its user and password. Everything
else travels, the Discord ids included, so on a second machine with the same application and
guild `application`, `guild`, `channels` and `role` find everything by the imported ids and print
`skip`. `ParseExport` refuses what config would: an unknown key, a duplicate, a wrong type, a
`schemaVersion` other than this binary's (a newer one says so), the values `config check` refuses
that need no host-bound key (`instanceName`, the modes, the ids and role lists, a project id and
its file name), a host-bound key holding a value, and a credential in `repo.//url`. The file
holds no key, no store entry, no token and no credential id; it is not a backup (ADR 0021).

Reproduce. `tests/repro/setup.sh` exports its first root, sets a fresh root up `--from` it with
its own token (the host-bound and secret steps `ok`, the imported ones `skip`, nothing written to
Discord), compares the second root's export with the first's (equal but the instance name), and
shows `config-exists` and `mismatch-config`. The Go proofs: `go test ./internal/config -run
'TestExportRoundTrip|TestExportHoldsNoSecret|TestImportKeepsPresentValues|TestParseExportRefusals'`,
`go test ./internal/setup -run 'TestFrom|TestRepoURLCredentialRefused'` and `go test ./internal/cli -run TestConfigExportImport`.
