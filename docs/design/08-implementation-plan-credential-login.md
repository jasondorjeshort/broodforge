# Implementation plan: the one-line `credential login` and the direct-message login relay

This file continues `08-implementation-plan.md` under the same conventions (the pass format, the size words,
the standing rules, `[no-check: ...]`). It holds two passes from the owner's decision of 2026-11-27 (ADR
0020, Amendments, 2026-11-27; ADR 0022, Amendments from the login relay's build): P50, `credential login
<id>` running the engine's own sign-in in the caller's terminal, and P51, the direct-message login relay,
built, off by default and switched on only by hand. P50 comes first and P51 builds on it. Both read
`05-debug-interface-credentials.md` in full before their Implements line: it is the surface they build, and
its section The relay key and Claude's terms is the note the owner asked for where the key is documented.

The owner's answers of 2026-11-27 are in: every member may relay for their own credential; the key is never
imported; he accepts the same-account gap for members' credentials, with a warning; the masked last line of
the engine's output stays in the failure message. What still waits on him is wording alone: every text 04
and the credentials doc mark `pending the owner's review, 2026-11-27` ships as written there and is his to
change afterwards.

Standing rules for both. The link, the code, the engine's output and the output of `auth status` (it names
the account) are written to no log, no audit row, no outbox body, no trace line and no test output a pass
commits; a test's stand-in uses `https://example.invalid/` links and the codes `good-code`, `bad-code` and
`hang`. No real sign-in is run by an agent: the code is a person's, and each sign-in is one more device on
that person's subscription (`07-spike-plan.md`, the paragraph before Shared setup). The engine is never
found on `PATH` (ADR 0020): `engine.path` or a refusal.

## P50. `credential login <id>` runs the engine's sign-in (small; owner sees two texts; one owner step)

Implements: ADR 0022 (Amendments from the login relay's build, 2026-11-27, the first entry);
`05-debug-interface-credentials.md` (Credentials; The host sign-in); `04-ux.md` (Credentials: the reply to
`/credential add` and the relay-off reply to `/credential login`); the idea
`../ideas/2026-11-26-printed-commands-mix-backslash-and-slash-paths.md` (Open: the bot's half; its quoting
rule is taken as it stands there) [no-check: the idea is deleted in P50's commit; git has it]. Read first: `docs/reference/go-on-windows.md`,
`../findings/2026-10-15-spike-login-claims-for-adr-0020.md` and `spike/login.ts` (C25's piped shape and the
`auth status` exit code), `decisions/0027-setup-guided.md` (The sign-in on a same-account root: P48 reuses
the login functions this pass adds to `internal/spawn/`).

Decided here, each a line of the ADR 0022 amendment. (1) The CLI runs the child, not the bot: the terminal
is the caller's, and a bot the computer started has none. (2) The bot is asked first and must answer
(`not-running` otherwise, nothing spawned): only the bot writes a credential's status, and a person who
signed in and then could not record it would have spent a sign-in for nothing. (3) No new wire shape: the
client uses `credential.show` and `credential.login` with `done`, both served by every bot built so far, so
a newer CLI works against an older running bot (the installed copy of P49). (4) `same-account` only, and
only for the account the directory belongs to: on another backend, or on a service root whose bot runs as
`broodforge`, the directory is another account's and the command refuses naming `setup login <id>`. (5) The
child shares the caller's console: no hidden window, no process group of its own, so the engine's own prompt
and a Ctrl-C reach it; the CLI catches the interrupt with `signal.Notify` and discards it while it waits,
never `signal.Ignore`, which a child inherits on Unix. (6) Exit 0 is confirmed by `auth status` on the same
directory, its exit code alone, as P48's companion does: an engine that exits 0 without a sign-in must not
mark a credential usable. (7) `--print` gives both shell forms and needs no bot. (8) The command gets no
`--expect`: its record line's first column is the id, and a script reads `credential show <id> --json`.

Files: `internal/spawn/login.go` and `login_test.go` [no-check: written by this pass]: `EngineLogin(ctx,
enginePath, configDir string, stdin io.Reader, stdout, stderr io.Writer) error` (three pipes, no window on
Windows, a process group of its own: the shape P48 and P51 use), `EngineLoginConsole(ctx, enginePath,
configDir string) (exitCode int, err error)` (the caller's three standard handles handed over as they are,
no creation flags) and `EngineLoginStatus(enginePath, configDir string) error` (`auth status`, thirty
seconds, both outputs dropped, the exit code alone); each runs `<enginePath> auth login|status` with the
environment `EngineVersion` builds (`spawn.Environment` over the parent's, then `CLAUDE_CONFIG_DIR` in
slash form and `DISABLE_AUTOUPDATER=1`), so no inherited `CLAUDE*` or `ANTHROPIC_*` name reaches the child
but `CLAUDE_CODE_GIT_BASH_PATH`, the one name `Environment` keeps (`keptInherited`: where the engine finds
Git Bash on Windows). `OwnsDir(dir string) (bool, error)` in the package's host files: on Unix the
directory's uid is the caller's effective uid; on Windows its owner is the caller's own user, or the
Administrators group while the caller's token lists that group, enabled or deny-only (a bot a task started
under an administrator's account creates files the group owns: ADR 0022, Amendments from the control pipe
fix), so a second administrator passes it too, which is stated and accepted.
`internal/tools/loginstandin/main.go` [no-check: written by this pass]: a stand-in engine for tests and the
repro scripts, never part of the binary: `auth login` first writes `standin-env.txt` into
`CLAUDE_CONFIG_DIR`, the names of its environment variables one per line and never a value, then prints
`Open https://example.invalid/authorize?code_challenge=<64 letters>&state=<32 letters>` on stdout, reads one
line of stdin, and on `good-code` writes `standin-login.json` there and exits 0, on `hang` sleeps until
killed, on anything else prints `Invalid code` and exits 1; a file `standin-no-link` in the directory makes
it print nothing and sleep; `auth status` exits 0 when `standin-login.json` is there, else 1; `--version`
prints `0.0.0 (stand-in)`. `internal/credentials/service.go`: `LoginCommands(configDir, enginePath string)
(sh, powershell string)` replaces `Service.LoginCommand` (slash paths; sh quoting as `shellQuote` does
today; PowerShell `$env:CLAUDE_CONFIG_DIR = '<dir>'; & '<engine>' auth login; Remove-Item
Env:CLAUDE_CONFIG_DIR`, single quotes always, a quote doubled, the variable removed again so that it does
not stay set in the person's window); `CheckSubscription(Record) error` is `subscription`'s kind and removed
checks, exported for the CLI; `LoginDone` appends `credential-login` with no phase (it records the status
change, ADR 0021), actor `host`, details `{"id","route":"host"}`, in the transaction that sets `usable`.
`internal/audit/audit.go` (`KindCredentialLogin`). `internal/cli/credential.go`: `credential login <id>
[--done|--print]`, a local command that is a socket client for its calls; the wire's `credential.login`
without `done` becomes `bad-args`; `--relay` still refuses `not-built` (P51 removes it); its two comments
naming `05-debug-interface.md, Credentials` name the credentials doc. `internal/discord/text.go` and
`credential.go`: `subscriptionReadyText`'s owner form puts the command on a line of its own, and
`loginOnHostText` becomes 04's two relay-off forms by who asks, the owner's with `hostCommand()` on a line of
its own; after either, `S11.space`'s sentence on the next line when the host command opens with a quote.
Tests beside each; `tests/repro/credential-login.sh` [no-check: written by this pass]. Docs:
`05-debug-interface-credentials.md` (its `Until P50 lands` sentence goes), `05-debug-interface-dev-instance.md`
(The owner's one step: steps 3 and 4 become the one command and `register set-default`),
`docs/operator/2026-10-14-pc-broodforge-account-and-task.md` (its `not yet built` clause); the idea file
above is deleted in this pass's commit.

The command, in order; any refusal before step 5 has spawned nothing. (1) `--done` and `--print` together,
or either with a missing id, is a usage error, exit 2. (2) `--done`: `credential.login` with `done`, as
today, the record line. (3) The record: `--print` reads it as `credential show` does (the bot, else the
store file); the sign-in asks the bot alone, so no bot is `error: not-running: no bot at <socket>`. Then
`CheckSubscription`: `bad-kind`, `not-subscription`, `removed`, `unknown-credential`, the service's codes
and messages. (4) `engine.path` from `config/instance.json` at the root (`--print` prints `claude` when it
is unset, as today), and `--print` then prints two records, `sh  <command>` and `powershell  <command>`
(`--json`: an object of the two), exit 0. The sign-in wants `spawn.backend` `same-account`, else `error:
login-backend: <id> is signed in by setup login on the <backend> backend`; `spawn.OwnsDir` true for the
record's directory, else `error: login-account: <dir> belongs to another account; run setup login <id>`
(a directory that is missing or cannot be read refuses the same way, with the OS error); and `engine.path`
a file, else `error: no-engine: engine.path is unset or not a file (<path>); run setup engine`. (5)
`spawn.EngineLoginConsole`. A non-zero exit, or a child that could not start, is `error: login-failed: the
engine's sign-in exited <code>; <id> is still <status>`, exit 1. (6) `spawn.EngineLoginStatus`; failing,
`error: login-unconfirmed: the engine exited 0 but reports no sign-in; <id> is still <status>`. (7)
`credential.login` with `done`; the record line, as `--done` prints it. A bot that stopped answering between
3 and 7 is `error: not-running: signed in but not recorded; start the bot, then run credential login <id>
--done`.

Proof [no-check: the script is written by this pass]: `go test ./internal/spawn -run
'TestEngineLogin|TestOwnsDir'`: the parent's environment is given `CLAUDE_X`, `ANTHROPIC_API_KEY` and
`CLAUDE_CODE_GIT_BASH_PATH`, and `standin-env.txt` then names `CLAUDE_CONFIG_DIR` and
`CLAUDE_CODE_GIT_BASH_PATH` and no other `CLAUDE*` or `ANTHROPIC_*` name (the stand-in's record is what
makes the claim observable); the console form hands a pipe through as its stdin; the status form's exit
codes; a directory the test made is owned, and on Unix under root one chowned away is not (skipped
elsewhere). `go test ./internal/credentials -run 'TestLoginCommands|TestLoginDone'` (a directory and an
engine path with a space and with a single quote, in both forms; the PowerShell form ends in the
`Remove-Item`; the audit row has no phase); `go test ./internal/cli -run TestCredentialLogin` against
`controltest` and the stand-in: `good-code` on stdin, the record `usable` and one `credential-login` row;
`bad-code`, exit 1 `login-failed`, the status unchanged; a stand-in that exits 0 and writes nothing,
`login-unconfirmed`; no bot, `not-running` and no `standin-env.txt`; an `api-key` id, a `bot-token` id, a
removed one; `spawn.backend` set to `linux-sudo-bwrap`, `login-backend`; `OwnsDir` stubbed false,
`login-account`; `engine.path` empty, `no-engine`; `--print` with and without a bot, both records; `go test
./internal/discord -run TestCredentialText` (the command on its own line in the add reply and in the
relay-off reply; a host command that opens with a quote is followed by the PowerShell sentence, one that
does not is not). From a terminal: `broodforge scratch run -- bash tests/repro/credential-login.sh`, which
builds the stand-in into the scratch root, writes it as `engine.path`, starts `serve --discord dry-run`,
registers `1001`, adds a subscription and runs `printf 'good-code\n' | broodforge credential login <id>`,
then reads `credential show <id> --json` for `"status":"usable"`, `credential list`, `audit --kind
credential-login --json`, the `bad-code` run (exit 1, the status unchanged), and `--print`; it greps its own
output and the audit rows for `example.invalid` and `good-code` and fails on a hit outside the stand-in's
own line on the terminal. Owner step, on the live root: `/credential add kind:subscription label:<text>` in
Discord, the reply's command pasted once into PowerShell and, for a second credential, once into Git Bash,
the sign-in completed; an agent then reads `credential list` (`usable`) and `audit --kind
credential-login`. Does not: build the relay or touch `relay.loginByDirectMessage`; change `setup login`
(P25, P48) or sign in for another account's directory; look for the engine on `PATH`; print, record or log
the link, the code, the engine's output or `auth status`'s; add a wire command or an `--expect`; stop a
person from finishing another person's sign-in in his own browser (on the host the owner may pass the link
and the code for another person himself, ADR 0020, Amendments, 2026-11-25; the texts say whose credential it
is, the engine decides what it opens). Depends on: P45, both halves: `HostCommand` in forward slashes and
the quoting rule are its second half's, in review on 2026-11-27 and not yet committed; this pass starts
when that is. P48 depends on this pass.

## P51. The direct-message login relay, off by default (large; mid-pass commit; owner sees the texts; owner steps)

Implements: ADR 0020 (Decision, Credentials; Amendments, 2026-10-16 and 2026-11-27); ADR 0022 (Decision,
Both hosts, Delivery; Amendments from the login relay's build, 2026-11-27, in full);
`05-debug-interface-credentials.md` (The login relay; The relay key and Claude's terms);
`05-debug-interface-discord-live.md` (The login relay's interactions); `04-ux.md` (Credentials: the relay's
texts; Owner decision 15); `03-architecture.md` (Components: `credentials`, `discord`; Credential status;
Configuration; Shutdown). Read first: P50's reads, `internal/discord/gateway.go` (the API-key modal, the
direct message of a reply to a plain message, the `other-guild` drop, the REST client's logger),
`internal/discord/credential.go`, `internal/config/export.go` (`Import`).

Decided here, each argued in the ADR 0022 amendment. (1) Who: every registered member, for a subscription
credential of their own and no other; the owner for his own. Nobody starts or finishes a relayed login for
another person, from Discord or from the host; the host sign-in, where the owner may pass link and code
(ADR 0020, 2026-11-25), is another route and unchanged. (2) Hosts: wherever the spawn backend runs the
login, which is `same-account` from this pass (every PC root, under the owner's account or the `broodforge`
account) and `linux-sudo-bwrap` once P14 has landed and C25's droplet row holds; until then that backend
answers `preflight-backend: held` and `/credential login` gives the host route. (3) The link goes out by
direct message; the code comes back through a form only the bot receives, never as a message: the bot
keeps reading no direct message and asks for no new gateway intent. (4) The link is sent unmasked in that
one message with embeds suppressed and is kept nowhere; the code goes from the form to the child's stdin
and is kept nowhere. (5) Bounds: thirty seconds for the link, ten minutes for the code, sixty seconds for
the exit, thirty for the status. (6) One login per member, the newest replacing the one before; four in
flight per instance, a member's own replaced login not counted. (7) Off is off: the key is read when the
command starts a login, and a reload that leaves it `false` cancels every login in flight (`relay-off`).
(8) No `credential login --relay`: the flag goes. (9) While the key is on, `config check`, `config reload`
and `serve` print a warning naming Anthropic's page and, on a `same-account` backend, a second one naming
the gap. (10) The key does not travel: `config.Import`, which `config import` and `setup --from` both call,
never writes it `true`, since by hand means on this host.

Mid-pass commit after the first half. First half, no Discord: `internal/spawn/spawn.go` (`Backend` gains
`EngineLogin(ctx, configDir string, stdin io.Reader, stdout, stderr io.Writer) error` and
`EngineLoginStatus(configDir string) error`; `SameAccount` calls P50's functions with its engine path; the
held Linux backend answers `preflight-backend: held`); `internal/credentials/relay.go` and `relay_test.go`
[no-check: written by this pass]: `Relay`, one per bot, in memory only, with `Start(user, id string, notify
func(LoginUpdate)) (nonce string, err error)`, `Submit(user, id, nonce, code string) error`, `Cancel(id,
nonce, reason string)` (the adapter's, for `dm-refused`), `CancelAll(reason string)` (`relay-off` at a
reload, `shutdown` at the stop) and `State(id string) *LoginState`; `LoginUpdate` is a `Kind` (`link`,
`done`, `failed`) with `Link`, `Reason` and `EngineLine`; the clock is injected. `Start`, in this order:
refuses what `CheckSubscription` refuses and a credential that is not `user`'s (`not-yours`); cancels that
member's earlier login (reason `replaced`); refuses when four others are still in flight (`relay-busy`);
appends `credential-login` phase `attempted` (actor the user id, details `{"id","route":"relay"}`); starts
`Backend.EngineLogin` on three pipes and reads both outputs line by line into a buffer of the last line
only. The first whitespace-bounded token starting `https://` is the link: `notify` gets `link` once, the
one time the link leaves the relay, and the state is `waiting-code`; thirty seconds without one is
`failed`, reason `no-link` (the command's answer is then the refusal `relay-failed` with 04's did-not-answer
line). `Submit` checks the user, the nonce and the state (`relay-ended` otherwise), refuses an empty code,
one over 1024 bytes or one holding a control character (`bad-args`, its message a fixed sentence that never
quotes what was typed, since a refusal is audited with its text), writes the code and a newline to the
child's stdin and leaves stdin open, as C25's runs did; the state is `finishing`. Exit 0 inside sixty
seconds, then `EngineLoginStatus` passing, is `LoginDone` with route `relay` and the user as actor, its row
phase `done`, and the update `done`; anything else is `failed` with reason `exit`, `status` or `timeout`,
the engine's last line cut to 200 bytes in `EngineLine` for `exit` only. Ten minutes in `waiting-code` is
`failed`, reason `no-code`. Every end but `done` kills the child and appends `credential-login` phase
`failed` with the reason in its details, never the link, the code or the engine's line. The phases follow
ADR 0021's rule: a relayed login is the bot's action outside the store, so `attempted` before and `done` or
`failed` after; P50's host row records only the status change and has none.
`internal/cli/credential.go` (`credential show --json` gains `login`, the bot's `Relay.State`, `null` from
the store file; `--relay` removed); `internal/cli/serve.go` (the `Relay` built with the service,
`CancelAll` at the stop; the two warnings at the start; `status` gains its `relay:` line and `--json` key);
`internal/cli/reload.go` (the warnings after a reload; `CancelAll` when the new configuration has the key
`false`); `internal/config/` (the two `config check` warnings, the second only when `spawn.backend` is
`same-account`; `setuptemplate.go`'s comment for the key, which names the terms note and no longer says
`not built`, the value setup writes staying `false`; `export.go`: `Import` sets the instance's
`relay.loginByDirectMessage` to `false` in the document it writes from, whatever the export holds, so a new
file and a file that lacked the key get `false` and a file that already has the key keeps its own value,
import being absent-only; when the export had it `true`, the instance file's `Written` entry says so and
says which of the two happened); `internal/config/relay_import_test.go` [no-check: the reviewer's test,
added by this pass], `TestImportWritesTheRelayKeyOff`; `internal/cli/config.go` and
`internal/setup/state.go` (each prints the credentials doc's import warning from that entry).

Second half, Discord: `internal/discord/login.go` and `login_test.go` [no-check: written by this pass]
(`/credential login` with the key on; the direct message, its button `bfl:<credential id>:<nonce>` and the
form `bfm:login-code:<credential id>:<nonce>`, one field `code`, at most 1024 characters; the edits of that
message on each update; a click or a submission for a login that has ended; `/credential add
kind:subscription`'s reply with the key on; every text in `text.go` from 04);
`internal/discord/adapter.go` (`Credentials` gains the relay's `Start`, `Submit` and `Cancel`, `serve`
adapting them); `internal/discord/outbox.go` (a relay post: channel `dm:<user id>`, the text's name in
`first`, the true length, no body and no payload, the buttons kept); `internal/discord/gateway.go` (the
relay's messages go straight to `CreateDMChannel` then `CreateMessage` or `UpdateMessage`, past the mask
for the link alone and past the coalescer, with the suppress-embeds flag; an interaction with no guild is
handled when its custom id is the relay's and dropped `other-guild` otherwise; the inbound routes `login
<credential id>` and `login-code`; Discord's `50007` on the create is `Cancel` with `dm-refused` and 04's
text as the command's answer; the REST client's logger is wrapped in a handler that drops the attribute
`body` from every record, because disgo logs a failed call's response body at Error, above the Warn filter
`NewGateway` sets, and a body may quote the message it refused); `internal/cli/discord.go` (`discord inject
modal --custom-id <id> --user <id>`, the one field read from stdin, refused on a live instance; `inject
click` on the relay's button prints `modal  <custom id>`); `tests/repro/login-relay.sh` [no-check: written
by this pass]; the docs named in Implements where the code differs, their `until P51 lands` sentences
removed, and `05-debug-interface.md`'s command tree if it moved; `decisions/0027-setup-in-few-steps.md`
(one dated Amendments entry: its supersede trigger "the relay landing" has fired and supersedes nothing,
since the relay ships off and `setup login` and the host sign-in stay the default route).

Proof [no-check: the script is written by this pass]: `go test ./internal/credentials -run TestRelay`, the
stand-in engine and a stepped clock: the happy path (states `starting`, `waiting-code`, `finishing`, then
none; the record `usable`; audit `attempted` then `done`); `bad-code` (`failed` `exit`, the status
unchanged); a stand-in that exits 0 without its marker (`failed` `status`); `hang` (`timeout` at sixty
seconds, the child gone); `standin-no-link` (`no-link` at thirty); no submission (`no-code` at ten
minutes); a second `Start` by the same member (`replaced`, the first child gone) and by a member who is one
of four in flight (replaced, not `relay-busy`); a fifth member (`relay-busy`); another member's id
(`not-yours`); a stale nonce (`relay-ended`); a code with a newline and the distinctive bad code
`zz-distinct-bad-code-zz` (the first `bad-args` with nothing written, the second `failed` `exit`);
`CancelAll` with two in flight; and no `example.invalid`, `good-code`, `Invalid code` or
`zz-distinct-bad-code-zz` in any audit row, the `action-refused` rows included. `go test ./internal/config
-run 'TestImportWritesTheRelayKeyOff|TestRelayWarning'`: an export with the key `true` imported into an
empty root (`false` written, the entry says off here), into a root whose file lacks the key (`false`
added), into one whose file has `true` (unchanged, the entry says the host's value stands), and the same
export through `setup --from` on the scripted Discord (`false` in the file setup leaves, the warning on its
output); `config check` with the key on prints the terms warning, and the gap warning on `same-account`
only; with it off, neither. `go test ./internal/cli -run 'TestRelayReload|TestRelayStatus'`: `serve`
started with the key on prints both warnings on stderr and `status` has the `relay:` line; a reload that
turns it on prints `reloaded  relay`, the warnings, and writes `configuration-changed` whose `changed` is
`relay` (the row names top-level keys); a reload that turns it off cancels a login in flight (`failed`
`relay-off`) and the `relay:` line is gone. `go test ./internal/discord -run
'TestLoginRelay|TestLive|TestLogDropsBody'` against the fake `restAPI`: the direct message's body carries
the stand-in's whole link, unmasked, with the suppress-embeds flag and the button; the form opens on the
click; the submission is acknowledged and the message edited twice; `50007`; a guild-less click with
another custom id dropped; each failure reason's text, `status` and `relay-off` among them; the add reply
with the key on and off; the outbox lines without bodies; the inbound lines without a field; a log record
carrying a `body` attribute printed without it. From a terminal: `broodforge scratch run -- bash
tests/repro/login-relay.sh`, which the credentials doc spells out under Reproduce. Owner steps: (1) on the
live root, the key set by hand, `config reload`, then his own `/credential login` from Discord on a second
credential, to the end; an agent reads `credential list`, `audit --kind credential-login` and the bot's
stderr, and greps the bot's output log under the root's `data/` for `https://` (none); (2) a second member
does the same with direct messages closed, then open; (3) he sets the key back to `false` unless he means
to keep it. What the pinned engine prints before its link is known only from C25's two runs: a stray
earlier `https://` token would be sent in the link's place, step 1 shows it, and the fix is the token rule
in one function. Does not: switch the key on anywhere, in setup, in its guided run, in a template, in an
import, in a test root that is kept, or in the dev roots; add a question, a flag or a step about it to
`setup`; read a direct message or ask for a gateway intent; let anyone start or finish a relayed login for
another person's credential; keep the link, the code or the engine's words; add a `config set` command (the
config files are edited by hand, ADR 0021); build the Linux backend's login (P14); answer the question to
Anthropic. Depends on: P50, P12.

The terms paragraph, for the commit that lands this plan and again for P51's commit, in the body before the
trailers (the owner, 2026-11-27; the wording is the terms note's, shortened, and adds nothing to it):

```
The direct-message login relay ships off by default: relay.loginByDirectMessage is set by hand in
config/instance.json, and setup never asks about it or sets it. Switching it on is the operator's choice
and responsibility under Anthropic's terms for Claude Code (code.claude.com/docs/en/legal-and-compliance):
each end user signs in to the unmodified Claude Code with their own subscription, and developers may not
collect, store, or intermediate Claude.ai credentials or session tokens. Whether a relayed sign-in counts
as completing sign-in "through Anthropic's own flow" is the question recorded open on 2026-10-16 (ADR
0020); it has not been put to Anthropic or answered. Each sign-in is one more device on that person's
subscription, and on a same-account root any session can read every signed-in member's credential files.
```
