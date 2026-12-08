# Design

What we build and why. The documents here are authoritative for the build: code follows them, and
a change to one goes through the proposal loop (`.claude/agreement/major-decisions.md`).

Planned documents (added as we go):

| File | Purpose |
|------|---------|
| `00-vision.md` | What the app is, who it is for, what "done" looks like |
| `01-requirements.md` | Functional and non-functional requirements |
| `02-domain.md` | Core concepts, vocabulary, data model |
| `03-architecture.md` | Components and boundaries, the per-turn data flow, the engine adapter, configuration format, the process model per host, failure modes; the git section points to its companion |
| `03-architecture-git.md` | Companion to 03: session ids, branches, trees and refs, attribution and the trailer rules, the check at handoff, the end of session per `handoff` value, and landing (ADR 0028: the one `Land` procedure, its gate, lock and refusal codes) |
| `03-hook-contract.md` | Companion to 03: how the engine runs the PreToolUse hook and reads its exit codes, the hook environment, path checks, the policy table per reach and mode (the `reviewer` and `land` cells among them), the decision order, the resume with `updatedInput` |
| `03-hook-contract-prompt-tool.md` | Companion to the hook contract: the bot's side of the engine's control protocol on a prompt-mode process (ADR 0029 as amended 2026-11-07): the stdio prompt tool and the stdin lifetime, the `control_request` and the answers, a request open at `result`, Stop and the interrupting deny, the sources and deciders, the `prompt-*` fixtures |
| `04-ux.md` | The Discord flows, venues, buttons and message wording, Ticket Tool as the reference; a proposal with every owner decision marked and collected at the end |
| `04-ux-login-relay.md` | Sibling of 04: lines of the direct-message login relay first written outside 04 (the empty-exit failure, stopping, another member's sign-in, not recorded, a button or form the bot did not send), approved 2026-11-28 |
| `04-ux-session-start.md` | Sibling of 04: the header the agent's prompt opens with (`session show --header`) and the not-started flow when a project hook's runtime is missing (ADR 0025) |
| `04-ux-session-controls.md` | Sibling of 04: the driver's switches in the venue (policy mode, model and effort, the idle timeout) and the pinned header's three select menus for model, effort and mode |
| `04-ux-session-end.md` | Sibling of 04: ending a session (the sequence, the summary and transcript, the interrupted session's summaries), the WIP commit of a dirty tree at the end, and `[End and discard]` with its confirm, `refs/aborted/<id>` and the discard's summary |
| `04-ux-setup.md` | Sibling of 04, the terminal's wording: what a guided `broodforge setup` prints (ADR 0027 as amended 2026-11-25): the conventions, each text's status (approved, or pending the owner's review), and the steps from the root to the channels |
| `04-ux-setup-start-and-sign-in.md` | Second half of `04-ux-setup.md`: the role pick, the token for pushes and what the clone and the push check print, the check, the boot-start question (ADR 0027 as amended 2026-11-27), the start, the first sign-in on a same-account root, and the owner's record with the list of texts waiting for his review |
| `05-debug-interface.md` | How agents drive, observe, and reproduce every feature from a terminal |
| `05-debug-interface-discord.md` | Companion to 05: the Discord adapter's drive, observe, reproduce and isolation, including the `discord` commands |
| `05-debug-interface-discord-live.md` | Sibling of the Discord companion: `serve --discord live` (the gateway, the sweep, the REST surface), the one stderr line per inbound event and its outcomes, every interaction acknowledged, the held interrupted sessions (ADR 0026) |
| `05-debug-interface-discord-list.md` | Sibling of the Discord companion: `discord list`, read-only over REST (the bot, its guilds, one guild's categories, text channels and roles with the bot's permissions per use and the venue marks), the source of the guided setup's picks |
| `05-debug-interface-git.md` | Companion to 05: the git handoff's drive, observe, reproduce and isolation, including `worktree check\|bundle\|handoff`, the askpass helper and the commit-msg and pre-push hooks |
| `05-debug-interface-setup.md` | Companion to 05: `broodforge setup`'s drive, observe, reproduce and isolation (the steps' lines, `--check`, `setup <step>`, `--discord dry-run`, the held control address and `status`'s `config: setup`), the surface itself being ADR 0027's companion |
| `05-debug-interface-setup-boot.md` | Sibling of the setup companion: `setup boot` (the boot start of a live same-account root: the task, the user unit or the crontab line, `--status`, `--remove`, `--print`, `--register`), the step `boot` and `serve --restart`, the loop every boot start runs (ADR 0027, Amendments 2026-11-27) |
| `05-debug-interface-dev-instance.md` | Companion to 05: the kept development instance on the owner's PC (root, instance `dev`, dry-run, the owner's engine, this repository as its project), what distinguishes it from scratch and from the service instance, the agent's loop (the `run` skill), the owner's one credential step |
| `05-debug-interface-session.md` | Companion to 05: registration and participants, the session commands (`session start\|send\|show\|tail\|list` and the rest), the trace summaries and deciders `session tail` shows, prompt-mode defer and resume |
| `05-debug-interface-credentials.md` | Companion to 05: the `credential` commands, the host sign-in (`credential login <id>` running the engine's own sign-in in the caller's terminal, `--done`, `--print`; P50), the direct-message login relay's drive, observe, reproduce and isolation (P51), and `relay.loginByDirectMessage` with the terms an operator reads before switching it on (ADR 0020 as amended 2026-11-27) |
| `05-cli-conventions.md` | Companion to 05: the one binary and its flags, the control-socket wire format, output and exit-code rules, `--expect`, the scratch root, the shared isolation rules |
| `06-platforms.md` | Target hosts, what each asks of every part, the sharing strategy between hosts, and the major choices bundled into proposal loops |
| `07-spike-plan.md` | The spike that tests claims C25 to C39 of ADRs 0020 and 0022 before application code: per claim the host, the owner step first, the commands, the evidence, the fallback; the throwaway `spike/` code and the fixtures kept; cost; exit criterion |
| `07-spike-droplet.md` | Companion to 07: the droplet half of the spike: packages and layout under the instance root, the bwrap route for setup and hook mode, and the claims that need the two users (C30 to C35, C38, C29, the droplet repeats of C27 and C39) |
| `08-implementation-plan.md` | The ordered coder passes for `cmd/` and `internal/`, from the toolchain to the held Linux backend: per pass what it implements, the files, the proof command, dependencies, size, and whether the owner sees its output; the facts the findings hold that the design docs do not |
| `08-implementation-plan-discord.md` | Companion to 08: the Discord passes P11 to P12d (the dry-run renderer and outbox, the live gateway, model and effort from Discord, the header's select menus, the held sessions, the audited refusals and the inbound log), under 08's conventions |
| `08-implementation-plan-session-workflow.md` | Companion to 08: the passes P15 to P19 that follow ADR 0025 (the session never pushes, the push scan, the workflow copy and probe, the hook child chain, injection in a session), under 08's conventions |
| `08-implementation-plan-setup.md` | Companion to 08: the passes P20 to P26 that build ADR 0027 (the Windows host spike, `setup` host-neutral, the Discord steps, `setup host` on Windows, `config export` and `--from`, `setup login`, the droplet), the machines each verifies on, and which pass lands each command, under 08's conventions |
| `08-implementation-plan-setup-guided.md` | Companion to 08: the passes P41 to P48 that build ADR 0027's amendment of 2026-11-25 (the reader's open of the credential store, `serve` listening at its probe and answering `starting`, a git that can ask nothing and the push check, `discord list`, the guided run with the practice repository and the picks, the engine search, the start, the same-account sign-in), each with the file of the second setup design it takes as reference, under 08's conventions |
| `08-implementation-plan-setup-boot.md` | Companion to 08: the pass P49 that builds ADR 0027's amendment of 2026-11-27, after P47 (the loop `serve --restart`, `setup boot` with its status, remove, print and elevated register forms, the `boot` step and its question before the start, the installed copy, the Windows task, the systemd user unit and the cron line), the owner's open question it waits on and its precondition, under 08's conventions |
| `08-implementation-plan-credential-login.md` | Companion to 08: the passes P50 and P51 from the owner's decision of 2026-11-27 (`credential login <id>` in one line that runs in every shell; the direct-message login relay built, off by default and enabled only by hand, with the terms paragraph its commit carries), under 08's conventions |
| `08-implementation-plan-engine-stream.md` | Companion to 08: the passes P28 and P29 from the 2026-10-29 triage (the `rate_limit_event` line as a `rate-limit` event with a per-credential meter; the unknown event shrunk to its type, subtype, length and head), under 08's conventions |
| `08-implementation-plan-canonical.md` | Companion to 08: the passes P30 and P31 from the 2026-10-29 triage (the canonical fetched and fast-forwarded before the clone; the review fact of ADR 0025 rule 7 measured against the sha the bot bundled at the reviewer's launch), under 08's conventions |
| `08-implementation-plan-golden-sessions.md` | Companion to 08: the pass P32 (golden sessions: a recorded session's events replayed through the dry-run renderer by `discord render --golden`, its outbox and transcript diffed against the blessed ones, `--update` to re-bless, one transcript per session, the P11 replay fixtures promoted and one golden captured on the dev root), under 08's conventions |
| `08-implementation-plan-landing.md` | Companion to 08: the passes P33 to P37 that build ADR 0028 (the `reviewer` cell and the pin at the defer; `Land`, `handoff: main`, `roles.land` and `session land`; the `land` cell, the push-word parse and the resume with `updatedInput`; `/session land` in the venue; the subagent probe), under 08's conventions |
| `08-implementation-plan-auto-mode.md` | Companion to 08: the pass P39 that builds ADR 0020's amendment of 2026-11-01 (the engine's `auto` as the third mode: the config value, the hook's `pass`, `--permission-mode auto` per process, the switch and menu, the `engine` decider, the two shapes of the classifier's ask and the one real turn that closes C40), under 08's conventions |
| `08-implementation-plan-subagent-prompt.md` | Companion to 08: the pass P40 that builds ADR 0029 as amended 2026-11-07, five briefs (the hook's `agent_id` and the subagent `reviewer` deny; the spike's fixtures imported; the stdio tool, the stdin writer and its lifetime; the pending requests, the bound, the drop at `result`, Stop and the deciders; the defer fixtures re-recorded on the owner's word), under 08's conventions |
| `proposals/` | Draft proposals for major choices; each gets a critic pass before becoming an ADR |
| `decisions/` | Architecture decision records (ADRs), one per decision |

Major choices (language, toolkit, API, storage, protocol, build system, core dependencies) follow
the proposal, critic, ADR process in `.claude/agreement/major-decisions.md`. Technical choices are
settled by agents; what humans see and touch is settled with the user.

Decisions so far (this project's own; Hatchery's records are in
[`../hatchery/decisions/`](../hatchery/decisions/README.md)):

- [0020 Harness, language, library, toolchain](decisions/0020-harness-language-library-toolchain.md):
  the Claude Code CLI the owner installs, run as one `-p` stream-json process per turn and
  resumed by session id, behind an adapter interface with a recorded-transcript fake; TypeScript
  on Node 24, discord.js, `better-sqlite3`, npm and `node:test`; policy mode and prompt mode
  through one `PreToolUse` hook (`deny`, `allow`, `defer`); `--setting-sources user` on every
  process; usage as `modelUsage` deltas; subscriptions as a per-user config dir the user logs
  into (no stored tokens, relay off by default), API keys as env. The Agent SDK waits on a
  license exception and a clean Windows interrupt. Five spike claims it must check. Amended 2026-11-27 on the
  owner's decision: the direct-message login relay is built by P51, stays off by default and is enabled only by hand,
  never by setup; enabling it is the operator's responsibility under Anthropic's terms, the question whether a
  relayed sign-in is "Anthropic's own flow" still unasked and unanswered.
- [0021 Storage](decisions/0021-storage.md): one SQLite file in WAL mode for records, usage and
  the audit log (append-only table, scoped as forensics, with a file sink and a nightly JSONL
  export); configuration in owner-edited files with immutable project ids and a last-good
  fallback at start; scratch as a generated temp instance root kept on failure; reconciliation
  never changes a worktree state from a path check. Companion
  [backup and restore](decisions/0021-backup-and-restore.md): snapshot, backup set, restore from
  an empty host, rehearsal. Hands 0022 the harness-owned-state and worktree-placement constraints.
- [0022 Session isolation and credential storage](decisions/0022-session-isolation-and-credential-storage.md):
  on the droplet two unix users, `sudo -n` into bubblewrap with binds built from the reach, the
  settings file re-bound read-only, SIGINT through a second sudoers line, the subprocess scrub and
  the engine's sandbox as mitigations; on the PC the whole instance under a second standard
  account from Task Scheduler, gaps stated; one AES-GCM store with the key outside the backup set;
  a shared clone per session handed back as a git bundle, the bot never opening a session's
  repository; WSL2 and a per-turn cross-account Windows spawn deferred. A table of spike claims. Amended
  2026-11-27: `credential login <id>` runs the engine's sign-in itself; the relay's shape (each member for
  their own credential, the link by direct message, the code through a form, nothing kept, bounded).
  Companion [Linux spawn and handoff](decisions/0022-linux-spawn-and-handoff.md): the bind list,
  sudoers, entry wrapper, signal path, clone and bundle steps.
- [0023 Language for the long term](decisions/0023-language-for-the-long-term.md): under the
  owner's principle of 2026-10-16, Go replaces 0020's TypeScript bundle for the bot, the debug
  CLI, the hook and the tests: a pinned toolchain, disgo behind a narrow `discord` package with
  arikawa as the exit, zombiezen over modernc for SQLite with the audit authorizer, x/sys job
  objects on Windows, the standard library elsewhere, one static binary per host that is also the
  sandbox entry wrapper; `-race` on both hosts; the engine
  stream never refuses an unknown field; 0020's Agent SDK route closed. Amends 0020, 0021 and the
  0022 companion.
- [0024 Decanted from Hatchery](decisions/0024-decanted-from-hatchery.md): the provenance record:
  the `Hatchery base:` line the updates patch from (ADR 0016 of the base), the licence kept, and
  the departure table of base-owned files this project edits, each with its carry-back.
- [0025 Session workflow composition](decisions/0025-session-workflow-composition.md): a Discord
  session composes the bot's contract (a precedence header, the hook, attribution, the push) with
  the repository's own workflow, copied per session from the canonical's default branch and
  injected by `--append-system-prompt-file` and `--agents`; repository `PreToolUse` and
  `PostToolUse` hooks run only as deny-only children of the bot's hook, code reach, opt-in per
  project; a session never pushes (`pre-push` and `pushurl`); every push is scanned; the driver
  process coordinates; the trailer list lives in the `commit-msg` hook alone; the PC keeps a gate
  outside the session. Skills by plugin and the landing ideas deferred with triggers; `auto` mode
  out of scope, its own proposal from its idea file. Companion
  [refusals and checks](decisions/0025-refusals-and-checks.md): the copy procedure, the runtime
  probe, the refusal texts and lifts, the open checks.
- [0026 Interrupted sessions held after a restart](decisions/0026-interrupted-sessions-held-after-a-restart.md):
  every `interrupted` row is loaded into the service's memory at start-up as a held session, so
  `end` works on it from Discord and the CLI as 03 and 04 promise, a refused handoff returning it
  to `interrupted`; every refusal the service returns is audited (the P12b carve-out gone); the
  gateway writes one stderr line per inbound event with its outcome and acknowledges every
  interaction; a refusal on an interrupted session has its own wording (the owner's).
- [0027 Setup in few steps](decisions/0027-setup-in-few-steps.md): one command, `broodforge
  setup`, does every scriptable step from "has the binary" to a bot online (the application
  flags, the invite, the config, the key, the credentials, the clone, the checks) and asks the
  rest with a shown default and a flag per prompt; the bot creates its category, lobby, notice
  channel and the `Trusted` role by name (Manage Roles on the invite, default yes, removed by the
  owner at the end); `setup` holds the control address while it writes; `setup host` is the
  elevated host part, on the PC creating the `broodforge` account with a generated password under
  `%ProgramData%`; `setup login`, `setup service`, `config export` and `setup --from`. Owner's
  answers 2026-10-26; amends 0022; a simple same-account PC default rejected. Companions
  [setup commands](decisions/0027-setup-commands.md) and [`setup host`](decisions/0027-setup-commands-host.md). Amended
  2026-11-25 after a second setup design was compared with this one
  (`../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md`): a guided run on a terminal, a practice
  repository as the default, picks from lists where the owner declines the create, a `start` step, `serve`
  listening at its probe, a sign-in step for a same-account root (ADR 0020's relay hold lifted for the host);
  companion [the guided run](decisions/0027-setup-guided.md). Amended 2026-11-27 on the owner's answers of that
  day: a live same-account root may be started with the computer under the owner's own account, a yes/no before
  the `start` step and the command `setup boot` (a Task Scheduler task registered through a prompt setup raises
  itself, a systemd user unit with linger, cron as the fallback), the restarts by `serve --restart` in the
  binary, the task running a copy outside any checkout; `setup host` and the `broodforge` account stay the
  later route; companion [the boot start](decisions/0027-setup-boot.md).
- [0028 Landing a session on the default branch](decisions/0028-landing-a-session-on-the-default-branch.md):
  one land procedure in `internal/git`, run by the bot from the canonical, that the session end,
  `/session land`, `session land <id>` and the push word from inside a session (a `Bash` `git push`
  the hook answers `defer`, resumed `allow` with `updatedInput` on success, `deny` on refusal) all
  call; `"handoff": "main"` as a fast-forward of the exact reviewed sha with `handoffFallback`; the
  gate a per-channel `roles.land` and P31's review fact pinned at the reviewer `Agent` call's
  `defer` (the bot bundles under its lock before the reviewer starts; a dirty tree never counts);
  no bot-side rebase; the second review per `main` land named as a departure from `one-review.md`;
  R-d (a bot-run review) and `git replay` deferred with triggers; amends 0025 rules 4, 7, 8 and the
  0022 companion's Handoff. Companion
  [refusals and push forms](decisions/0028-land-refusals-and-push-forms.md): the push forms, the
  `land-*` refusals and lifts, the `config check` warnings, the venue lines (wording: owner).
- [0029 A subagent's prompt in prompt mode](decisions/0029-subagent-prompt-in-prompt-mode.md): the
  engine ends a subagent at a hook `defer` under `-p`, so the hook reads `agent_id` and keeps `defer` for the
  coordinator's own calls only; a prompt-mode process runs with `--permission-prompt-tool stdio`, stdin held
  open, and a subagent's `ask`-cell call is answered in place on the engine's `control_request` (one venue
  prompt per request, the agent type named, `Allow <tool> this session` one list), bounded by a per-channel
  `subagentPromptTimeoutMinutes` with a deny-and-report on expiry and a deny-and-interrupt on Stop, end and
  shutdown; a subagent's `land` and `reviewer` calls are refused with a message in every mode; a hook `ask` that
  gets no request is detected and audited; the spike (C42, C44, C45 must hold) precedes any code; the stdio tool
  for every prompt deferred as its own proposal. Amends 0020, 0028 (Decisions 3 to 5, the Deferred item) and 03. Amended
  2026-11-07 with the spike's verdicts (every must-hold claim held, C46 failed): a request open at `result` is dropped and the
  process has one turn, the bot ends the turn itself after an interrupting deny, the bot's request record outranks the stream's
  `source`; the spec in `03-hook-contract-prompt-tool.md`, the build P40.
- [0030 Handoff: the split shape](decisions/0030-handoff-split-shape.md): several coordinator sessions in two
  checkouts work `main` at once, so the split shape of `split.md` is taken: `docs/HANDOFF.md` is the map, each
  stream is `docs/handoff/<stream>.md`, no fixed file and no `@` line; five streams at the switch; no base file changes.

The rest of `docs/` (handoff, ideas, reference, findings) is mapped in [`../README.md`](../README.md).
