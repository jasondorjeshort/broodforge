---
name: run
description: Start, drive, observe and stop this project's own app, the Broodforge bot, on the PC development instance from a terminal (no Discord, no GUI). This is the project's launch procedure; use it, not a generic pattern, when asked to run, start or exercise Broodforge, to confirm a change works in the running bot, or to reproduce a bug against the real binary.
---

# Run Broodforge on the development instance

The development instance is one kept root under the owner's own account, instance `dev`, in
dry-run for good (`docs/design/05-debug-interface-dev-instance.md`: what it is, what it is not, the
owner's one step). Everything below is Git Bash; every path is the binary's own
(`bin/broodforge.exe`), nothing goes on `PATH`. Channel `100` is the fake engine and free; channel
`200` and `engine run --real` spend the owner's plan (step 4). The default loop, steps 0 to 3 and
5, starts, drives and stops the bot inside one agent run; a bot left running for the owner is
step 2b, never step 2.

## 0. One agent, one bot

The brief names the dev instance as yours for this run; that assignment is the only guard there is
(`status` carries no PID and no owner token), so do not assume it. Set the root for every command
and drop the service instance's key override:

```
export BROODFORGE_ROOT="$LOCALAPPDATA/Broodforge/dev"; unset BROODFORGE_KEY_FILE
bin/broodforge.exe status
```

Exit 1 with `error: no-config: ...` (no root yet) or `error: not-running: ...` is the normal start.
A bot that answers before you started one is another agent's or the owner's: do not `stop` it;
report `a bot already answers on the dev root` and stop here. Exit 1 with `error: starting: ...` is
such a bot too, one still starting (it holds its address from its first step and answers `starting`
until it is up), never a free root. Never stop a bot by PID or process
name (`docs/hatchery/reference/claude-code-on-windows.md`); a `stop` is only ever of the bot this
run started.

## 1. Build, then make or refresh the root (main checkout only)

```
CGO_ENABLED=0 go build -o bin/ ./cmd/broodforge
bin/broodforge.exe setup --discord dry-run --yes --root "$BROODFORGE_ROOT" --instance dev --project broodforge --repo "$(pwd -W)" --wait 1
```

The `setup` line runs from the main checkout only: it writes that checkout's paths into the root.
In a worktree, build there and skip the line; a missing root is then a report, not a setup from the
worktree. First time: `ok` for every step but `skip  token|application|guild  dry-run` and
`skip  git-credential  deferred; ...`; `channels` reads `ok  channels  dry-run 100 fake, 200
claude-code; fixtures <checkout>/fixtures/engine`, `role` `ok  role  dry-run 10`, and the key line
is among them (a dev key; it goes in no password manager, and it stays out of your report). Later:
only `ok` and `skip`. `error: mismatch-engine`
means the owner's Claude Code auto-updated: run `bin/broodforge.exe setup engine --yes`, then the
same `setup` line again. Any other refusal is a finding, not something to work around by editing
the root; `live-instance` means someone promoted the root by mistake (the doc says what then).

## 2. Start the bot in the background and wait for it

One Bash call with `run_in_background: true` (a foreground call's process tree ends with the call),
logging to a file of this run's own:

```
bin/broodforge.exe serve --discord dry-run >"$BROODFORGE_ROOT/serve-$(date +%Y%m%d-%H%M%S).log" 2>&1
```

Then `bin/broodforge.exe status --wait 10 --expect ok`. Exit 1 here: read your log for the `error:
start-<step>` line and report it with the line. Before driving (step 3) and before stopping (step
5), check your own `serve` is still alive: the harness has not reported your background call
exited, and `status` answers. A `status` that answers after your call exited is a foreign bot.

## 2b. Leaving the bot running for the owner (only when the brief says so)

A background call does not outlive the agent, so a bot the owner will use after you (the credential
step) is started detached, the way `docs/hatchery/reference/claude-code-on-windows.md` prescribes,
with its PID in `<root>/serve.pid` and its output in `<root>/serve-<stamp>.log` and `.err`:

```
exe="$(pwd -W)/bin/broodforge.exe"; rw=$(cygpath -w "$BROODFORGE_ROOT"); stamp=$(date +%Y%m%d-%H%M%S)
powershell -NoProfile -Command "\$p = Start-Process -FilePath '$exe' -ArgumentList '--root','$rw','serve','--discord','dry-run' -WindowStyle Hidden -RedirectStandardOutput '$rw\serve-$stamp.log' -RedirectStandardError '$rw\serve-$stamp.err' -PassThru; Set-Content -Path '$rw\serve.pid' -Value \$p.Id"
bin/broodforge.exe status --wait 10 --expect ok
```

The process outlives the call; its log holds `serving  \\.\pipe\broodforge-dev`, its `.err`
`held  -`. Report the PID file and the log names. The matching stop, by whoever the brief says
(the owner after the credential step, or a later run told to): `bin/broodforge.exe stop`; only
when the bot does not answer that within its timeout,
`MSYS_NO_PATHCONV=1 taskkill /PID "$(tr -d '\r\n' <"$BROODFORGE_ROOT/serve.pid")" /F` (`Set-Content`
writes the PID with a CRLF, and Git Bash rewrites a bare `/PID` into a path); then delete `serve.pid`.

## 2c. The always-up task

The owner's always-up bot is a Task Scheduler task per live instance, `Broodforge-<instance>`,
made by `scripts/dev-task.ps1`: it starts at machine boot as the owner (S4U, no stored password,
nobody logged on), restarts the bot a minute after a failed exit, and ends on a clean `stop`. The
default instance is `dev-live` (`serve --discord live`); the dry-run `dev` instance has no task
and the script refuses it (`dry-run-not-supported`), so steps 0 to 5 hold for `dev` unchanged.
`install` and `remove` need an elevated shell and are the owner's (they print the one line to
paste; the owner's install step is in `docs/operator/`). An agent, in Git Bash from the main
checkout, on the instance the brief names:

```
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/dev-task.ps1 status -Instance <instance>
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/dev-task.ps1 redeploy -Instance <instance>
```

`status` exits 0 only when the task is installed and the bot answers. `redeploy` builds `bin/`,
stops the bot with `stop`, runs `setup engine --yes` only when `setup --check engine` disagrees
(never the full setup line, which would touch the Discord application), starts the task and waits
for `status --expect ok`; it is how a new build reaches the always-up bot, and how a bot started
by hand is handed to the task. With the task installed, its bot always answers: do not end a run
with `stop` (the task stays down until `redeploy` or the next boot). Logs: the loop's
`<root>/task.log`, a `serve-<stamp>.log` and `.err` per start, `serve.pid` the current bot.

## 3. The round trip on the fake channel

```
bin/broodforge.exe register 1001 --name "Ada Example" --email ada@example.com
cred=$(printf scratch | bin/broodforge.exe credential add --kind api-key --user 1001 --label fake)
bin/broodforge.exe register set-default 1001 "$cred"
bin/broodforge.exe discord inject click --custom-id bf:100:start --user 1001 --roles 10
bin/broodforge.exe session list
bin/broodforge.exe discord inject message --channel <id> --user 1001 --roles 10 "Read hello.txt and reply with its one word."
for i in $(seq 1 40); do bin/broodforge.exe session tail <id> --all | tail -n 1 | grep -q turn-ended && break; sleep 0.25; done
bin/broodforge.exe session tail <id> --all
bin/broodforge.exe session outbox <id>
```

`register` and the credential are idempotent on a rerun (`register` replaces the pair; a second
`credential add` is a second id, harmless). `<id>` is the session `inject click` started
(`ephemeral  Session <id> is open in <#<id>>.`), the next free one (`s0001` on a fresh root);
`session list` shows it first. `inject message` returns at once (`none  turn 1 started`), so the
loop polls the tail until the turn ends. What to check: the tail's last line is
`turn-ended  end_turn`; the outbox has the `channel` line for `<id>` and a `create` whose text
starts `Session <id> on broodforge, branch broodforge/dev/<id>` (the project's name, from the
repository's); the final message and the working message's `delete` arrive once the coalescer is
through, so poll the outbox rather than count its lines. Drive the feature under test the same
way: every command of `docs/design/05-debug-interface.md` and its companions works here.

The P31 check (`docs/design/08-implementation-plan-canonical.md`) amends the session's commit with
`git -C <tree> commit --amend --no-edit` and then runs `worktree check`. The amend is the runner's
(the git-guard allows `git commit` only from the `runner`, and it matches the command, not the
tree), so the drive splits: the tester runs the session and the `worktree check`, the runner makes
the amend between them. The brief names each half.

## 4. The real engine, on the owner's word only

A real turn runs only when the brief quotes the owner's go-ahead for that real turn in so many
words; a brief that merely asks to "test on the real engine" is not that. Then, with the dev
credential `usable` in `credential list` (the owner's step): `bin/broodforge.exe engine run --real
--credential <id> --cwd <tmp tree> --prompt "Read hello.txt and reply with its one word."` streams
a `result`; a session on channel `200` (`--custom-id bf:200:start --user <owner id> --roles 10`)
is the same cost per turn. Start it as the owner's registration, whose default is the dev
credential: `1001` defaults to the fake `scratch` key, so a start as `1001` needs `session start
--channel 200 --as 1001 --roles 10 --credential <id>`, or the turn runs on the fake key and fails.

## 5. Stop

```
bin/broodforge.exe session end <id>
bin/broodforge.exe stop
bin/broodforge.exe status
```

`session end` prints the handoff, `none  origin  -  0  -  -` for a session that committed nothing;
one that committed pushes `broodforge/dev/<id>` into the main checkout as a local branch (the
root's handoff is `push`), which your report names. `stop` prints `stopped  <n>` (the sessions it
interrupted); the `status` after it prints `error: not-running: ...`, exit 1, which is the wanted
outcome (a bot still answering a few seconds later, `error: starting: ...` included, is a bug to
report). In step 2 the harness then
reports your background `serve` exited 0.

End your sessions first: an open session at `stop` is held as `interrupted` at the next start
(ADR 0026) and someone has to `end` it. Report what ran and the lines that mattered (never the key
line), and, for step 2b, that the bot is left running with its PID file and log names.
