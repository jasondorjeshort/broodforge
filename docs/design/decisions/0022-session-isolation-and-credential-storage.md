# 0022. Session isolation and credential storage: two users and bubblewrap on the droplet, one account on the PC, an encrypted store, shared clones handed back as bundles

Date: 2026-10-14
Status: accepted

Record: proposal `../proposals/0022-session-isolation-and-credential-storage.md` and
`../proposals/0022-critic-review.md` (its verification table is authoritative on the facts).
Companion: `0022-linux-spawn-and-handoff.md` (ownership, sudoers, bind list, entry wrapper, signal
path, clone and bundle steps; the living spec).

## Context

ADR 0020 fixed one `claude -p` process per turn with the spawn call as the isolation wrapper, the
two credential shapes, no stored tokens, and a `PreToolUse` hook deciding from its environment;
ADR 0021 fixed the instance root and handed over where working trees and config directories land
relative to the backup set. Reach must be enforced by the host (N-14), what a session sees of its
own credential stated per host (N-15), a weaker Windows reach is acceptable and a weaker Linux
reach is not, the owner's `~/.claude` is never touched, and the first version is due within days.

Verified by the critic (sources in the review): the engine reloads `permissions` and `hooks` from
watched settings files while running; `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` strips credential-like
names from the engine's subprocesses on both hosts; the engine's sandbox is Linux-only, Bash-only,
off by default, and can deny a named file; git refuses to clone from, open or serve a repository
owned by another user unless `safe.directory` names it; bwrap handles no signal and
`--die-with-parent` is SIGKILL; sudo logs the full command line; Ubuntu 24.04 restricts
unprivileged user namespaces by AppArmor and ships no `bwrap` profile, Debian 12 does not;
`CreateProcessWithLogonW` fails from a non-interactive service; AES-256-GCM in Node, DPAPI in
Windows PowerShell 5.1 and the engine's honouring of `GIT_AUTHOR_*` were confirmed by runs.

Rejected, reasons in the proposal: ambient capabilities for the spawn; `systemd-run` as the first
layer (same-uid sessions see each other before systemd 257); a container per session (revived by
R-47); the OS secret services; a plain-text store; git worktrees off the canonical (a session
could move `main` or plant a hook the push runs under the credential); `--clearenv` with
`--setenv` for the key; a per-turn cross-account Windows spawn as the first version (W1, the step
after); WSL2 on the PC (rejected for the first version; the owner may reopen it, since it changes
what they install).

## Decision

Linux, enforced by the host. Two users: `broodforge` runs the bot and owns the instance root
(`broodforge:broodforge-engine 0710`, so the engine user can pass through it and nothing more)
with `config/`, `data/`, `backup/`, `credentials/` at `0700` and `settings/` at `0750` with the
engine group; `broodforge-engine` runs every engine process and owns `harness/<credential id>/`
and `sessions/<session id>/` (`0750`, `broodforge` in the engine group); canonical checkouts
under `projects/<project id>/` are `0750 broodforge:broodforge-engine`. The spawn is `sudo -n -u
broodforge-engine /usr/bin/bwrap ... broodforge engine-entry -- claude -p ...`, the environment
carried by sudoers `env_reset` plus an `env_keep` list generated from code, two `NOPASSWD` lines
(`/usr/bin/bwrap`, `/usr/bin/kill`) and nothing else. Binds per reach are the companion's: system
(including the resolver's `/run/systemd/resolve`), engine, Node, Broodforge and the canonical
checkout read-only; `sessions/<id>/home` as `HOME`; `sessions/<id>/tree` read-write for code
reach, read-only for read-only reach; the bot-written `settings/<session id>.json` bound read-only
over the engine's `settings.json`, wherever the credential kind puts it; for a subscription the
config directory read-write with the directories the engine writes per session bound from
`sessions/<id>/cfg/` and the names it loads instructions from bound read-only and empty; fresh
`/proc`, `/dev`, `/tmp`; pid, ipc and uts unshared; network shared. The entry wrapper exits 1
naming the variable unless exactly one of `CLAUDE_CONFIG_DIR` and `ANTHROPIC_API_KEY` is set;
instance start runs the spawn with `engine-entry --check` and refuses to start if a kept name is
missing, printing the sudoers lines expected. Interrupt: find the `claude` descendant of the sudo
child in the host process tree, `sudo -n -u broodforge-engine /usr/bin/kill -INT <pid>`, expect a
`result`; after a timeout kill the sudo child (the tree dies through `--die-with-parent`),
recorded as interrupted per ADR 0020. Creating and deleting `harness/<id>` and `sessions/<id>`
and bundling a session are `engine-entry` maintenance commands through the same route.

Linux, engine mechanisms on top (mitigation, not boundary). Every engine process gets
`CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1`; no name on the kept list except the two credential names
contains `TOKEN`, `KEY`, `SECRET` or `PASSWORD`. The written `settings.json` carries
`sandbox.enabled`, a `credentials.files` deny for `.credentials.json`, `allowUnsandboxedCommands:
false` and `failIfUnavailable: true` once C33 holds; until then the block is absent and the key is
hidden from `env` only. The operator installs `bubblewrap`, `socat` and, on Ubuntu 24.04, the
Claude Code-documented unconfined-userns AppArmor profile for `/usr/bin/bwrap`, the path the engine
must use. 05 must not expose an unauthenticated localhost HTTP surface while sessions run: a unix
socket under `data/` or a token sessions cannot read.

Windows. The installed PC instance runs entirely as a local standard account `broodforge`: the
instance root, the key file and the canonical checkouts in its profile, the engine installed for
it, started by a Task Scheduler task with "run whether user is logged on or not". Sessions are
the same account: a session's Bash reads the key file, the store, every config directory, can
rewrite its `settings.json` mid-turn and can reach the debug transport; the owner's profile,
`~/.claude` and checkouts are unreadable by default ACLs. The scrub and the written
`settings.json` without a sandbox block apply; interrupt is the ADR 0020 tree kill. Development
and scratch runs stay under the owner's account with the same-account backend.

Both hosts. The spawn interface has two backends chosen at start, `same-account` (Windows, scratch
on both hosts) and `linux-sudo-bwrap`; nothing else differs. Store: `credentials/store.json`, one
AES-256-GCM entry per credential id with the id as AAD, written by temp file and rename by the bot
only, read by open-read-close; the key is 32 bytes in the file the instance config names (default
`/etc/broodforge/<instance>.key` at `0400 broodforge`; `%LOCALAPPDATA%\Broodforge\<instance>.key`
of the bot's account), `BROODFORGE_KEY_FILE` overrides, `credential init` writes and prints it
once, a missing key refuses start naming the config key (exit 1); it holds the bot token, API keys
and the per-project git credential (R-36). Delivery: `ANTHROPIC_API_KEY` or
`CLAUDE_CONFIG_DIR=harness/<credential id>` on the engine process only; `settings/<session
id>.json` rewritten from the template before every process, outside every session bind;
`.credentials.json` and `.claude.json` excluded from the nightly backup by name as "users log in
again" (C36 may lift `.claude.json`); `credential login <id>` prints the exact command; the relay,
off by default, runs the login through the spawn backend and maps Discord `50007` to "enable
direct messages from server members and retry". Every engine process gets the four `GIT_AUTHOR_*`
and `GIT_COMMITTER_*` variables, all the driver's.

Working trees. One shared clone per session: `git -c safe.directory=<canonical> clone --shared
<canonical> sessions/<id>/tree` on the session's branch, run by the engine side; the bot sets
`refs/sessions/<id>` in the canonical to the base commit at start. Read-only reach gets the same
clone bound read-only. Subagent worktrees are `git worktree add` inside the clone. Handoff: the
engine side writes `sessions/<id>/out.bundle`; the bot fetches it into `refs/sessions/<id>` in the
canonical, checks every new commit (author is the driver; R-32 trailers present) and refuses the
push listing the commits otherwise, then pushes or opens the pull request from the canonical with
the git credential in that one git process's environment through `GIT_ASKPASS`. The bot never opens
a session's repository; no session writes the canonical. The same route on Windows. R-30's
"worktree" is read as a cheap, isolated per-session tree with subagent worktrees inside it.

Debug commands by working name (05 fixes names and transport): `credential init|add|remove|
list|login`, `session start --reach <name>`, `session reach-report <id>` (computed from the bind
list), `worktree bundle <id>`, `worktree handoff <id>`, `spawn preflight`; exit codes per N-07.
Out of scope: the hook's environment names, config format and branch naming (03); the debug
transport (05); the deny text's wording and the committer identity (04 and the owner).

Deferred, with triggers: L3 outside L2 (a runaway, or the owner wants memory and CPU caps);
`--unshare-net` with a proxy allowlist (the owner requires egress control); a container per
session (R-47); W1 (a clean `Start-Process -Credential` spike from a scheduled task);
`systemd-creds` for the droplet key (the owner wants it off the filesystem); WSL2 (the owner
wants the droplet's reach on the PC); an automatic trailer rewrite at handoff (03).

Conditions the first implementation must check (living table; the coordinator records each
result here when the spike's finding lands, the one amendment this ADR allows):

| Claim | What the spike shows | Result |
|---|---|---|
| C30 | Droplet, each reach: `ls`, `env`, `cat` of the instance root, another session's directory and the canonical from inside show nothing beyond the bind list; writes under read-only reach return `EROFS`; `getent hosts api.anthropic.com` resolves and `curl -sS https://api.anthropic.com/` gets an HTTP response from inside | open |
| C31 | Both credential kinds: the session overwrites, `rm`s and `mv`s over `settings.json` mid-turn; each fails (`EROFS` or `EBUSY`) and the hook keeps firing | open |
| C32 | `sudo -n -u broodforge-engine kill -INT <pid>` mid-turn yields a `result` with `modelUsage` | open |
| C33 | Under the named AppArmor profile the engine's sandbox starts inside the outer bwrap; `cat .credentials.json` from Bash is denied; `failIfUnavailable` refuses when the profile is absent | open |
| C34 | Under the scrub, `env` in Bash shows no `ANTHROPIC_API_KEY` or `CLAUDE_CONFIG_DIR` on both hosts and the hook still receives every `BROODFORGE_*` variable | holds on the PC for Bash, 2026-10-16: no `CLAUDE_CONFIG_DIR` in Bash, every `BROODFORGE_*` name in the hook; the hook loses `CLAUDE_CONFIG_DIR` too (Amendments from the spike); key half and droplet open |
| C35 | On the distro's git: a plain `git clone` by the engine user of the bot-owned canonical dies on dubious ownership (the reviewer could not reproduce this on git 2.56 for Windows, whose ownership check differs; the critic's V8 cites `clone.c`), the companion's `-c safe.directory` form succeeds; a commit inside the sandbox has author and committer the driver; the bundle fetches into `refs/sessions/<id>` | holds on the PC half, 2026-10-16: the `-c safe.directory` clone, the commit under the four variables and the bundle fetch into `refs/sessions/<id>` carry the spike identity in all four fields; the dubious-ownership half needs the droplet's two users |
| C36 | What `.claude.json` holds after a login (secret or not) | holds on the PC, 2026-10-15: metadata and a feature-flag cache, no key named like a secret; the exclusion stays (Amendments from the spike); droplet open |
| C37 | PC: the instance under `broodforge` from a scheduled task with no interactive session runs a turn; `taskkill /T` ends the tree; the owner's profile is unreadable from a session's Bash | open |
| C38 | Pinned engine, subscription: a turn's file access under the config directory (`strace -f -e trace=file` on the spawn) names no written directory off the per-session list but the credential's and no read instruction source off the loaded list; a `CLAUDE.md`, `agents/x.md` and a shell snapshot planted in the shared directory by one session are invisible to a second session of the same credential; the token refresh still succeeds under the binds | open |

An implementation that finds C30, C31, C35 or C38's planted files visible stops and reports; an
unlisted name C38 finds is added to its list; C33 failing drops the sandbox block and keeps the
scrub; the spike's output is a finding promoted to this file.

## Consequences

Easier: on the droplet the bot's secrets, the store, the key, other sessions' trees, homes and
transcripts, and other projects are unreadable by a session by permission and bind, not by
instruction; the hook cannot be dropped mid-turn, because its settings file is the bot's and bound
read-only; the bot never runs git against a session-controlled repository; one bundle route and
one spawn interface everywhere; `reach-report` is computed from the bind list the spawn uses.

Harder or costly: two users, two sudoers lines, three packages and an AppArmor profile on the
droplet; a second Windows account the owner creates and logs into once; a checkout and seconds of
clone and bundle per session; the bind list, the two config-directory lists, the `env_keep` list
and sandbox keys track engine releases; sessions sharing a credential still share its credential
files and whatever the two lists miss; the Windows gap list is long; a session's own credential is
a mitigation on Linux and open on Windows; egress is open.

Must be maintained: the companion whenever a path, a variable or the engine's needs change; the
conditions table; the backup exclusions in 0021's companion; the operator entries per host.

Supersede when: the engine's sandbox gains a mode that wraps the engine itself; R-47 brings a
container runtime to the droplet; the owner reopens WSL2; Windows sessions must be isolated from each other.

## Amendments after review (2026-10-14)

- `<root>` is `broodforge:broodforge-engine`, not `broodforge:broodforge`: at `0710` the engine user could not enter it, so bwrap could bind nothing beneath.
- The hook's settings file is `settings/<session id>.json`, bot-owned, bound read-only over the engine's path for both credential kinds: the bot could not write into engine-owned `harness/<id>`, and an API-key session's settings sat in its writable home.
- Subscription sessions get per-session `projects/`, `shell-snapshots/`, `todos/` and empty read-only `CLAUDE.md`, `agents/`, `commands/`, `skills/`, `plugins/` over the shared config directory; C38 added: sessions of one credential could read each other's transcripts and plant instructions.
- `/run/systemd/resolve` bound (`-try`) and a network check in C30: Ubuntu 24.04 resolves through it.
- `worktree-create` and `worktree-remove` bind `sessions/`, not `<sess>`: bwrap refuses a missing source and a mount point cannot be removed.
- `harness-create` and `harness-remove` added: nothing created the engine-owned config directory.
- The clone is `git -c safe.directory=... clone`: `clone -c` writes the new clone's config, which `safe.directory` ignores. C35 records what the reviewer could not reproduce on Windows.
- The `TOKEN`/`KEY`/`SECRET`/`PASSWORD` rule is scoped to the kept list, so `BROODFORGE_KEY_FILE` stands; "exactly one" credential variable here and in the companion.
- `engine-entry` is the one subcommand in `sh`, so it can `exec` into the ELF and the `comm` walk finds `claude`; `DISABLE_AUTOUPDATER=1` set in the spawn to honour the pin.
- Host setup commands live in `docs/reference/droplet-host-setup.md` once run; 0021's restore points there and rewrites the alternates file, which `git worktree repair` does not.

Amendments from the review of 03 to 05 (2026-10-14):

- `--mcp-config` names `<bf>/share/empty/mcp.json` (an empty map shipped with Broodforge), reached through the existing `<bf>` bind; no bind is added.
- The hook environment gains `BROODFORGE_CANONICAL` (the canonical checkout, for the read-class path check); the kept list is generated from the same array, so the companion's sudoers block follows.
- The systemd unit sets `KillMode=mixed` and the spawn starts each `sudo` child detached in its own process group, so `systemctl stop` and a terminal's Ctrl-C reach the bot alone and it interrupts turns through the signal path; a crashed bot's leftover engines are killed with the unit. On Windows a crash leaves engines running until they end: a job object is deferred.
- `credential add --kind subscription` runs `harness-create` and records the credential `needs-login`; the status is the store's only (an auth error sets it, `credential login <id> --done` or the relay's success clears it); the bot never reads the config directory to infer it.
- `credential init` refuses an existing key file; a scratch root ignores `BROODFORGE_KEY_FILE` and names its own key under the root.

## Amendments from the spike (2026-10-16)

Source: `../../findings/2026-10-15-spike-claims-for-adr-0022.md`, the PC rows, engine 2.1.296. The droplet rows and C37 stay open; the `linux-sudo-bwrap` backend and the Task Scheduler install wait on them, host-neutral code does not.

- C34 (PC half): the scrub hides `CLAUDE_CONFIG_DIR` from Bash, as the mitigation line in Decision says, and from the hook as well, while the engine itself runs against the directory; every `BROODFORGE_*` name and the engine's own `CLAUDE_PROJECT_DIR` reach the hook. The hook's credential-path deny therefore derives the config directory from `transcript_path` on stdin (the parent of the nearest ancestor named `projects`, the engine's layout for both credential kinds) and exits 2 when the field is absent, so the first real turn proves the field; no `BROODFORGE_*` name carries the directory, because a session's Bash would read it. The kept list is unchanged: the engine needs `CLAUDE_CONFIG_DIR` and strips it from its children itself. Recorded in `../03-hook-contract.md` (Environment, Paths). The key half waits on a funded key.
- C35 (PC half): the clone, commit and bundle steps of the companion hold with the identity in all four fields; the dubious-ownership half waits on the droplet.
- C36: `.claude.json` after a login holds account and organization identifiers, the account email, install and migration state, and a feature-flag cache that is most of the file; no key is named like a token or secret, and the credential is in `.credentials.json`. The plan's rule ("metadata lifts the exclusion") is not applied: the exclusion in Decision stays, for a different reason than the one it was written with. Every restore ends in a login, because `.credentials.json` is never in the set, and that login rewrites `.claude.json` (C25 saw it created in an empty directory); the file carries personal identifiers the backup set has no use for; and most of it churns daily, so a nightly copy is noise. `machineID` and `userID` were masked and unclassified; they change nothing, since the file is out either way. The listing was of the first account's file, not re-run for the owner's; the verdict rests on key names, which the same engine writes the same way, so it stands. The 0021 companion's "pending spike C36" resolves to this entry.

## Amendments from ADR 0023 (2026-10-16)

- 2026-10-16, source `0023-language-for-the-long-term.md` (Decision): the Decision sentence "engine, Node, Broodforge" (the binds per reach) is replaced. The bot is one static binary that binds no Node and no runtime of its own, so the binds are system, engine, Broodforge's binary and the canonical checkout; the companion's bind list is edited to match. Only the droplet spike binds a Node, as `/usr/bin/node` inside the system bind, removed with `spike/`.
- 2026-10-16, source the P6 review (`../08-implementation-plan.md`, P6): the key's "32 bytes" in Decision (Both hosts) are 32 random bytes stored as 64 hex digits and a newline, so the copy `credential init` prints once pastes back as the file; `credential init` writes it `0400`.
- 2026-10-16, source the P7 review (`../08-implementation-plan.md`, P7): delivery (Both hosts) reads "`ANTHROPIC_API_KEY` or `CLAUDE_CONFIG_DIR`"; on the same-account backend an API-key process gets both, `CLAUDE_CONFIG_DIR` naming the session home's `.claude`, so the owner's `~/.claude` is never read (ADR 0020, Credentials). "Exactly one" stays `engine-entry`'s rule on Linux (companion, Amendments).

## Amendments from ADR 0027 (2026-10-26)

Source: `0027-setup-in-few-steps.md` (Decision 5 and 7) and its companion `0027-setup-commands.md`, the owner's answers of 2026-10-26 and the review fixes of the same day.

- Store (Both hosts): "written by temp file and rename by the bot only" reads "by the bot, or by `setup` while it holds the control address"; `setup` binds the address for its lifetime, so there is still one writer at a time.
- Key (Both hosts): the Windows default "`%LOCALAPPDATA%\Broodforge\<instance>.key` of the bot's account" is replaced by `%ProgramData%\Broodforge\<instance>.key`, a sibling of the instance root `%ProgramData%\Broodforge\<instance>` and outside the backup set, as on Linux. `credential init` creates it as before, refusing an existing file, and it inherits the directory's entries below; `setup host` creates no key file. The Windows sentence "the instance root, the key file and the canonical checkouts in its profile" reads "under `%ProgramData%\Broodforge\`", so no session path depends on a profile or carries a user segment.
- Windows, the directory: `setup host` creates `%ProgramData%\Broodforge\` with inheritance off and inheritable entries for SYSTEM and Administrators (full control) and `broodforge` (modify) only, and `bin\` and `engine\` beneath it with inheritance off again and `broodforge` read and execute only; `%ProgramData%`'s default `BUILTIN\Users` read entry reaches neither the root nor the key, and no session replaces the binary or the engine.
- Windows, the account: `broodforge`, its password, the tasks and the engine install are created by `setup host` from an elevated shell, the password generated and held by Task Scheduler alone (never written by Broodforge, rotated on a rerun); the hand steps of the PC account operator file go when that lands. Consequences' "a second Windows account the owner creates and logs into once" is superseded: `setup host` creates it and `-LoadUserProfile` creates the profile (W3a), the sign-in returning only if W3a fails.
- Windows, the owner's shell: the owner reaches the root and the pipe from an elevated PowerShell only. The pipe keeps its default security descriptor (full control to SYSTEM, Administrators and the creator, read only for Everyone; no DACL change, since it authenticates nothing), and the root's ACL admits no other account; writes to the root go through `setup`, relaunched as `broodforge` by the route the 0027 companion gives. The Windows paragraph's "can reach the debug transport", said of a session, stands.

## Amendments from the control pipe fix (2026-11-02)

Source: the dev-live bot run by the always-up task `Broodforge-dev-live` (S4U, LeastPrivilege, the owner's own account; `scripts/dev-task.ps1`) refused `status` and `stop` from the owner's unelevated shell as access denied. A pipe made by `CreateNamedPipe` with no attributes grants full control to SYSTEM, Administrators and the creating token's default owner, and read to Everyone and Anonymous. That token's default owner was Administrators, not the user (read off the pipe: `O:BA`, the owner entry a second `BA`), so the owner's user had no write entry and Administrators is deny-only in an unelevated shell.

- Windows, the owner's shell: "The pipe keeps its default security descriptor (full control to SYSTEM, Administrators and the creator, read only for Everyone; no DACL change, since it authenticates nothing)" reads "The pipe gets a protected DACL with full control for SYSTEM, Administrators and the user of the token that serves (from any of its logon sessions), and no other entry, not even read; it still authenticates nothing". On the service instance that user is `broodforge`, so the owner's door stays an elevated PowerShell; on an instance under the owner's own account (`dev`, `dev-live`) the owner's shell reaches it however the bot was started. A same-account session still reaches the pipe: the Windows gap stands.

## Amendments from ADR 0027's amendment (2026-11-25)

Source: `0027-setup-in-few-steps.md` (Amendments, 2026-11-25, (f)) and `../../findings/2026-11-25-a-second-setup-built-on-a-stale-checkout.md` (bug 1: `discord check`, `setup --check`, `engine run --real` and `engine record` opened the store through the writer's open, beside a serving bot).

- Store (Both hosts): "written by temp file and rename by the bot only", as amended on 2026-10-26, gains: the sweep of stale temporary files at open belongs to that one writer (the process holding the control address); a process that only reads a value opens the file without it, since the writer may be between its temporary file and its rename. Built by P41 (`../08-implementation-plan-setup-guided.md`).

## Amendments from the login relay's build (2026-11-27)

Source: the owner's decision of 2026-11-27 (ADR 0020, Amendments, 2026-11-27: the relay built, off by default, enabled only by hand; `credential login` in one line). The passes are P50 and P51 of `../08-implementation-plan-credential-login.md`; the surface, with the note on the terms, is `../05-debug-interface-credentials.md`.

- Delivery (Both hosts): "`credential login <id>` prints the exact command" reads: `credential login <id>` runs it. The CLI starts `<engine.path> auth login` as a child with `CLAUDE_CONFIG_DIR` in the child's environment only, hands it the caller's terminal, waits, confirms exit 0 with `auth status` (its exit code alone) and has the bot record `usable`; `--print` prints the sh and the PowerShell form (the latter removes the variable again), `--done` stands. The printed line was sh syntax and failed in PowerShell, where the owner met it; a subcommand that sets the variable runs in every shell. The CLI runs the child because the terminal is the caller's and a bot the computer started has none; the bot is asked first and must answer, since only it writes the status; `same-account` only, and only when the credential's directory belongs to the caller's account (`spawn.OwnsDir`: a service root is `same-account` too, its bot under `broodforge`), since elsewhere the directory is another account's (`setup login`, ADR 0027); the CLI catches a Ctrl-C and discards it while the child runs, never ignores it, since an ignored signal is inherited on Unix. The 2026-10-14 review entry's "(an auth error sets it, `credential login <id> --done` or the relay's success clears it)" gains the command's own confirmed exit 0. Built by P50.
- Delivery: "the relay, off by default, runs the login through the spawn backend and maps Discord `50007` to ..." stands and is made concrete. The spawn interface gains `EngineLogin` (the engine's `auth login` on three pipes, C25's shape) and `EngineLoginStatus`; `same-account` implements them; `linux-sudo-bwrap` answers `preflight-backend: held` until P14 runs them through the companion's subscription binds and C25's droplet row holds. So the relay works on every host whose backend runs the login, the PC roots first, and is not a droplet feature.
- Who. A registered member, for a subscription credential of their own, by their own `/credential login`; the owner the same, for his own. Nobody starts or finishes a relayed login for another person, and the host has no command that starts one (the planned `credential login --relay` is dropped): the terms' sentence the design leans on is that each end user authenticates with their own credentials, R-39 already confines `/credential` to the caller's own, an unasked direct message carrying a sign-in link is the habit not to teach, and an owner-only relay would do nothing the host sign-in does not. No role list: `/credential add` is open to every registered member, a subscription that cannot sign in is of no use, and what a credential may then do is the channel's roles'.
- How the code travels. The link goes out in one direct message; the code comes back through a Discord form (a modal), opened by a button on that message, the route an API key already takes. Not a pasted direct message: the bot would have to ask for the direct-message gateway intent and read people's messages to it, the code would stay in a channel history the bot cannot delete from, and it would pass the message path with its inbound log and key scan. Not the link in the command's own ephemeral reply: that reply lives fifteen minutes on one client, and a person often signs in on another device than the one they typed on; ADR 0020's Decision names the direct message.
- Kept nowhere. The link is held in memory from the engine's line to the direct message, sent past the outbound mask (which would cut it) with embeds suppressed, and dropped; the code goes from the form to the child's stdin. Neither reaches the audit log, the outbox, the inbound log, a trace line, stderr or a file; an outbox line for a relay post names its text and carries no body. The engine's last line goes to the member's own direct message on a failed exit, masked, and nowhere else (the owner, 2026-11-27). Two leaks are closed by rule: a refusal is audited with its text, so the form's refusals are fixed sentences that never quote what was typed; disgo logs a failed REST call's response body at Error, so the gateway's logger drops the `body` attribute of every record.
- Bounds. Thirty seconds for the link, ten minutes for the code (04's figure since 2026-10-14), sixty seconds from the code to the exit, thirty for the status; each expiry kills the child. One login per member, a newer command replacing the older; four in flight per instance, since each holds an engine process, the member's own replaced login not counted. The key is read when the command starts a login, and a reload that leaves it `false` cancels every login in flight; nothing of a login survives a restart of the bot.
- Audit. `credential-login`, under ADR 0021's rule for phases: a relayed login is the bot's action outside the store, so `attempted` when it starts and `done` or `failed` with a reason code after, the member as actor; the host sign-in's row records only the status change the bot made, so it has no phase, actor `host`. Enabling the key is `configuration-changed` at a reload (`changed` names the top-level key, `relay`), and a bot whose key is on says so at its start, at `config check` and in `status`. The key is never imported: `config.Import` writes `false` or leaves the host's own value (ADR 0020, Amendments, 2026-11-27).
- Costs. An engine process per login for up to about twelve minutes; a restart drops the logins in flight; the message with the link stays in the member's direct messages with the bot, on Discord's servers; what the engine prints before its link is known only from C25's two runs, so the first `https://` token is taken and a real sign-in on the day's engine (the owner's step in P51) is the check. On a `same-account` root the Windows paragraph's gap covers every member's login directory: a session's Bash can read each `.credentials.json`. The relay does not widen that gap, but it makes it easy to put more people's logins inside it, and an operator who enables it on such a root accepts the gap for each member who signs in. The owner accepted it for his own roots on 2026-11-27, on the condition of a warning: while the key is on with a `same-account` backend, `config check`, `config reload` and `serve` say that any session on the host can read every signed-in member's credential files.
- Debug commands by working name: `credential init|add|remove|list|login` stands; `discord inject modal` joins `discord inject`, its field read from stdin.
