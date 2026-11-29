# Architecture

Date: 2026-10-14. Status: first draft, written from `01-requirements.md`, `02-domain.md`,
`06-platforms.md` and ADRs 0020, 0021 (with `decisions/0021-backup-and-restore.md`) and 0022
(with `decisions/0022-linux-spawn-and-handoff.md`); it settles what they handed to it, cites them
for the rest, and where it disagrees the ADR wins. What humans see is `04-ux.md`'s; the debug
commands and wire format `05-debug-interface.md`'s; the hook's environment, path checks and policy table `03-hook-contract.md`'s.

## Components and boundaries

One Go binary, one process per instance (ADRs 0020, 0023), one package per component under `internal/<component>/`,
named by the first column. A component talks only to the ones its row names; everything else goes through `SessionService`. Host differences live in `spawn`, `worktree-remove`, `control` (the socket path), `setup`'s host files and nowhere else (`06-platforms.md`, Sharing).

| Component | Owns | Talks to |
|---|---|---|
| `discord` | Gateway, command parsing, role lookup at the moment of an action (N-18), the key-paste scan, rendering of session events into posts and edits written to an outbox sink (the dry-run renderer's output, read over control as `session outbox`), the per-session coalescer (R-21) with an injectable clock, buttons, the login relay's direct message, button and form (through `serve`'s `Credentials` adapter, as `/credential` is); `discord inject message\|click\|command\|modal` feeds its handlers without a gateway, dry-run only | `SessionService`, `config`, `policy` |
| `control` | The local socket the CLI connects to; exposes `SessionService` and the read commands of ADRs 0021 and 0022 as request and response lines; 05 fixes the commands; calls `policy`'s role check as `discord` does | `SessionService`, `store`, `backup`, `policy` |
| `session` | `SessionService`: state machine, participants, turn queue, mode switches, idle and prompt timeouts, the end-of-session sequence; emits `SessionEvent`s | `engine`, `git`, `policy`, `credentials`, `store`, `audit` |
| `engine` | The `Engine` interface, the `claude-code` implementation (one process per turn through `spawn`), the `fake`, the stream parser, usage deltas | `spawn`, `credentials` (secret handed to the spawn only) |
| `hook` | `broodforge hook pre-tool-use` and `hook post-tool-use`, run by the engine inside the session: a function of stdin and environment, then, in code reach, the repository's hooks of that event as children from the copy (`03-hook-contract.md`, The child chain) | `policy` (the decision function it shares with `session`); nothing in the bot process |
| `policy` | The reach table, the decision function the hook and `session` share, the deny text, the role check (a pure function of supplied roles and a channel's role list), the model display-name map | nothing (pure) |
| `credentials` | `CredentialStore` over `credentials/store.json`, credential status, harness config directories through `engine-entry`, `credential login`'s record, the DM relay's login half (`Relay`: the engine's login child, its bounds, the result; in memory, off by default) (ADR 0022 as amended 2026-11-27) | `spawn`, `store` (the credential rows), `audit` |
| `store` | The SQLite data layer, migrations, reconciliation, scratch roots (ADR 0021) | `audit` writes in a `store` transaction; the import is `audit` to `store`, one direction |
| `audit` | The sink interface: the `audit_event` table first, the optional file sink second | `store` |
| `git` | Canonical checkouts, `refs/sessions/*`, clone and bundle through the spawn backend, the attribution check, push and pull request | `spawn`, `credentials`, `audit` |
| `workflow` | A session's copy of a project's workflow from the canonical's default branch: list, archive, extract, the `@` import resolver, `instructions.md`, `agents.json`, `hooks.json`, the runtime probe (ADR 0025 rules 5, 6) | `spawn` (the bot's environment for git and the probe) |
| `spawn` | `SpawnBackend`: `same-account` and `linux-sudo-bwrap`; interrupt; `engine-entry`; preflight | the OS |
| `backup` | `backup snapshot`, `verify`, `rehearse` (never scheduled by the bot) | `store` |
| `config` | Loading, validation, last-good, `reload`, `config check` | `credentials` (id existence), `policy` (the model and effort values) |
| `setup` | `broodforge setup` (ADR 0027): the step runner, the prompts and their defaults, the single-writer bind of the control address, the host scripts | `config`, `credentials`, `store`, `spawn`, `git`, `discord`, `control`; `audit` (the credential service's writer) |
| `cli` | The one entry point `broodforge <command>`; `serve` runs the bot, everything else is a client of `control` | `control`; and, the exceptions `.claude/rules/go.md` defers to, every component a standalone or `(file)` subcommand lives in: `engine`, `config` and `hook` (`engine run\|record`, `config check\|show`, `hook pre-tool-use\|post-tool-use\|try\|cases`); `store`, `audit`, `backup` and `credentials` (the `(file)` commands, the read commands' fallback to the store file, `credential init`, the bot's handlers); `spawn` (`spawn preflight`; the backend the standalone engine commands start; `credential login`'s sign-in child, which takes the caller's terminal); `session` (`serve` builds the service and serves it); `discord` (`serve`'s adapter, the standalone `discord render`, `setup`'s Discord client and its scripted fake `BROODFORGE_SETUP_FAKE_DISCORD`); `git` and `policy` (the worktree handlers, the hidden `git-askpass`, `git-commit-msg` and `git-pre-push`); `workflow` (`workflow render\|probe`, the handoff's copy path, `serve`'s copy and probe at session start); `setup` (the `setup` command) |

`SessionService` is the boundary N-11 names: `start`, `submit`, `answer`, `setMode`, `interrupt`, `end`, `invite`, `status`,
`subscribe(sessionId)`. The Discord adapter and the control socket call the same methods and read the same `SessionEvent` stream; a
behaviour reachable from Discord only is a bug. N-26: each session's turn is its own engine process and goroutine, nothing in `session`
awaits another session, and store writes are short transactions (ADR 0021): a stuck engine delays only its own session, until a person stops or ends it.

Registration and participants (R-01 to R-04, R-13, R-25, N-18). `discord` owns the register command: one registration
per Discord user id; registering again replaces name and email with an audit event (R-02); a pair equal to the stored one writes nothing (04). `session` owns participants:
the driver is the starter, fixed for the session; a writer becomes a contributor on their first accepted message (R-13).
Interrupt and end are permitted to the channel's `answer` list (owner decision 8 in 04); `setMode` is the driver's.
`discord` looks up the roles held at that moment on every message and click (R-25, N-18), never writes one (R-04); the
role check is `policy`'s pure function of the roles supplied and the channel's `start`, `contribute` or `answer` list,
used by `discord` and `control` alike. An unregistered writer gets the register flow, an unpermitted one the refused
flow (R-03). Inviting: 04.

Credential status (`usable`, `needs-login`, `removed`) is the store's record and nothing else:
a subscription credential is created `needs-login`; an auth error in a `result` sets it;
`credential login <id>` on the host (its own confirmed exit 0, or `--done`), or the relay's success, clears it; an API key is
never `needs-login` (a rejected key is replaced). The bot never reads a config directory to infer it. A session start naming a credential not `usable` is refused (R-41).

## Data flow for one turn

1. A message arrives in a configured venue. `discord` first scans it for an Anthropic key shape
   (the `sk-ant-` prefix): a hit is deleted where the bot may, answered with 04's refusal, never
   submitted, audited `action refused` (reason `key-pasted`, no key text). Then the writer is
   checked as above; a refusal is audited the same way.
2. `SessionService.submit(sessionId, participant, text)`. Idle session: a turn starts. Turn
   running: the message is queued for the next turn (ADR 0020). Each message is one block
   prefixed with a `From:` line of the writer's git name and session role (R-14). The turn's
   requester (R-44) is its first block's writer; the turn row keeps every writer.
3. `session` writes the turn row (`started`) and calls `Engine.startTurn` with a `TurnRequest`.
4. `engine` has `spawn` start the process with ADR 0022's credential delivery, git identity and
   hook variables, writes the stream-json user message, closes stdin, parses stdout into `EngineEvent`s.
5. `session` maps them to `SessionEvent`s (`text`, `tool-call`, `tool-result`, `waiting-for-answer`, `turn-ended`;
   `internal-error` for its own failure mid-turn, below) and writes a `permission decision` row per tool call seen: allowed
   by policy, denied by the hook (the deny text's prefix), failed in the hook (the `hook:` prefix), deferred, dropped (a parallel
   call, below), or decided by the engine alone (`decidedBy` `config`: the hook was bypassed, `03-hook-contract.md`). The hook writes nothing; the stream is the record.
6. `discord` renders: one working message per turn edited through the coalescer (at most one
   create or edit per second per session and 50 REST requests per second per bot across all, nothing dropped, overflow split or attached, R-20 to
   R-22); a new message for a turn end, a wait or an error (R-23). The outbound mask: all posted
   text (trace lines, prompts, results, transcript) first has credential-shaped tokens replaced by
   `[masked]`: `sk-` prefixed keys, bearer and OAuth tokens, strings over 40 characters that are
   not pure hex (so 40- and 64-character SHAs pass); source:
   `docs/findings/2026-10-16-prior-art-chat-front-ends-for-coding-agents.md`, L1.
7. On `result` the usage delta is committed with the turn row (`ended`) before `turn-ended` is
   published (N-21). Exit without `result`: `interrupted`, with the per-message counts seen.

Prompt mode: the hook returns `defer` for a call a person must answer; the process exits with
`stop_reason: tool_deferred` and the pending call. `session` records `waiting for answer`, keeps
`engineSessionId`, publishes `waiting-for-answer`; `discord` posts buttons. A click by a
participant the channel lets answer (R-25) calls `SessionService.answer`; `session` starts a new
process with `--resume` and the answer in the hook environment, and the same `tool_use_id` fires
the hook again and gets it. Other clicks are refused; no click in the prompt timeout, when there is one, denies it (R-53).
Parallel calls (ADR 0020, C28, observed for a deferred pair): the engine defers each, ends the turn
naming only the last, and drops the rest; the model re-issues them after the resume, one prompt and
one process each. The `tool-use` ids of that message with no result and not in `deferred` get rows `dropped`; 04 says so.
Auto mode: the hook passes the `ask` cell to the engine's classifier and `spawn` adds `--permission-mode auto` from
`TurnRequest.PermissionMode`, set from the session's mode at each process start; the classifier's ask and refusal, and
the `engine` decider, are `03-hook-contract.md`'s (Auto mode; What the bot sees).
Custom ids (buttons and the header's select menus), parsed by one function in `discord`:
`bf:<session id>:<tool_use_id>:<allow|deny|allow-session>` for a permission answer, `bf:<session id>:stop`, `bf:<session id>:end`, `bf:<session id>:discard|discard-confirm`
(End and discard and its confirm, `04-ux-session-end.md`),
`bf:<channel id>:start` on the panel, and `bf:<session id>:model|effort|mode` on the header's menus (the pick is the interaction's value, never in the id).

## The engine adapter

```go
type Engine interface { Name() string; StartTurn(req TurnRequest) (TurnHandle, error) } // "claude-code" | "fake"
type TurnRequest struct {
	SessionID, EngineSessionID string // --resume when EngineSessionID is set
	Cwd         string              // sessions/<id>/tree
	Delivery    Delivery            // Kind "config-dir" (Path) | "api-key" (CredentialID)
	GitIdentity struct{ Name, Email string } // the driver's, all four variables
	HookEnv     []HookVar           // {Name, Value}: the BROODFORGE_* names of the hook contract
	Input       string              // the From-prefixed blocks
	Answer      *struct{ ToolUseID, Decision string } // Decision "allow" | "deny"
	Model, Effort string            // per process (ADR 0020)
	PermissionMode string           // "default" | "auto": --permission-mode, from the session's mode (ADR 0020 as amended 2026-11-01)
	SystemPromptFile, AgentsFile string // --append-system-prompt-file (always), --agents: the copy's (ADR 0025)
	Spawn       SpawnBackend
}
type TurnHandle struct { Events <-chan EngineEvent; Interrupt func() error }
// A sum type: a struct with a Kind enum, one pointer payload per kind; `exhaustive` checks each switch (ADR 0023).
type EngineEvent struct {
	Kind       EventKind // init | assistant | tool-result | result | exit | rate-limit | unknown
	Init       *struct{ EngineSessionID, Model string; Tools, Capabilities []string }
	Assistant  *struct{ MessageID, Model, ParentToolUseID string; Blocks []Block; Usage Usage }
	ToolResult *struct{ ToolUseID string; IsError bool; Text, DecidedBy string } // tool_result_meta source
	Result     *struct{ StopReason string; IsError bool; NumTurns int; Deferred *DeferredTool; PermissionDenials []json.RawMessage; ModelUsage map[string]ModelUsage; Usage json.RawMessage }
	Exit       *struct{ Code *int; Signal string; Interrupted bool }
	RateLimit  *struct{ Status, RateLimitType string; FiveHour, SevenDay *Window; OverageStatus string; IsUsingOverage bool } // rate_limit_event's rate_limit_info; a window nil (JSON null) when absent
	Unknown    *struct{ Type, Subtype string; Bytes int; Head string } // any other line: its type, subtype, length and first 200 bytes; never fatal
}
type Usage struct{ Input, CacheRead, CacheWrite int }; type Window struct{ Utilization float64; ResetsAt int64 } // a fraction; unix seconds
type DeferredTool struct{ ToolUseID, Name string; Input json.RawMessage }
type Block struct{ Kind string; Text string; ID, Name string; Input json.RawMessage } // Kind: text | tool-use
```

Stream-json subset consumed: `system` subtype `init` (session id, model, tools, `capabilities`); `assistant` (`message.id`,
`message.model`, `message.usage`, text and `tool_use` content, `parent_tool_use_id`; one line per content block, S1); `user` with
`tool_result` content and the optional `tool_result_meta`; `result` (`stop_reason`, `is_error`, `num_turns`, `deferred_tool_use`,
`permission_denials`, `modelUsage`, `usage`); `rate_limit_event` (`rate_limit_info`: `status`, `rateLimitType`, `unifiedWindows.five_hour`
and `seven_day` with `utilization` and `resetsAt`, `overageStatus`, `isUsingOverage`; an absent field is its zero value, but each window is
optional and an absent one is nil, not zeros: some accounts have no five-hour limit, and either window may be the missing one; the account's plan
meters, kept per credential: ADR 0020 and ADR 0021, Amendments 2026-10-30 and 2026-11-07). Everything else is `unknown`, carried as its `type`, `subtype`,
byte length and first 200 bytes, never the line (the engine's `commands_changed` runs to pages); partial messages are not requested; a
`capabilities` set missing a name the adapter needs refuses at start (exit 1).

Usage delta: `modelUsage` is cumulative per engine session over the turns that reached a `result`
(a killed turn's counts are absent from the next cumulative, S2); the turn's record per model is
the cumulative value minus the last `result` row's cumulative for that `engineSessionId` (never a
sum of rows, never an interrupted row), clamped at zero, with `usage` stored beside it. A turn
with no `result` gets the `assistant` counts deduplicated by `messageId`, output unknown, flagged
interrupted (ADR 0020), its own record outside the baseline. Models that worked are the keys of
`modelUsage`, or the distinct `model` values seen when interrupted.

The command line is ADR 0020's; the stdin message is one stream-json `user` line with one text block; the system prompt append is
passed per process but the engine renders the prompt once per conversation and reuses it on every resume until a compaction renders
it again (ADR 0025; from which launch's flags is not determined), so it carries nothing that changes within a session; `--mcp-config`
names `<bf>/share/empty/mcp.json`, an empty map shipped with Broodforge and reached through the existing `<bf>` bind (ADR 0022
companion). The `fake` replays a fixture directory: `turn-<n>.jsonl` files of verbatim stream-json lines, an optional per-line delay
in `fixture.json`, each `TurnRequest` received written as `received-<n>.json` for assertions; `interrupt()` ends the current file early
with `exit` carrying `interrupted: true`. A recorded real-engine transcript is a fixture as captured (ADR 0020's spike).

## The PreToolUse hook

The whole contract is `03-hook-contract.md`: how the engine runs the hook and reads its exit codes (exit 2 blocks,
everything else falls through, so the hook catches everything and exits 2), the `BROODFORGE_*` environment, path
canonicalisation and the credential-path deny, the policy table per reach and mode (reads path-checked; web tools never
read class), and the decision order (reach deny before the pending answer). `policy` holds the table.

## Configuration

JSON, parsed by the runtime, no dependency; a key beginning with `//` is ignored at every level, which is how
the owner comments. Files under `config/`: `instance.json` and one `projects/<project id>.json` per project.
`config check`, `reload` and last-good are ADR 0021's. A project id matches `^[a-z][a-z0-9-]{0,31}$`, is set
once and never changed; a rename is a new file plus `worktree forget` for the old rows.

```json
{ "schemaVersion": 1, "instanceName": "pc",
  "credentials": { "keyFile": "C:/ProgramData/Broodforge/pc.key" },
  "discord": { "mode": "live", "applicationId": "…", "guildId": "…", "botCredentialId": "cred-…", "noticeChannelId": "…" },
  "engine": { "path": "C:/ProgramData/Broodforge/engine/claude.exe", "version": "2.1.300",
              "gitBashPath": "C:/Program Files/Git/bin/bash.exe", "fakeFixtures": null },
  "spawn": { "backend": "same-account", "interruptTimeoutSeconds": 20 },
  "paths": { "install": "…" }, "audit": { "fileSink": null },
  "relay": { "loginByDirectMessage": false },
  "roleGroups": { "trusted": ["role id"], "members": ["role id"] },
  "defaults": { "idleTimeoutMinutes": 0, "promptTimeoutMinutes": 0, "subagentPromptTimeoutMinutes": 60, "mode": "prompt",
                "harness": "claude-code" },
  "privacy": { "never": ["…"], "allow": ["broodforge"], "identities": ["Name <email>"] } }
```

```json
{ "id": "broodforge", "name": "Broodforge",
  "repo": { "canonical": "<root>/projects/broodforge", "remote": "origin", "defaultBranch": "main",
            "forge": "github", "gitCredentialId": "cred-…" },
  "handoff": "pull-request", "handoffFallback": "push", "workflow": { "inject": "repository", "hooks": ["PreToolUse", "PostToolUse"] },
  "venue": { "category": "<category id>", "endedCategory": "<category id>", "summaryChannel": null },
  "channels": { "<discord channel id>": {
      "reach": "code", "roles": { "start": ["trusted"], "contribute": ["members"], "answer": ["driver"], "land": ["trusted"] },
      "mode": "prompt", "harness": "claude-code", "idleTimeoutMinutes": 60, "promptTimeoutMinutes": 5,
      "subagentPromptTimeoutMinutes": 30, "model": null, "effort": null } } }
```

Rules: a role list holds group names from `roleGroups` or raw role ids; `"driver"` under `answer` means the driver only
(R-25). A channel inherits `defaults` for a key it omits. `idleTimeoutMinutes` and `promptTimeoutMinutes` 0 (or absent
from `defaults`) is never, the default: a session does not end for inactivity, a prompt waits for its answer (each is a
timer of a year, the cap on any timeout); a negative value is an error; a value above 525600 (a year) is capped there
with a warning from `config check`, `config reload` and `serve`. `subagentPromptTimeoutMinutes` inherits the same way
and bounds a subagent's prompt, the one wait that holds an engine process (ADR 0029 rule 6): absent from both files it
is 60; 0 and a negative value are errors naming the key, not never, from the same three; a value above 1440 (a day) is
capped there with a warning. `mode` is `prompt`, `policy` or `auto` (ADR 0020 as
amended 2026-11-01; `03-hook-contract.md`, Auto mode), in `defaults` and per channel alike; `harness` is `claude-code` or `fake`; `handoff` is
`pull-request` (default), `push` or `main` (ADR 0028: a fast-forward of the reviewed sha onto `repo.defaultBranch`);
`handoffFallback` is `push` (default) or `pull-request`, what a `main` end falls back to when the land refuses, an
error with any other `handoff`; `roles.land` is the channel's list of who may land on the default branch, absent
meaning nobody (`config check` warns on a `main` project whose channel has none, and on a path remote that is a
checkout with the default branch checked out, which refuses every push to it); `workflow.inject` is `repository` (default) or `none` and `workflow.hooks` lists
only `PreToolUse` and `PostToolUse`, none by default (ADR 0025 rule 6); `venue.category` is the category id sessions are
created under, `venue.endedCategory` the one an ended session's channel moves to until its deletion (setup's
`Ended sessions`; empty: it stays, `04-ux-session-end.md`), `venue.summaryChannel` optional, also receiving each summary and transcript; `discord.mode` is `live` or
`dry-run`; `engine.fakeFixtures` is the `fake`'s fixture directory. The panel message id is recorded per project channel
in the store when `panel post <channel id>` runs: a project has several channels, and the bot never writes the owner's
config files (ADR 0021). `credentials.keyFile` names the store key (ADR 0022; the default per host and the
`BROODFORGE_KEY_FILE` override are the ADR's). `relay.loginByDirectMessage` is `false` unless a person edits it: no command or setup step sets it, the bot reads it at each `/credential login`, a reload switches it (to `false`: the logins in flight are cancelled), `config.Import` never carries it, and the bot warns while it is on; read `05-debug-interface-credentials.md` (The relay key and Claude's terms) before setting it. `engine.version` must equal the version parsed from the binary's
`--version` output (the leading dotted number of `2.1.296 (Claude Code)`), else a refusal naming both. A channel id in
two project files is a `config check` error (R-07). Every credential id named must exist (ADR 0021).

## Git: trees, branches, attribution, handoff, landing

Moved by topic to `03-architecture-git.md` on 2026-10-31 (ADR 0028): the session id, branch, tree and
ref names; attribution and the trailer rules; the check at handoff; the end of session per `handoff`
(`pull-request`, `push`, and `main` with its fallback); and landing, the one `Land` procedure the end,
`/session land`, `session land` and the push word call, with its gate (the `roles.land` role and the
review fact pinned at the reviewer call's `defer`), its lock and its refusal codes.

## Process model per host

| | Linux droplet | Windows PC |
|---|---|---|
| Bot (`broodforge serve`) | user `broodforge`, systemd unit with `KillMode=mixed` (ADR 0022); a same-account root's boot start: the owner's user unit or crontab line running `serve --restart` | account `broodforge`, Task Scheduler, run whether logged on or not; a same-account root's boot start: the owner's own task `Broodforge-<instance>` running `serve --restart` (ADR 0027, Amendments 2026-11-27) |
| Engine, hook, clone, bundle | user `broodforge-engine` through `sudo -n` and bwrap | the same `broodforge` account, `same-account` backend |
| Nightly backup job | systemd timer as `broodforge` | Task Scheduler as `broodforge` |
| Debug CLI | any shell as `broodforge` | an elevated PowerShell (reads and `stop`; writes through `setup`, relaunched as `broodforge`, ADR 0027); the owner's own account for scratch runs |
| Control socket | `data/control.sock`, directory `0700` | named pipe `\\.\pipe\broodforge-<instanceName>` |

Startup, in order; a failure at any step is a refusal naming the step, exit 1: (1) the instance root from the flag or environment
variable (ADR 0021); (2) `config/` or last-good (ADR 0021), parsed and validated except for credential ids, then a probe of step 8's
address: anything but nothing listening refuses `start-control` before any write, so a second bot never reconciles the first's
sessions, and the bot then listens there, answering every command but `control echo` with `starting` until step 8 (ADR 0027,
amendment of 2026-11-25, (f)); (3) the key file the config names or `BROODFORGE_KEY_FILE`, the credential store, then the config's credential ids against it
(ADR 0022); (4) `data/store.sqlite` and migrations; (5) the engine binary and version; (6) `spawn preflight`; (7) reconciliation (ADR 0021),
then every interrupted session held in memory so `end` reaches it (ADR 0026); (9) the Discord gateway; (10) the
interrupted notice in each interrupted session's venue, the start-up report to the notice channel if set; (8) after 9 and 10 and the
coalescer's start, the control handlers' registration, which ends `starting`.

Signals and leftovers. The spawn backend starts every engine (the `sudo` child on Linux) detached in its own process group, so a
terminal's Ctrl-C reaches the bot alone and the bot interrupts each turn through the backend; `KillMode=mixed` makes `systemctl stop`
do the same (SIGTERM to the bot only, SIGKILL to the rest of the cgroup after `TimeoutStopSec`). After a bot crash, systemd kills the
leftover engines with the unit; on Windows the bot sits in a kill-on-close job object and each engine in its own, so a crash or `stop`
ends them (ADR 0023). The next start records those turns interrupted. `serve --restart`, the boot start's loop, asks its bot to `stop` over
the control address on SIGTERM or Ctrl-C and waits for it.

Shutdown (`SIGTERM`, Ctrl-C, or `stop` over the control socket): stop accepting messages and clicks,
interrupt every running turn through the spawn backend, end every relayed login (its child killed), mark every open session interrupted (R-17;
R-18 is later; `end` still runs the handoff, no new turns), post the interrupted notice where the
gateway allows, close the store, exit 0. After thirty seconds: exit 1, open sessions listed on stderr, reconciliation covers them at the next start.

## Debug surface attachment

Every CLI command but `serve` is a control-socket client; with no socket, read commands open the
store file read-only (ADR 0021) and write commands exit 1 saying the bot is not running. Linux: a
unix socket sessions cannot reach (`data/` is unbound and `0700`). Windows: a named pipe a
same-account session can reach, the gap ADR 0022 states. No TCP listener. A scratch root puts the
socket under its root; the pipe name comes from `instanceName`. 05 specifies the line shapes (`cmd` is `<group>.<command>`) and the error codes.

## Failure modes and what the user sees

The last column names a 04 flow, not its wording.

| Where | Failure | Behaviour | Flow |
|---|---|---|---|
| `discord` | Gateway drops, rate limited | disgo reconnects; events buffer per session and coalesce on return; a buffer over its cap drops only intermediate edits, never a new message (N-25) | none |
| `engine` | Binary missing, version or capability mismatch | refusal at start, exit 1 | operator |
| `engine` | Exit without `result` | turn interrupted, partial usage recorded, exit code kept | turn-failed |
| `engine` | `result` with `is_error` | turn ended as error; an auth error also ends the session through the normal ending sequence (summary, bundle handoff), discarding no work, and sets the credential `needs-login` (an API key keeps its status) | credential-needs-login |
| `hook` | Internal error, exit 2 | the engine blocks that call with the hook's stderr as the result, the turn continues, audit `action refused` from the `hook:` prefix | tool-denied notice |
| `hook` | Timeout | blocking under the settings entry's `"onFailure": "block"` (P39): the engine blocks the call with `failed; blocking because onFailure is "block"`, audit `action refused` with actor `hook`; on an engine before 2.1.295, non-blocking: the engine's default decides (C39), `decidedBy` `config`, audit `hook bypassed` | tool-denied (hook-bypassed on an older engine) |
| `spawn` | Preflight fails; interrupt timeout | refusal at start naming the sudoers block; tree killed and turn interrupted (ADR 0022) | operator; turn-interrupted |
| `credentials`, `git` | Key file missing or store unreadable; id removed or `needs-login`; clone fails | start refused; session start refused naming the credential or the clone error, no tree recorded | session-refused |
| `git` | Bundle, fetch or attribution check fails | handoff refused, tree kept, session stays open, commits listed | handoff-refused |
| `git` | Push rejected, request API error | audit `failed`, tree kept, `status` lists it, retry by `worktree handoff` | handoff-failed |
| `git`, `session` | A land refused: no land role, no review fact on the tip, the default branch moved, the canonical diverged, a push form that is not a landing form (ADR 0028) | nothing pushed, tree and session as they were; `land-not-allowed`, `land-unreviewed`, `land-not-fast-forward`, `land-canonical-diverged` or `land-bad-push` with its lift; on the push word a `deny` the model reads; at a `main` end every land refusal but the diverged canonical falls back to `handoffFallback` (ADR 0028 Amendments 2026-11-02) | land-refused (companion of ADR 0028) |
| `git` | A `main` push rejected by the remote (a race, branch protection, a checkout with the branch checked out) | audit `land` `failed`, `land-rejected` with git's line; mid-session the session goes on, at the end the fallback; the `config check` warning names the remote's lifts | land-refused; handoff-failed |
| `git` | The canonical's fetch fails at session start; its default branch has diverged from the remote | the session starts from the local branch, `session-started` carries `canonical` `stale`, `status --json` shows the last fetch (ADR 0022 companion, Clone step 0; a local branch ahead of the remote starts the same way, `canonical` `ahead <n>`, no venue line); diverged (neither contains the other): start refused `canonical-diverged`, nothing cloned, the row ended `refused: canonical-diverged` | canonical-stale; session-refused |
| `store` | Locked, corrupt, schema newer than the binary | refusal at start, exit 1 (ADR 0021) | operator |
| `config` | Invalid at start or reload | last-good or refusal (ADR 0021) | notice channel |
| `session` | Idle timeout | the end-of-session sequence; a refused handoff keeps the tree | session-ended |
| `session` | A store write fails mid-turn (a decision row, an audit event, the meter) | the failure does not end the turn; an `internal-error` event carries `store: <err>` and the call's tool, target and depth; `session tail` and the transcript show it, Discord posts nothing | none |
| `backup` | Snapshot or rehearsal fails | the nightly job's exit code; `status` shows the last good snapshot's age | notice channel |
