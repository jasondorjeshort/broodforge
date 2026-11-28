# Implementation plan: the guided setup and the fixes a second setup found (ADR 0027, amended 2026-11-25)

This file continues `08-implementation-plan.md` under the same conventions (the pass format, the size words,
the standing rules, `[no-check: ...]`) and `08-implementation-plan-setup.md`'s standing rules for
`internal/setup/`. It holds P41 to P48: four technical passes that fix what
`../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md` found in this line's code, then four
that add the guided run, the engine search, the start and the same-account sign-in; P49, the boot start that
follows P47, is `08-implementation-plan-setup-boot.md`. Each pass reads the
finding (Result), ADR 0027's amendment of 2026-11-25 and `decisions/0027-setup-guided.md` (the companion
below) before its Implements line. P23, P25 and P26 of the setup plan are unchanged and still unbuilt; P48
registers `setup login` first and P25 adds its service-account form to it.

The reference. The second design was built once and reviewed on the local branch `setup-redo-2026-11-25`
(`886db92` and before). It does not apply here (the finding, "It cannot be merged"), so a pass rebuilds on
this line and reads the named file with `git show setup-redo-2026-11-25:<path>` for its logic and its tests'
cases; nothing is cherry-picked. A pass that still finds the branch records in its report which file it read;
when the branch is gone the companion and the 04 and 05 files are complete without it.

Standing rules for these passes. Every Proof opens with `CGO_ENABLED=0 go build ./...`, the check line and
`CGO_ENABLED=1 go test -race ./...`, then `BROODFORGE_SESSION=s0001 go test -count=1 ./internal/setup
./internal/cli`. No pass prints or logs a secret: the bot token, a git token, the key past its one print, a
sign-in code or link. The texts are `04-ux-setup.md`'s and `04-ux-setup-start-and-sign-in.md`'s (04 below),
built as written on the day whether `approved` or `pending`; a later rewording is an edit of
`internal/setup/text.go` [no-check: written by P45]. A real Discord call or an engine process other than
`--version` runs only in an owner step. P41 and P42 need nothing from the owner; P43 and P44 each end with one owner run that blocks nothing. The
four may run in any order but for P44 after P41; P45 to P48 run in order.

## P41. The reader's open of the credential store (small)

Implements: ADR 0022 (Amendments from ADR 0027's amendment, 2026-11-25); ADR 0021 (amendment of 2026-11-25);
the finding (bug 1). Reference: `internal/credentials/vault.go`, `service.go`, `credentials_test.go`,
`internal/cli/engine.go`. Files: `internal/credentials/vault.go` (the open without the sweep,
`openReader(path, keyFile)`, and `OpenReader`, its exported form, whose `Vault` is never written; `OpenVault`
is that open followed by the sweep; the two comments naming "the bot" as the only writer name the process
that holds the control address, `serve` or `setup`); `internal/credentials/service.go` (`BotToken` opens
through `openReader`); `internal/cli/engine.go` (the standalone API-key read of `engine run --real` and
`engine record` uses `OpenReader`); `internal/credentials/credentials_test.go` (a file matching
`.store-*.json` planted beside the store survives `BotToken` and `OpenReader` and is removed by `OpenVault`);
`internal/setup/setup_test.go` (`setup --check` on a configured root with the scripted Discord leaves a
planted file); `internal/cli/engine_test.go` (the standalone read leaves it); `05-debug-interface-discord.md`
(Isolation: `discord check` reads beside a bot without the sweep). Proof: `go test ./internal/credentials
./internal/setup ./internal/cli -run 'Reader|Sweep|CheckLeaves'`. Does not: change the store's format or the
writer's sweep; add a lock file. Depends on: nothing.

## P42. `serve` listens at its probe and answers `starting` (small)

Implements: ADR 0027 (Amendments, 2026-11-25, (f)); the companion (A starting bot answers `starting`); the
finding (bugs 2 and 3). Reference: `internal/cli/serve.go`, `serve_order_test.go`, `status.go`,
`internal/control/registry.go`; there the starting answer was `unknown-command`, here it is `starting`.
Files: `internal/control/wire.go` (`CodeStarting = "starting"`); `internal/control/registry.go` (a lock, so
`Handle` may run while the server serves; `Starting(message string)` and `Ready()`: while starting, every
command but `control.echo` that has no handler is answered `starting` with that message, after `Ready`
`unknown-command` as today); `internal/control/server.go` (the dispatch asks the registry which);
`internal/control/control_test.go` (both answers; `Handle` under `-race` while a client calls);
`internal/cli/serve.go` (after `probeControl`, before the key file: `control.Listen` on a registry in the
starting state, `Serve` on a goroutine whose channel `runServe` reads; every later failure of `startBot`
closes the server and waits for that goroutine; `b.register` and `Ready` are called by `openDiscord` after
the coalescer's start, its third argument; `stopReq` buffered by one); `internal/cli/serve_order_test.go`
(with the gateway's open held: a second `startBot` on the root is `start-control` and has written nothing,
`setup`'s `bind` is `running`, `control echo` answers, `status` and `stop` are `starting`; once open, one
`stop` ends it); `internal/cli/cli.go` (`execute`: a read command falls back to its local form on `starting` as on
`not-running` and `unknown-command`, so every store-backed read still answers while a bot starts);
`internal/cli/status.go` (`runStatusWait`, `status`'s local form, asks again on `starting` as on
`not-running`; when the wait runs out it returns the `starting` error if that was the last answer, else
`not-running`, so `status` alone exits 1 with `starting` and `--expect starting` matches);
`internal/cli/cli_test.go` (`TestReadFallsBackWhileStarting`: against a registry in the starting state,
`session list` answers from the store file, `status` exits 1 `starting`, `status --wait` returns `ok`
once `Ready` is called, `stop` is refused `starting`); `internal/setup/writer_internal_test.go` (the
probe reads `starting` as `running`); `scripts/dev-task.ps1` (`Get-PipeState` returns `bot` when
`status` exits 1 with `error: starting:`, so `Test-BotAnswers`, `install` and the run loop count a
starting bot as a bot and never start a second beside it); `.claude/skills/run/SKILL.md` (step 0: `error:
starting: ...` is a bot that answers, another agent's or the owner's; step 5: the `status` after `stop`
still ends `not-running`); `tests/repro/serve-twice.sh` [no-check: written by this pass] and its
`tests/README.md` row (one `serve` in the background on the scratch root, `status --wait 10 --expect ok`,
a second `serve` exits 1 `start-control`, the listing of `data/` and `credentials/` equal before and
after it, `stop`); `03-architecture.md` (Startup: step 2 ends "and the bot then
listens there"; step 8 is the handlers' registration, after 9 and 10); `05-cli-conventions.md` (Surface: a
starting bot; the server's own codes gain `starting`); `05-debug-interface.md` (`status`, `stop`). Proof:
`go test ./internal/control ./internal/cli -run 'Starting|ServeOrder|StatusWait'`; `go test ./internal/cli -run TestReadFallsBackWhileStarting`; `bin/broodforge scratch run -- bash
tests/repro/serve-twice.sh` exit 0. Does not: change the wire format or an
existing code; let `stop` cut a start short; move the gateway's 60 s bound. Depends on: nothing.

## P43. A git that can ask nothing, and the push check (medium)

Implements: ADR 0027 (Amendments, 2026-11-25, (h)); the companion (The push check); the finding (bug 4).
Reference: `internal/git/noprompt.go`, `noprompt_test.go`, the `Warn` field in `internal/git/handoff.go` and
`internal/cli/worktree.go`, `docs/design/05-debug-interface-git.md`. Files: `internal/git/noprompt.go`
[no-check: written by this pass] (`NoPromptEnv(ctx, dir, askpass string, token []byte) []spawn.Var`:
`PushEnv`'s variables and, when the ssh client git would run is ssh itself, `GIT_SSH_COMMAND` set to it with
`-o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no` inserted right after the program, ahead
of the client's own arguments, since ssh takes the first value it obtains (the second is what refuses
an unknown host and records no key under an account whose ssh configuration says `accept-new`); the client
found in git's own order, the environment's `GIT_SSH_COMMAND`, `git config core.sshCommand`, `GIT_SSH`,
else `ssh`, and judged by git's rule, a first word whose last path part is `ssh` or `ssh.exe`;
`core.sshCommand` is read in `dir` for a repository that exists and, for a clone, at global then system
scope only (`git config --global --get`, `--system --get`), never from whatever repository the working
directory is in; a `GIT_SSH_COMMAND` or `core.sshCommand` value is a command line and is passed as it
stands, while `GIT_SSH` is a program path and is shell-quoted when folded in (single quotes, an inner one
as `'\''`), so a Windows path keeps its backslashes; `SSHWarning(ctx, dir, remote)`, the line for
an ssh remote whose client is another program, left as it is; `SSHHost`; `PushCheck(ctx, canonical, remote,
ref, branch, askpass string, token []byte) error`, the push line with `--dry-run`, code `push-check`);
`internal/git/handoff.go` (the handoff's push and the land's push use `NoPromptEnv`; `Handoff.Warn
func(string)` gets `SSHWarning`'s line once per push); `internal/git/create.go` (the canonical's fetch and
`CloneCanonical` use it); `internal/cli/worktree.go` and the land's caller in `internal/cli/session.go`
(`Warn` prints `warning: <line>` on the bot's stderr); `internal/setup/steps.go` (`project`, after the clone
and on a present clone, and `check` run `PushCheck` as the companion gives it, the stored token passed,
for every `handoff` value: there is no `none`); `internal/git/noprompt_test.go` [no-check: written by this
pass] (`TestNoPromptEnvQuotesGitSSH`: a `GIT_SSH` holding a backslash path with a space reaches the
stand-in as one word; the three options asserted on the push, the fetch and the clone; a local
bare remote; a remote that is gone; a folder's repository for a branch not checked out; an `ssh` stand-in on
`GIT_SSH_COMMAND` recording its arguments for the push, the fetch and the clone; `core.sshCommand` set in the
canonical, and one set in a repository the test stands in while it clones, which the clone must not read; a foreign `GIT_SSH` left alone with the warning; a credential helper in the test's global
configuration that must not be called); `internal/setup/setup_test.go` (a remote refusing the dry run:
`refused-project`; one that goes away before `check`: `check-failed`); `tests/repro/setup.sh` (the `push`
line in `check`); `05-debug-interface-git.md` (Drive: the push, the fetch and the clone can ask nothing);
`05-debug-interface-setup.md` (the push check). The `fix  project  the bot cannot push to ...` line is
pending the owner's review. Proof: `go test ./internal/git -run 'NoPrompt|PushCheck|SSH'`, `go test
./internal/setup -run 'TestPushCheck'`, `scratch run -- bash tests/repro/setup.sh` exit 0. Owner step:
`setup --check` on `dev-live` prints its `push` line `ok` (its remote is a folder). Does not: write at a
remote; store, print or log a token; record a host key; claim more of the dry run than the companion does
(a refusal made on receipt is not seen); change `scratch`'s own git. Depends on: nothing.

## P44. `discord list` (small; the owner runs it once)

Implements: ADR 0027 (Amendments, 2026-11-25, (d)); `05-debug-interface-discord-list.md` (all). Reference:
`internal/discord/list.go`, `list_test.go`, `internal/cli/discord.go` (`discordList`),
`internal/cli/discord_list_test.go`, `internal/cli/format_test.go`. Files: `internal/discord/list.go`
[no-check: written by this pass] (`List(ctx, token, guild string) (ListResult, error)` over the REST client
`Check` builds and `list(ctx, r, guild)` beneath it for the tests; one row type per kind with 05's JSON
tags; the uses computed by `check`'s permission functions against `categoryPerms`, `lobbyPerms` and
`noticePerms`; `VenueMark(topic string) (instance, session string, ok bool)`; the refusals
`discord-unauthorized` and `discord-no-guild` read from the REST error; `PermissionLabel(name string)
string`, Discord's own label per permission name, for 04's texts; the guild pages asked by `List` itself, 200 at a time until a short page: setup's `Guilds` in
`internal/discord/setup.go` asks one page and does not page); `internal/discord/list_test.go` [no-check: written by
this pass] (05's Reproduce list, against the package's fake REST); `internal/cli/discord.go` (the command,
`ClassFile`, flags `guild`, `kind`, `credential`; the token found by one function shared with `discord
check`); `internal/cli/discord_list_test.go` and `format_test.go`; `05-debug-interface.md` (Command tree);
`05-debug-interface-discord.md` and `05-debug-interface-discord-live.md` (which commands connect). Proof:
`go test ./internal/discord -run 'TestList|TestVenueMark|TestCheck'`, `go test ./internal/cli -run
'TestDiscordList'`; `bin/broodforge scratch run -- broodforge discord list --expect start-discord` exits 0
and `... discord list --kind nope` exits 2 with `error: usage`. Owner step, on `dev-live` with the bot
running: `discord list`, then `discord list --guild <id> --all`; the rows go to the coordinator (ids and
names of his server, no secret). Does not: write anything; open the gateway; list members, messages or
channels that are not text channels; change `discord check`'s output. Depends on: P41.

## P45. The guided run, the practice repository and the picks (large; owner sees every text; owner steps)

Implements: ADR 0027 (Amendments, 2026-11-25, (a), (b), (d)); the companion (The guided run; The practice
repository; The picks); 04 (the conventions and steps 1 to 3 and 5 to 10, by id). Reference:
`internal/cli/setup_text.go`, `prompt.go`, `prompt_test.go`, `setup_guided.go`. Files:
`internal/setup/text.go` [no-check: written by this pass] (every text of the two 04 files but steps 4, 11
and 12, each constant commented with its id and status; `wrap` to 78 columns; anything else `not 04:`);
`internal/setup/prompt.go` (`--guided`: stdin answers though it is no terminal, a hidden answer read plain;
the numbered pick with an optional default and `r`; `S0.number` and `S0.yesno`); `internal/setup/log.go`
[no-check: written by this pass] (`<root>/data/setup.log`, opened only once the control address is held,
earlier lines kept in memory, nothing logged by a run refused at the bind, the `key` record without its
hex); `internal/setup/setup.go` (the step titles and their numbering, prose on stderr,
the log, `S0.stopped` on an interrupt, `S0.failed`); `internal/setup/state.go` (the practice default and the
literal `practice`, for a root with no project only: `resolveProject`'s question, never the `project`
step's, which keeps `needs-input-repo`; a repository named by a relative path made absolute against the
working directory before it is cloned or written; the root's temp refusal with the temp directory
injectable in `Env`; `S1.*`); `internal/git/create.go` (`CreatePractice(ctx, bare, canonical string)
(branch string, err error)`: the bare repository, its one commit with author and committer both the
companion's, no signing and no hooks, the clone with `origin` kept); `internal/setup/steps.go` (`config` writes the
practice project as the companion gives it; `git-credential` skips it; `project` prints `S1.repo-ok` and the
refusal texts; an empty clone is `fix  project  <name> has no commit on a branch yet; a session needs one to
start from` and `refused-project`; `S1.key`; `S8.ok`); `internal/setup/discord.go` (a new token stored only
once accepted, held for `S3.offline`; the `S2` walk; the guild as a numbered list; the four channel picks and
the role pick over `discord.List`, their flags, `S5.*`; `5d` before the role question, its account the
backend's); `internal/config/setuptemplate.go` (`WriteDoc` writes beside the file and renames);
`internal/cli/setup.go` (`--guided` and its usage errors; `--project-channel`, `--notice-channel`,
`--category`, `--ended-category`, `--role-id`); `internal/setup/guided_test.go` [no-check: written by this
pass]; the tests a plain `setup --yes` changes under: `internal/cli/setup_test.go` (`TestProofSetup`'s
`--yes` with no `--repo` on an empty root now makes the practice project and exits 0),
`tests/repro/setup.sh` (the same line), `internal/setup/setup_test.go` (every empty-root case that
expected `needs-input-repo`; the case of a configured project with no `//url` and no clone keeps it, off
a terminal, and is not touched; `TestRepoRelative`: `./demo` from a working directory outside the root
clones that folder and writes its absolute path); `tests/repro/dev-instance.sh` passes `--repo` and is
unchanged by this pass; one `--guided` run fed from a file in `tests/repro/setup.sh`; `05-debug-interface-setup.md` (Drive: `--guided`, the
practice default, the picks' flags; Observe: `data/setup.log`; Reproduce: a guided run is `--guided` with
its answers in a file). Mid-pass commit after the practice repository, the log, the token rule, the temp
refusal and `WriteDoc`, all proven unattended; then the prompts, the picks and the texts. Proof: `go test
./internal/setup -run 'TestGuided|TestPractice|TestPick|TestTempRoot|TestTokenHeld|TestLog'`: a guided run
on an empty root with scripted answers (Enter for the practice repository; the `S2` walk; a malformed, a
refused and an accepted token, stored once; no guild, then one on the poll; a guild with channels, no, a
channel the bot cannot use, `r` after the script changes its permissions, the four picks written; no at the
role question, the pick, `S5.hold`), the texts asserted by their constants, the records on stdout equal to
the same run's with `--yes` and flags; a rerun printing records alone and changing no file; Discord not
answering for a new token, nothing stored at `timeout-token`; `--yes --channels no` with two of the flags,
the other two waited for by name; a pick flag naming a voice channel, `refused-channels`; a root under the
injected temp directory, `refused-root` with nothing made, and the same root accepted under the scripted
Discord; the token's literal and the key's hex absent from stderr past its one print, from the log and from
every file under the root. On the binary: `scratch run -- bash tests/repro/setup.sh` exit 0; `printf '\n' |
bin/broodforge setup --guided --yes` exits 2. Owner steps: (1) before the brief, in Git Bash: `bin/broodforge
setup --root <an empty folder> --instance try`; if the first question appears the hidden read works there
as it is; if the answer is `needs-input`, this pass adds the `stty` route of the reference's `prompt.go`
(`stty -echo` around the read when `stty -g` succeeds on the inherited stdin) and its case. (2) After the
tests, from PowerShell: he makes his live root anew with the guided run, reads every text and says which
misled; an agent reads `<root>/data/setup.log` and `config show`, never his terminal. Wording goes to the
handoff's Waiting on user. Does not: ask the mode or the engine; start the bot (P47); add `x/term`; change a
record's text; touch a root that has a project. Depends on: P43, P44.

## P46. The engine search (small; owner sees the texts)

Implements: the companion (The engine); 04 (Step 4). Reference: `internal/spawn/preflight.go` (`EnginePath`).
Files: `internal/spawn/preflight.go` (`EnginePath(p string) EnginePathResult` with its reason codes;
`checkEnginePath` calls it); `internal/setup/steps.go` (`findEngine`: `--engine-path` first, today's order,
then `~/.local/bin`; each candidate judged by `spawn.EnginePath`; `engine.gitBashPath` written when empty and
found; guided, `S6.what`, `S6.found`, `S6.missing` with its wait, `S6.refused`, `S6.shim`, `S6.version`,
`S6.login`); `internal/cli/setup.go` (`--engine-path`); `internal/setup/text.go` [no-check: written by P45]; `internal/setup/
setup_test.go` (a stand-in found only in the test's home `.local/bin`; a launcher refused `not-exe` on
Windows with `S6.shim`; a typed path at `S6.missing`; an updated engine still `mismatch-engine`);
`05-debug-interface-setup.md`. Proof: `go test ./internal/setup -run TestEngine` and `go test
./internal/spawn -run TestEnginePath`; `scratch run -- bash tests/repro/setup.sh` exit 0. Does not: ask
which engine or which mode; record the version again on a plain rerun (every rerun reads and
compares it; only `setup engine` records); run a turn. Depends on: P45.

## P47. The start (medium; owner sees the texts; owner steps)

Implements: ADR 0027 (Amendments, 2026-11-25, (e)); the companion (The start); 04 (Step 11). Read first:
`docs/reference/go-on-windows.md` and `docs/reference/go-dependencies.md` (the pass edits `internal/spawn`).
Reference: `internal/spawn/detached.go`, `detached_test.go`, the `startDetached` halves of `process_unix.go`
and `process_windows.go`. Files: `internal/spawn/detached.go` and `detached_test.go` [no-check: written by
this pass] and the two host files (`StartDetached(path string, args []string, logPath string) (*Detached,
error)`, `Detached{Pid, Exited, InStartersJob}`); `internal/setup/start.go` [no-check: written by this pass]
(the step as the companion's table gives it: the hold released first, the installed service started through
`Env.ServiceStart` or the detached `serve` through `Env.Start`, both nil being `skip  start  no starter`;
the wait on the injectable clock with its two bounds, 60 s to a first answer and 180 s overall while
`starting` answers and the child lives; the records, `refused-start` and `timeout-start`);
`internal/setup/host_windows.go` (the task read by `schtasks.exe /Query /TN <name> /XML`, its output
decoded and its declared encoding ignored as the companion gives it, the root parsed and compared as it
says; a task that cannot be read is none; started by `/Run`) and `host_windows_test.go` [no-check: written by
this pass] (windows build tag; `TestTaskXMLFromPipe`: the text as a pipe gives it, single-byte with no byte
order mark, `encoding="UTF-16"` declared and CR CR LF line ends, and the same text as UTF-16LE with a byte
order mark; both must yield `UserId`, `LogonType`, `Command` and `Arguments`) and
`host_linux.go` (no service until P26); `internal/setup/setup.go` (`start` before `next`; `setup start`
exempt from the bind: it probes, a bot answering is `skip  start  serving`, a setup `setup-running`; the
`--check` rule; a root whose `discord.mode` is not `live` is `skip  start  dry-run`); `internal/setup/steps.go` (`next` prints the running text when `start` printed `ok`);
`internal/cli/setup.go` (`--start yes|no`, `Env.ServiceInstalled` and `Env.ServiceStart` wired);
`internal/setup/text.go` (`S9.*`); the tests the new step changes under: `internal/setup/setup_test.go` (the closing-line case that expects
"Nothing is running yet" still holds, its fixture having no starter, and gains the `skip  start  no
starter` line; `TestNextService` sets `Env.ServiceStart` and the status answer and expects `ok  start`
before "the bot is running"); `internal/cli/setup_test.go` (`TestProofSetup`) and
`tests/repro/dev-instance.sh` (its steps 4 and 5): both run on the scripted Discord, whose root stays
`dry-run`, so each gains one `skip  start  dry-run` line and no bot is started; `tests/repro/setup.sh`
(the same line; no test starts a bot through `setup`, the start itself being proven in `go test` with a
stand-in); `05-debug-interface-setup.md`
(Drive and Observe: `start`, `data/serve.out.log`); `05-debug-interface-dev-instance.md` (a `setup` on
`dev-live` starts its task). Proof: `go test ./internal/spawn -run TestStartDetached` (the child outlives a
parent that returns, its exit arrives on the channel, on Windows its own child opens no console window);
`go test ./internal/setup -run 'TestStart|TestTaskXMLFromPipe'`, one case per row of the companion's table, plus a child that
exits (`refused-start` with the log's line), one that never answers (`timeout-start` at 60 s), a
stand-in that answers `starting` for 65 s and then `ok` (`ok  start`), one that answers `starting`
past 180 s (`timeout-start`), and `TestStartAloneWithABot`: `setup start` on a root whose bot answers
prints `skip  start  serving`, exits 0 and binds nothing, and the same with the bot answering `starting`. Owner steps, on
the root of P45's step 2: the bot shows online and no console window opens when a session runs git; he
closes the window and an agent's `status --expect ok` still passes; on `dev-live`, `stop` then `setup`
prints `ok  start  Broodforge-dev-live`. Does not: install or change a task or a unit; start anything under
`--discord dry-run` or `--check`; post a panel. Depends on: P42, P45.

## P48. The sign-in on a same-account root (medium; owner sees the texts; owner steps)

Implements: ADR 0027 (Amendments, 2026-11-25, (g)) under ADR 0020's amendment of 2026-11-25 (the owner may
pass link and code for another person; no direct-message relay); the companion (The sign-in on a
same-account root); 04 (Step 12). Read first: `docs/reference/go-on-windows.md`,
`docs/findings/2026-10-15-spike-login-claims-for-adr-0020.md` and `spike/login.ts`, whose shape this pass
reproduces. Reference: the second design's plan entry P22 and its 05 sibling's The login
(`docs/design/08-implementation-plan-setup.md` and `docs/design/05-debug-interface-discord-setup.md` on the
branch); it was not built there. Files: `internal/spawn/login.go` [no-check: written by P50,
`08-implementation-plan-credential-login.md`, which lands before this pass] (used as P50 leaves it:
`EngineLogin` on three pipes, `EngineLoginStatus`, and `EngineLoginConsole` for the fallback below;
`same-account` only); `internal/setup/login.go` and `login_test.go` [no-check: written by
this pass] (the step as the companion gives it, a client of the bot through `credential.list`,
`credential.login` and `register.set-default`, the registrations read from the store file read-only);
`internal/cli/setup.go` (`setup login [<credential id>] [--print] [--guided]`, two words; on another backend
`fix  login  held`, until P25); `internal/setup/setup.go` (a guided run goes on into it after `next`);
`internal/setup/text.go` (`S10.*`); `05-debug-interface-setup.md` and `05-debug-interface-credentials.md`.
Proof: `go test ./internal/setup -run TestLogin`, against `controltest` serving the real register and
credential handlers, stdin a pipe the test writes between its own acts: nobody registered, `S10.noreg`, then
a registration and its confirmation; several, one picked; no credential, then a subscription, the stand-in
login printing a link and reading the code, status 0, the credential `usable` and `S10.done`; a login that
exits 1, `S10.failed`, then a good one; exit 0 with status 1, nothing recorded; an `api-key` credential with
no login; a usable default left with `S10.default-kept`; a credential removed between the pick and the
record, `S10.refused`; `s` at each wait, `S10.later`, exit 0; the server closed mid-step; off a terminal
without `--guided`, `needs-input-login`; the code, the link, the name and the email absent from the log. The
login functions' own proof, the child's environment with it (`CLAUDE_CODE_GIT_BASH_PATH` is the one
inherited `CLAUDE*` name `spawn.Environment` keeps), is P50's. Owner steps (no turn is run): (1) on the root P47 started, step 12 for himself with a
subscription; an agent then reads `credential list` (`usable`) and `register list`; (2) `s` at `10b` on
another run, then `setup login` alone. A relayed login that hangs or fails in (1) turns on the companion's
fallback, the engine given the terminal, in this pass. Does not: run a turn; register a person or add a
credential itself; print or log the code, the link or the engine's output; build the direct-message relay (P51) or
P25's service-account form. Depends on: P47, P50.
