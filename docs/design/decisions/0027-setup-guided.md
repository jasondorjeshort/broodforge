# 0027 companion: the guided run, the practice repository, the picks, the push check, the start, the sign-in

Companion to `0027-setup-in-few-steps.md` (Amendments, 2026-11-25) beside `0027-setup-commands.md`, which it
extends and never repeats: the flags, the steps, the rerun rule and the refusal table there stand except
where a section below names the sentence it replaces. Source: the owner's decisions of 2026-11-24 and
2026-11-25 and `../../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md`. The texts a person
reads are `../04-ux-setup.md` and `../04-ux-setup-start-and-sign-in.md` (04 below); the passes are P41 to P48
of `../08-implementation-plan-setup-guided.md`.

## The guided run

`setup` is guided when it would ask today (stdin a terminal, no `--yes`) or when `--guided` is given, whatever
stdin is. `--guided` with `--yes`, `--json` or `--check` is a usage error, exit 2. `--guided` on a pipe is how
an agent or a test drives it: one answer per line in prompt order, a hidden answer read plain, the end of
stdin at a prompt refused `needs-input-<step>` as today. A guided run prints 04's prose and prompts where
questions go today, on stderr; stdout keeps the records, one per step, unchanged. Only the live form is
guided: under `--discord dry-run` no prose is printed. A step whose record is `skip` prints no prose.

Every run that writes, guided or not, appends to `<root>/data/setup.log`: each record after a UTC time, each
refusal as `<time>  error  <code>  <message>`. The file is opened only once the control address is held;
lines from before are kept in memory until then, and a run refused at the bind (`running`,
`setup-running`) logs nothing. It is setup's own append-only file, which `serve` never writes, so the
`start` step's record and `setup login`'s are appended to it after the hold is released, and `setup
start` and `setup login`, which hold nothing, append to it too. The log never holds a secret: the `key` record is logged without its hex, a typed answer is logged as
what it resolved to. It is how an agent reads a run the owner made at his own terminal.

Hidden input is unchanged (the host files' console mode and termios). Where stdin is a pipe from a terminal
emulator the run is not a terminal and every question is `needs-input`; whether Git Bash is such a place is
P45's first owner step, and a `stty` route is added only if it is. `golang.org/x/term` is not added.

A new token is stored only after Discord accepted it. This replaces the comment's rule in
`internal/setup/discord.go` ("A token Discord did not answer for is stored all the same"): while Discord does
not answer, the token is held in memory; guided, 04's `S3.offline` and Enter try again; otherwise the waiting
`fix` polls to `--wait` and `timeout-token` leaves nothing stored. A stored token's rules are unchanged.

A live run against the real Discord refuses a root inside the OS temp directory at the `root` step: `fix
root  <root> is inside the temporary folder <temp>`, then `refused-root`. Inside means `os.SameFile` matches
`os.TempDir()` against the root or an ancestor, the root taken as written and again with every link on
it, a junction included, resolved by hand. The scripted Discord and `--discord dry-run` are exempt, so
scratch roots and tests are untouched.

A run refuses a root inside a git working tree, and a root whose key file would be inside one, at the same
step (2026-11-27, P45's review): `fix  root  <root> is inside the git working tree <top>`, or `fix  root
the key file <path> is inside the git working tree <top>`, then `refused-root`; guided, 04's `S1.gittree`
and the question again. Inside means a `.git` entry, a directory or a worktree's file, in the folder or
one of its ancestors, the folder taken as written and again with every link resolved; it need not exist.
This rule has no exemption, unlike the temporary folder's: it holds under `--discord dry-run` and the
scripted Discord too, because the key and the tokens it seals are the same secrets on every form and a
commit could carry them. A root and its key once landed in a checkout from a `~` no shell had expanded,
hidden there by a `*~` ignore pattern. Scratch roots and the tests' roots are under the OS temp directory,
outside any working tree. As with the temp refusal a run that writes is refused before the bind, so
nothing is made or logged, and `--check` prints the `fix` line at the `root` step.

A leading `~`, `~/` or `~\` names the home directory (2026-11-27, P45's review) in `--root`, `--repo`,
`--from` and every typed path answer, the root's and the repository's: PowerShell and cmd pass it on as
written, and so does bash inside `--root=~/x`, where setup used to make a folder literally named `~`. The
rest of the path is joined to `os.UserHomeDir` in slash form; nothing else is expanded, neither `~name`
nor a `~` further in. Two refusals follow, on every form, dry-run and the scripted Discord included. A
root that is the home directory itself (`--root ~`; the same file, by `os.SameFile`) is refused as the
temp and working-tree cases are, a `fix  root` record, then `refused-root`, guided the question again:
the root's directories would land among the person's own. A path that still starts with `~` after the
expansion (`~name/x`, or a host that cannot say where home is) is never taken as a folder of that name:
as the root it is a `fix  root` record and `refused-root`, as `--repo`, `--from` or a typed repository it
is `bad-args`, guided the question again. The records' details and the guided texts are 04's.

`config.WriteDoc` writes beside the file and renames, so an interrupted run leaves the old file or the new.

## The practice repository

The repository question gains a default, `practice`, replacing the flags table's row "`--repo` ... none ...
`needs-input-repo`" for one case, a root that has no project: Enter at the question, the literal `--repo
practice`, or `--yes` with no `--repo`. A root with one project keeps it and asks nothing, as today.
`needs-input-repo` stays for the other question, the `project` step's on a root whose project file names
no repository and has no clone (`internal/setup/steps.go`, the prompt before the clone): that project has
its id already, and a practice repository under it would be a guess.

A repository named by a relative path is resolved against the working directory to an absolute path before
it is cloned or written as `//url`: today the clone runs in `<root>/projects`, so `./practice` would name
the clone's own destination. A folder named `practice` is therefore given as `./practice`.

Setup then makes a bare repository `<root>/projects/practice.git` with one commit on `main` (a `README`,
its author and its committer both `Broodforge setup <setup@example.com>`, no signing, no hooks, as the
scratch commands commit) and clones the canonical `<root>/projects/practice` from
it with `origin` kept. The project id is `practice` unless `--project` gives one; `name` is the id; `repo`'s
`//url` is the bare repository's path; `forge` is empty; `handoff` is `push`. `git-credential` prints `skip
git-credential  practice` and asks nothing. Nothing leaves the computer. A real repository is added later by
`setup --repo <url>`, a second project, as a second `--repo` adds one today.

## The picks

Rows come from `discord.List` (`../05-debug-interface-discord-list.md`) in process; no new REST call.

- `guild`, the bot in several: a numbered list by name replaces the typed id. `--guild` is unchanged.
- `channels`, the answer no to "This server already has channels ...": guided, four picks from the lists
  (project channel, notice channel, sessions category, ended-sessions category) in place of the wait for
  channels by name. Flags, one per pick: `--project-channel <id>`, `--notice-channel <id>`, `--category
  <id>`, `--ended-category <id>`. Under `--yes --channels no` a flag given is taken and the wait by name
  stays for the rest. A picked id must be in the guild, of the right kind, and `perms:ok` for its use:
  guided, 04's `S5.perms` and the list again; from a flag, `fix  channels  <name>: the bot has no
  <permissions> there`, then `refused-channels`. The ids are written as the create branch writes them.
- `role`, the answer no to "Let setup create the role ...": guided, one pick among the `assignable` roles in
  place of the wait for a role by name; flag `--role-id <id>`; under `--yes --create-role no` without the
  flag the wait by name stays. Setup gives a picked role to nobody; 04's `S5.hold` says so.

The rerun rule is unchanged: a configured id present in the guild is `skip`, however it got there.

## The engine

The `engine` step's search gains a flag and a place: `--engine-path <path>` first (a path given is judged
and never searched past), then today's order per form, then `claude.exe` or `claude` in `~/.local/bin`, where
the native installer puts it. Each candidate is judged by `spawn.EnginePath`, preflight's engine-path check
exported with a reason code (`unset`, `not-absolute`, `not-exe`, `unreadable`, `not-file`), in place of
today's is-a-file test, so setup never writes a path `serve` would refuse; a refused candidate is named in
the `fix` line with the check's detail. When `engine.gitBashPath` is empty and Git's `bash.exe` stands in the
`bin` directory one or two directories above the `git` that `PATH` gives, it is written; a miss is not an
error. Guided, with no engine found, 04's `S6.missing` waits: Enter looks again and a typed line is taken as
`--engine-path`. The version rule is unchanged: an updated engine is `mismatch-engine`, lifted by `setup engine`.

## The push check

`project`, after the clone, and `check` run `git.PushCheck`: `git push --dry-run` of the default branch's tip
to `refs/heads/broodforge/<instanceName>/setup-check` on the project's remote, from the canonical, with the
stored git credential when there is one, in the environment of P43: helpers cleared, the askpass, the terminal
prompt off, and ssh with `-o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no`. Batch mode
alone stops the questions; it is `StrictHostKeyChecking=yes` that refuses an unknown host and records no
key, whatever the account's own ssh configuration says (`accept-new` there would record one). The check
runs for every `handoff` value (`push`, `pull-request`, `main`). It writes nothing at the remote. It
shows that the remote is reachable and lets this account open a push of a new branch; it cannot see a
refusal the remote makes only when it receives commits (a branch rule, a server hook, a size limit), nor
whether the default branch would take a `main` land. Refused in `project`: `fix  project  the bot
cannot push to <remote URL>: <git's line>` and `refused-project`; in `check`: a failing line `push  <project
id>  <git's line>` and `check-failed`. Guided, 04's `S1.repo-push` and `S1.repo-ssh` follow the `fix` line.

## The start

A new step `start`, between `check` and `next`, and a flag `--start yes|no`, default `yes`, with no prompt
(the owner, 2026-11-25: always start the bot in the background at the end). "Live" below is the root's
`discord.mode` reading `live` when the step runs, which only the real Discord makes it, so no test on the
scripted Discord leaves a bot behind. `setup start` runs the step alone and binds nothing: it probes the
address first, so a bot that answers (`starting` included) is `skip  start  serving`, exit 0, never the
bind's `running` refusal; another setup answering is `setup-running`; nothing answering, it starts the bot.

| Case | What `start` does | Record |
|---|---|---|
| `--check` | asks the address for `status`, changes nothing | `skip  start  serving` or `skip  start  not running`; never `fix` |
| `--discord dry-run` | nothing: the development instance is started by its skill | `skip  start  dry-run` |
| `--start no` | nothing | `skip  start  --start no`; `next` prints "Nothing is running yet ..." |
| `setup start`, a bot answers | nothing; no bind | `skip  start  serving  <address>` |
| the root's `discord.mode` is not `live` (the scripted Discord leaves it `dry-run`) | nothing | `skip  start  dry-run` |
| `Env.Start` and `Env.ServiceStart` are nil (a test's environment; the CLI sets both) | nothing | `skip  start  no starter` |
| a service is installed for the root | releases the hold, starts the service, waits | `ok  start  <task or unit>  <address>` |
| otherwise | releases the hold, starts a detached `serve`, waits | `ok  start  serving  <address>  pid <n>  <log>` |

A service is installed when `Env.ServiceInstalled` says so, which P47 gives a body: on Windows a scheduled
task named `Broodforge-<instanceName>` (`scripts/dev-task.ps1`'s) or `Broodforge` (P23's) whose action names
this root; on Linux `false` until P26 (`0027-setup-boot.md`, What `start` sees, extends both hosts). The task
is read with `schtasks.exe /Query /TN <name> /XML`. Seen on the PC, 2026-11-27: through a pipe the output is
single-byte text with no byte order mark and CR CR LF line ends that still declares `encoding="UTF-16"`. So
the bytes are decoded as UTF-16 only when they open with a byte order mark and taken as they stand
otherwise, and the declared encoding is ignored either way, by a `CharsetReader` that passes the bytes
through or by dropping the declaration once decoded: `encoding/xml` refuses a declared UTF-16 it has no
reader for, and since a task that cannot be read is none, that refusal would make every task read as none.
Not verified: a root holding a letter outside ASCII, which the pipe gives in the console's OEM code page (437
on the PC), so such a root may not compare equal. The root is parsed from the action's arguments, `-Root
"<path>"` as `dev-task.ps1`'s `Get-TaskTarget` reads it or `--root <path>`, quoted or bare, in P23's and
`setup boot`'s form, and compared with this root as cleaned paths, letter case ignored. A task this account cannot see
reads as none (seen for the `dev-live` task from an agent's account): the detached start is then used and
the task takes over at the next restart of the computer. It is started with `schtasks.exe /Run /TN <name>`, never a detached
bot in its place: the task is what restarts the bot after a failure or a restart of the computer, and its
loop leaves a bot it did not start alone, so a detached one would run without those restarts. A start the
host refuses is `fix  start  <the host's line>; start the task from an elevated
shell` and `refused-start`. `setup host` runs its inner `setup` with `--start no`: `setup service` starts it.

The detached start is `spawn.StartDetached(<this binary>, ["--root", <root>, "serve"], <root>/data/
serve.out.log)`: stdin the null device, both outputs appended to the log, a session of its own on Unix; on
Windows `CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP`, `CREATE_BREAKAWAY_FROM_JOB` tried first and dropped
when the job refuses it, never `DETACHED_PROCESS` (the bot keeps a hidden console its children inherit, so
git and a hook's shell open no window). It does not survive a restart of the computer; the task or the unit
does. When the job refused the breakaway the record is followed by `warning: this window's job holds the
bot; closing the window may end it` on stderr.

The wait: `status` asked every 200 ms until it answers `ok` or `last-good`. It has two bounds, since the
bot's own start is bounded at more than a minute (the gateway's open alone has 60 s): 60 s for the first
answer of any kind, and, while `starting` keeps answering and the child lives, 180 s overall. A child that
exits is `fix  start  the bot did not start: <the log's first error: line>; its output is <log>` and
`refused-start`; either bound passing is `timeout-start`, naming which. After the hold is released setup
writes nothing more but its log; another process taking the address in that instant fails our bot
`start-control`, reported the same way. With the bot started, `next` prints the companion's "the bot is
running ..." text whether a service or setup started it.

## A starting bot answers `starting`

`serve` listens on its control address right after its probe, before its first write (the key file, the
store, the migrations, the reconciliation), and registers its handlers only after the gateway is open and
the coalescer runs. This replaces 03's Startup "(8) the control socket" as a late step. Until the handlers
are registered every command but `control echo` is answered with the error code `starting`, message `the
bot at <address> is still starting`: a code of its own, not `unknown-command`, because `status` is a command
the bot knows, a client could not tell a starting bot from an older binary lacking the command, and `status
--wait` must wait through the one and stop at the other. What each client does with it: a read command
that has a local form falls back to the store file, as it does on `not-running` and `unknown-command`
(`internal/cli/cli.go`, `execute`), so reads keep working while a bot starts; `status`, whose local form
is the wait, asks again until `--wait` runs out and then exits 1 with `starting` when that was the last
answer (`not-running` otherwise), so `status` alone exits 1 with it and `--expect starting` matches; a
write command, `stop` among them, is refused `starting` (the gateway's open is bounded at 60 s); setup's
probe reads it as `running`; `scripts/dev-task.ps1`'s `Get-PipeState` reads it as a bot, never as
`none`, so the task's loop does not start a second one beside it. `stopReq` takes one buffered request,
so a `stop` served before the main loop reaches its select (`internal/cli/serve.go`, `runServe`) is not
answered "the bot is stopping already". The code is additive on the wire; no existing code changes.

## The sign-in on a same-account root

`setup login [<credential id>] [--print]` gains a form for the `same-account` backend (the development and
`dev-live` roots): no elevation, a client of the running bot (`not-running` without one), guided only (a
terminal, or `--guided`; off both, `needs-input-login`, `run setup login at a terminal`). The service
backends keep `0027-setup-commands.md`'s form, where the id is required. A guided `setup` run on a
same-account root whose `start` printed `ok` goes on into it after `next`.

It reads the registrations from the store file read-only and the credentials from the bot, once after each
Enter; nothing polls. Without an id: nobody registered waits for `/register`; one person is confirmed;
several are picked from; then that person's credentials that are `usable` or `needs-login`, none waiting for
`/credential add`, several picked from. With an id it starts at that credential. A `needs-login`
subscription gets `spawn.EngineLogin`: `<engine.path> auth login` with `CLAUDE_CONFIG_DIR` the credential's
`storeRef`, the updater off, the explicit environment, three pipes (spike claim C25's shape). Setup prints
what the engine prints; after a line holding `https://`, or 15 s, it prints 04's code prompt, reads one line
and writes it to the engine's stdin; ten minutes without an exit ends the child. Exit 0 is confirmed by
`spawn.EngineLoginStatus` (`auth status` on the same directory, its exit code alone, its output dropped,
since it names the account), then recorded with `credential login <id> --done`. When the registration's
default credential is not usable, `register set-default <user id> <credential id>`; a usable default is left
and named. Every wait takes `s`. A refusal by the bot shows 04's `S10.refused` and the lists are read again.

Records, on stdout and in the log: `login  done|kept|skipped|refused  <credential id or ->  <user id or ->`.
Exit 0 done or skipped; the bot ceasing to answer is the client's `connection-lost` or `not-running`. The
code, the link and the engine's output are never logged; a person is logged by user id. For another
person's credential the owner passes link and code himself: ADR 0020, amendment of 2026-11-25. Fallback
when the piped shape fails on the day's engine: the engine is given the terminal and setup waits for its exit.
