# Debug interface: credentials, the host sign-in and the login relay

This is the credential part of `05-debug-interface.md` and shares its Conventions. Moved here by topic on
2026-11-27, when the sign-in gained its own surface: the `credential` commands as they were, `credential
login <id>` running the engine's own sign-in (P50), the direct-message login relay (P51), and the one
configuration key that switches the relay on, with the terms an operator must read before setting it. The
passes are `08-implementation-plan-credential-login.md`'s; the decisions are ADR 0020 (Amendments,
2026-11-27) and ADR 0022 (Amendments from the login relay's build). What people read in Discord is
`04-ux.md`'s (Credentials).

## Credentials

Drive. `broodforge credential init (file)` writes the store key file the instance config names
and prints `<key hex>  <key file>` once, at init, so the owner can put it in a password manager (a
restore from an empty host needs it; ADR 0022); never again: `credential show` and every other
command print the path only. An existing key file is `error: key-exists: <path>`, exit 1, and
nothing is written. `credential add --kind api-key --user <user id> --label <text>` reads the
value from stdin (never an argument) and prints the new id `cred-<base36>`; the user must be
registered (`unknown-user`). `credential add
--kind subscription --user <user id> --label <text>` runs `harness-create` for `<root>/harness/<id>`
through the spawn backend (ADR 0022 companion; same-account: a directory operation), records the credential as `needs-login` and prints the
id; it writes no settings, since the hook's settings file is per session. `credential add
--instance --kind bot-token --label <text>` records one of the instance's own credentials, the
Discord bot token (provider `discord`, no user, `user_id` null): `--instance` is exclusive with
`--user` (a usage error), the value is read from stdin, and `bot-token` with `--user` is
`bad-kind`; it is the kind `discord.botCredentialId` names, and only the gateway and `discord
check|list` read its value. `credential login <id> [--done|--print]` signs a subscription in on the host
(The host sign-in, below); a `bot-token` has no login (`bad-kind`). `credential list [--user <id>]` prints `<id>
<kind>  <user id>  <label>  usable|needs-login|removed  <last used or ->`, the user `-` for an
instance credential; the status is the
store's record (03): the bot never reads the config directory to infer it. `credential remove
<id>` marks it removed; the next `session start` naming it is refused (R-41). `credential show <id> --json` prints the record without
any store value, plus `meter`: the latest `rate-limit` event of a turn paid by it (`status`, `rateLimitType`, `fiveHour` and `sevenDay` with
`utilization` and `resetsAt`, either `null` when the event did not carry it, `overageStatus`, `isUsingOverage`, `seenAt`, `session`; ADR 0021's `credential_meter`, P28), `null` before one,
and from P51 `login`, a relay login in flight for it (The login relay, Observe), `null` otherwise.
Observe. `credential list`; `audit --kind credential-added,credential-removed` (from P50 `credential-login` too). Reproduce. `printf scratch | broodforge --root <r> credential
add --kind api-key --user 1001 --label t`; a delivery bug is read from the fake's `received-<n>.json`, whose `delivery` field carries the kind
and the id (03), never the value. Isolation. The scratch store key lives under the scratch root; the fake accepts only the fixed string and
refuses any other value with exit 1.

## The host sign-in (P50)

Surface. `broodforge --root <root> credential login <id>`, one line with no environment prefix, which Git
Bash, cmd and PowerShell run as written. The one caveat is P45's quoting rule: a binary path that holds a
space is double-quoted, and PowerShell then wants `& ` before the line, which the Discord replies say in
that case with 04's `S11.space`. The command starts the engine's own `auth login` as a child, with
`CLAUDE_CONFIG_DIR` naming the credential's directory in the child's environment only and the caller's
terminal handed to the child, its working directory the credential's directory (so no project's `.claude/`
of the caller's is read), waits for it, and records the credential `usable` on success. `/credential
add` and `/credential login` print this command to the owner on a line of its own, the binary's own path in
forward slashes (`setup.HostCommand`).

Drive. `credential login <id>`: the bot must be answering (`error: not-running`, nothing started: only the
bot writes the status); the id must be a subscription that is not removed (`bad-kind`, `not-subscription`,
`removed`, `unknown-credential`); the root's `spawn.backend` must be `same-account` (`error: login-backend`,
naming `setup login <id>`); the credential's directory, a link judged by the folder it reaches, must
belong to the caller's account (`error:
login-account: <dir> belongs to another account; sign it in from that account`, the guard `setup login`
shares, `spawn.CheckLogin`: a service root is `same-account` too, with its bot under the `broodforge`
account, and a sign-in from the owner's elevated shell would run the engine as him). On a root whose bot
runs under the `broodforge` account the sign-in runs from that account, `setup login <id>` or `credential
login <id>` in a shell started as it, where the check passes; P25's service form of `setup login` will
later let the owner do it from their own account. `engine.path` must be a file (`error: no-engine`; `PATH` is
never searched, ADR 0020).
The child then owns the terminal: what it prints and asks is the engine's, a Ctrl-C reaches it (the command
catches its own and discards it), and the command waits without a time limit. Exit 0 is confirmed by
`<engine.path> auth status` on the same directory, read by its exit code alone (it names the account, so its
output is dropped), and then the bot records `usable` and the command prints the record line, exit 0. A
non-zero exit is `error: login-failed: the engine's sign-in exited <code>; <id> is still <status>` (a code
above 255 in hex, as `0xC000013A`; a child
that could not start, `login-failed: the engine's sign-in could not start (<error>); ...`); exit 0
with a failing status is `error: login-unconfirmed`; both exit 1 and record nothing. The command takes no
`--expect`: the record line's first column is the id, so a script reads `credential show <id> --json`.
`credential login <id> --done` records `usable` without running anything, as before, for a sign-in
completed some other way. `credential login <id> --print` runs nothing and prints the two forms for a
person who wants the bare command, `sh  CLAUDE_CONFIG_DIR=<dir> <engine> auth login` and `powershell
$env:CLAUDE_CONFIG_DIR = '<dir>'; & '<engine>' auth login; Remove-Item Env:CLAUDE_CONFIG_DIR` (the variable
is removed again, or it would stay set in that window and a later `claude` there would use the credential's
directory; `--json`: `{"sh":..,"powershell":..}`), with or without a bot, on any backend; `<engine>` is
`claude` when `engine.path` is unset. `--done` with `--print` is a usage error; there is no `--relay`
(P51 removed it: the host starts no relayed login), so it is the usage error of an unknown flag.
Observe. The record line; `credential show <id> --json` (`"status":"usable"`); `credential list`; `audit
--kind credential-login`: actor `host`, details `{"id","route":"host"}`, no phase, since the row records the
status change the bot made (ADR 0021); `--done` writes the same row. Never observable, by design: the link,
the code, the engine's output off the terminal, the status output.
Reproduce. `broodforge scratch run -- bash tests/repro/credential-login.sh`: the stand-in engine (`go build
-o <root>/standin/ ./internal/tools/loginstandin`, its path written as `engine.path`) takes its code from
stdin, so `printf 'good-code\n' | broodforge credential login <id>` followed by `credential show <id> --json`
is the passing case, `bad-code` the failing one (`login-failed`), and a stand-in that exits 0 without
writing its marker `login-unconfirmed` (an empty file `standin-no-marker` in the directory makes `good-code`
do that; `standin-no-link`, no link and a hang). The stand-in writes the names of its environment variables, never a value, to `standin-env.txt` in the
directory: that file shows which names reached the child (`CLAUDE_CONFIG_DIR`, and
`CLAUDE_CODE_GIT_BASH_PATH` when the caller had it; no other `CLAUDE*` or `ANTHROPIC_*` name).
Isolation. A scratch root with the stand-in signs nothing in anywhere. With the real engine the sign-in is
a person's and is one more device on their subscription; an agent never runs it.
The guided form, `setup login` (P48), walks the registration and the credential first and runs the same
`auth login` on three pipes, the owner passing link and code for another person (ADR 0020, Amendments,
2026-11-25); it records through the same `credential.login` with `done`: `05-debug-interface-setup.md`,
`setup login`.

## The login relay (P51)

Surface. A member's own `/credential login id:<id>` in Discord, when `relay.loginByDirectMessage` is true
(the key and its terms: the last section). The bot starts the engine's `auth login` for that credential's
directory on three pipes through the spawn backend, sends the member the sign-in link by direct message
with an `Enter code` button, takes the code Claude shows them through a form only the bot receives, writes
it to the login's stdin, confirms with `auth status`, and records the credential `usable`. With the key
false, the default, the same command answers the host route (04) and nothing is started.

Rules the surface shows. Who: the caller, for a subscription credential of their own (`not-yours`
otherwise). Nobody starts or finishes a relayed login for another person, from Discord or from the host, and
there is no `credential login --relay`; the host sign-in above, where the owner may pass link and code for
another person (ADR 0020, Amendments, 2026-11-25), is another route and unchanged. Where: any backend that
runs the login, `same-account` today; the held Linux backend answers `preflight-backend: held` (and a
backend without `engine.path` `spawn-failed`) before any audit row is written, and the member gets the host
route. How many: one login per member, a new command replacing the one before; four in
flight per instance (`relay-busy`), the member's own replaced login not counted. How long: thirty seconds
for the engine to print its link (`no-link`), ten minutes from the direct message to the code (`no-code`),
sixty seconds from the code to the exit (`timeout`), thirty for the status (`status`). The key is read when
the command starts a login; a `config reload` that leaves it false switches the relay off first, so no new
login starts (`relay-off`), then cancels every login in flight (`relay-off`), each message then showing
04's switched-off line. A bot that stops closes the relay for good (a start after it is `shutting-down`)
and ends every login; nothing of one survives a restart, and the old message's button answers that the
sign-in has ended.

What is kept, and where it is not. The link exists in the relay's memory from the engine's line to the
direct message and is then dropped; it is the one text sent past the outbound mask (the mask would cut its
long parameters) and it goes with embeds suppressed, so Discord fetches no preview of it. The code goes
from the form's submission to the child's stdin. Neither is written to the audit log, the outbox, the
inbound log, the `--trace` lines, stderr or a file; the engine's last line reaches the member's own direct
message on a failed exit, masked and cut to 200 bytes, and nothing else. Two places would leak without a
rule, so each has one: a refusal is audited with its text, so the form's refusals are fixed sentences that
never quote what was typed; and disgo logs a failed REST call's response body, so the gateway's logger
drops the `body` attribute of every record. A relay post in the outbox is `<seq>  <time>  create|edit
<message id>  <true length>  <text name>` on channel `dm:<user id>`, the name one of `relay-link`,
`relay-checking`, `relay-done`, `relay-failed`, `relay-expired`, `relay-replaced`, `relay-off`,
`relay-ended`; `--json` carries the buttons and no `body` or `payload`.

Drive, on a dry-run root (`discord inject` is refused on a live one). `discord inject command --channel 100
--user 1001 --roles 10 "/credential login id:<id>"` prints `ephemeral  <04's Check your direct messages
line>` once the link is out, or the host route with the key off (and when the relay answers `relay-off`,
a reload having raced the command, the held backend's `preflight-backend`, or `spawn-failed` for a backend
without `engine.path`), or, for a login that ended before its link, an answer by its reason: an engine
that exited (`exit`) gets 04's `Login failed: <masked last line>.` as an ephemeral answer, not a refusal,
so no audit row holds the engine's words; `relay-off`, `shutting-down` and `replaced` their own lines;
`dm-refused` 04's 50007 line when Discord said 50007, else the did-not-answer line; any other end
(`no-link`) `relay-failed` with 04's did-not-answer line. The refusals before a start are `not-yours`,
`bad-args` for an API key, `relay-busy` with 04's too-many line and `shutting-down`; a refusal never
carries the engine's words, since it is audited with its text. `discord inject click --custom-id
bfl:<id>:<nonce> --user 1001` prints `modal  bfm:login-code:<id>:<nonce>`, the form's custom id. `printf
'good-code\n' | broodforge discord inject modal --custom-id bfm:login-code:<id>:<nonce> --user 1001` submits
the form, its one field read from stdin so no code stands in an argument list; it prints `none  login
finishing` and the outcome arrives as the message's edit. A click or a submission for a login that has ended,
or any while the key is off (off is off at the button and the form too), is `error: relay-ended: <04's
text>`; another user's is `not-yours`. `inject modal` serves every form the
adapter knows, the API-key form included. `/credential add kind:subscription` with the key on answers 04's
relay form of that reply.
Observe. `credential show <id> --json`, key `login`: `null`, or `{"state":"starting|waiting-code|finishing",
"user":"<id>","startedAt":"<time>","expiresAt":"<time>"}` from the bot's memory. `session outbox - --channel
dm:<user id> [--json]` for the relay's posts and the button's custom id, where the nonce is read. `audit
--kind credential-login`: a relayed login is the bot's action outside the store, so phase `attempted` once
the engine's login runs, then `done` or `failed` (ADR 0021), details `{"id","route":"relay","reason"}` with
reason one of `no-link`, `no-code`, `exit` (a non-zero exit, or an exit before the code), `status`,
`record` (the status confirmed the sign-in but recording `usable` failed, the row then carrying `error`,
the record's own error), `timeout`, `replaced`, `dm-refused` (the direct message could not be sent:
50007, or any other failure; the stderr warning carries Discord's code), `relay-off`, `shutdown`, the
actor the member's user id. `credential list` for `usable`. `status`: a line `relay: login by direct
message` after `discord:` while the key is on, absent while it is off (`--json`:
`"relay":{"loginByDirectMessage":true|false}` always). Live, the bot's stderr: `warning: discord: the
sign-in message to <user id>: <Discord's code>: <its message>` for a relay post that failed, the HTTP status
when Discord gave no code, never a response body. The inbound log's lines for the relay's command, click
and form (`05-debug-interface-discord-live.md`) come with that log, which is P12d's and not built yet.
Reproduce. `broodforge scratch run -- bash tests/repro/login-relay.sh`: the
stand-in as `engine.path`, the key set to true in the scratch root's own `config/instance.json`, `serve
--discord dry-run` (its stderr carries the two warnings below); the three inject lines above with
`good-code` (`usable`, the outbox names `relay-link`, `relay-checking`, `relay-done`); again with the
distinctive bad code `zz-distinct-bad-code-zz` (`relay-failed`, the status unchanged, audit reason `exit`);
a login started and the key set to false with `config reload` (`reloaded  relay`; the login `failed`
`relay-off`, the outbox name `relay-off`), then the command again (the host route, no outbox line, no audit
row); and a grep of the script's whole output (the outbox `--json` and every audit row among it) and the
bot's `serve.log` for `example.invalid`, `code_challenge`, both codes and `Invalid code`, failing on any hit.
The time bounds are `go test ./internal/credentials -run TestRelay` on a stepped clock; Discord's `50007`,
the guild-less interaction, the unmasked link and the dropped `body` are `go test ./internal/discord -run
'TestLoginRelay|TestLive|TestLogDropsBody'` against the fake `restAPI`; a reload that cancels a login
`discord inject` started is `go test ./internal/cli -run TestRelayReloadCancelsInFlight`. A live bug is
first the audit row's reason and the bot's warning line.
Isolation. A scratch root's key is the scratch root's; no kept root, template or dev root has it on. A dry
run sends nothing; the stand-in signs nothing in. Only a live root with a real member shows the real link,
the real form and what the day's engine prints before its link: the owner's steps in P51.

## The relay key and Claude's terms

`relay.loginByDirectMessage` in `config/instance.json` is `false` by default. No command sets it:
`broodforge setup` and its guided run never ask about it and write only `false`, and there is no `config
set`. It does not travel either: `config.Import`, which `config import` and `setup --from` both call, writes
`false` into a new file and into a file that lacked the key, whatever the export held, and leaves a file
that already has the key as it is, since that value was set by hand on this host. An export that had it on
gets a warning, `warning: <export>: relay.loginByDirectMessage is on there and was not imported; it is off
here until set by hand`, or, when this host's file already says `true`, `... and was not imported; this
host's own value stands` (both approved 2026-11-28).

A person switches it on by editing the file to `"relay": { "loginByDirectMessage": true }`, then
`broodforge config check` and `broodforge config reload` (or a restart). While it is on, `config check`,
`config reload` and `serve` each print (wording approved 2026-11-28):

```
warning: <root>/config/instance.json: relay.loginByDirectMessage is on: members sign in through Discord, and the operator answers for Anthropic's terms (https://code.claude.com/docs/en/legal-and-compliance)
warning: <root>/config/instance.json: relay.loginByDirectMessage is on with spawn.backend same-account: any session on this host can read every signed-in member's credential files
```

The second line is printed on a `same-account` backend only. Both are load warnings, `warning: <file>:
<what>` with the instance file's full path as every load warning has it: `config check` prints them on
stdout after its result line, `config reload` likewise (`--json`: its `warnings`), `serve` on stderr at
its start. The import warning goes to stderr, from `config import` and from `setup --from`, but not under
`setup --json`, whose stderr is the wire object only. The reload prints `reloaded  relay` and writes
`configuration-changed` with `changed` `relay` (the row names top-level keys), and `status` shows the line
above. Setting it back to `false` and reloading switches it off and cancels the logins in flight.

Switching it on is the operator's choice and the operator's responsibility (the owner, 2026-11-27). The
terms to follow are Anthropic's, not this file: read the Claude Code legal and compliance page,
`code.claude.com/docs/en/legal-and-compliance`, on the day. What follows is what this project read there on
2026-10-16 (ADR 0020, Amendments, 2026-10-16; `00-vision.md`, question 1); the page may have changed since.

- Subscription use, each person their own. A platform may host the unmodified Claude Code binary when "each
  end user must authenticate with their own ... Claude subscription plan credentials". So each member signs
  in with their own subscription and no one else's. The relay starts a sign-in only for the caller's own
  credential, into that member's own login directory on the host, and starts none on anyone's behalf; whose
  account a member then signs in with is theirs and the operator's to keep right.
- No credential handling. Developers "may not collect, store, or intermediate Claude.ai credentials or
  session tokens". Broodforge reads, stores and logs no token; the unmodified engine writes it into the
  member's directory. The sign-in link and the one-time code do pass through the bot and are kept nowhere.
  Whether passing that code on counts as intermediating is not addressed by the record: it was not decided
  and it is not the question the record names as open.
- Sign-in through Anthropic's own flow: the one question the record leaves open. The page says "Anthropic
  does not permit third-party developers to offer Claude.ai login into their own applications, or to route
  requests through Free, Pro, or Max plan credentials on behalf of their users" and "sign-in to a Claude
  account must complete through Anthropic's own flow", and limits that with "Nor does it prevent an end user
  from signing in to the unmodified Claude Code binary ... where a platform hosts Claude Code". Whether the
  relay, where the bot runs the engine's own login command and passes the sign-in link and the pasted code,
  counts as completing sign-in "through Anthropic's own flow" was recorded as an open question on
  2026-10-16. It has not been put to Anthropic and Anthropic has not answered it. Building the relay does
  not answer it; switching the key on is running the relay without that answer.
- A device per sign-in. Each sign-in through the relay is one more device on that member's subscription, as
  each host login is (`07-spike-plan.md`).
- Limits. The support article "Use the Claude Agent SDK with your Claude plan"
  (`support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan`), as updated
  2026-10-07, says `claude -p`, the Agent SDK and third-party apps remain on subscription limits; a
  statement as of its date.

Apart from the terms, one thing about the host. On a `same-account` root, which is every PC root, a
session's Bash can read each member's `.credentials.json` under `harness/`: the Windows gap of ADR 0022,
restated in its Amendments from the login relay's build (Costs). The relay does not widen that gap, but it
makes it easy to put more people's logins inside it, and an operator who switches the key on on such a root
accepts the gap for each member who signs in. The owner accepted it for his own roots on 2026-11-27, with
the second warning above as the condition.

With the key off, a member's subscription is signed in on the host (The host sign-in) and an API key needs
no sign-in at all; both routes stand whatever the key says.
