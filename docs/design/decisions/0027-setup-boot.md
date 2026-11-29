# 0027 companion: the boot start (`setup boot`, the `boot` step, `serve --restart`)

Companion to `0027-setup-in-few-steps.md` (Amendments, 2026-11-27) beside `0027-setup-guided.md`, whose The
start it extends and never repeats. Source: the owner's answers of 2026-11-27 to the idea of 2026-11-26 (the
guided setup offers to start the bot at boot; the idea file is deleted when P49 lands), three to the idea
(his own account now; the prompt raised by setup, the printed line the fallback; systemd, cron where there is
none) and four to this design the same day (the question's default is no; it is asked again in each run; the
loop lifts the engine pin once; the question comes before the start); `scripts/dev-task.ps1`, whose
behaviour this moves into the binary; what was read on the PC that day (Not verified, below, says what was
not). The texts a person reads are `../04-ux-setup-start-and-sign-in.md`, Step 11; the pass is P49,
`../08-implementation-plan-setup-boot.md`.

## What a boot start is

One registration with the host that starts this root's bot when the computer starts, with nobody logged in,
under the account that ran setup, and starts it again when it fails. It exists only for a root that is live
(`discord.mode` reads `live`) and whose `spawn.backend` is `same-account`. A dry-run root is `skip  boot
dry-run` (the development instance keeps no task); another backend is `skip  boot  setup service`: the service
account's task or unit is `setup host`'s and `setup service`'s (P23, P26), which this neither needs nor
replaces. One per instance, named for it:

| Host | `--by` | Name | Where | An administrator |
|---|---|---|---|---|
| Windows | `task` | `Broodforge-<instance>` | Task Scheduler, the root folder | to register and to remove (a boot trigger) |
| Linux with systemd | `systemd` | `broodforge-<instance>.service` | the account's user units | once, for linger |
| Linux without | `cron` | the line ending `# broodforge-<instance>` | the account's crontab | never |

Every mechanism runs one action, `"<installed binary>" --root "<root>" serve --restart`, the root in forward
slashes, both always quoted. Linux picks `systemd` when `/run/systemd/system` is a directory, else `cron` when
`crontab` is on `PATH`, else `fix  boot  neither systemd nor cron is here` and `refused-boot`; `--by` forces
one. A user unit, not a system unit with `User=`: nothing of Broodforge runs as root, the unit is written,
read, refreshed and removed by the account itself (so an agent can observe and drive it), and it cannot be
taken for P26's `broodforge.service`. Its cost is linger, one privileged call, and a user manager that must
answer in the shell that installs it.

## `serve --restart`: the loop

`broodforge --root <root> serve --restart [--restart-delay <seconds>]` does not serve: it runs `serve` (this
binary, the same root, `--discord` passed on when given) as a child and is `dev-task.ps1`'s `run` in Go, so
the task needs no script, no checkout and no PowerShell, and cron, which starts a thing once, gets the same
restarts as the other two. It is the action under systemd too, with `Restart=no`: only the loop knows the
three rules below, and a unit restarting a bare `serve` would fail `start-control` every few seconds for as
long as a setup run held the address. Each turn of the loop asks the address for `status` first:

| The address answers | The loop |
|---|---|
| `config: setup` | logs it once, asks again every 5 s; a setup run is never raced |
| a bot (`ok`, `last-good`, `starting`) | logs `a bot already answers; left alone` and exits 0 |
| nothing | starts the child: stdin the null device, both outputs appended to `<root>/data/serve.out.log` |

The child exiting 0 (a `stop`) ends the loop, exit 0: a stopped bot stays stopped until `setup start` or the
next start of the computer. Any other exit, or a child that cannot be started, is a failed start: the loop
waits `--restart-delay` (default 60 s, the harness's knob, at least 1) and tries again; 99 failed starts in a
row end it, exit 1; a child that ran 10 minutes resets the count. Once per loop (the owner, 2026-11-27),
when the failed child's own output holds the `start-engine` refusal for a changed `engine.version` (the
message prefix is one constant `serve` and the loop share), the loop runs `setup engine --yes --wait 1` and,
on its exit 0, retries at once without counting: the lift the run skill applies by hand, since a
same-account root runs the owner's own Claude Code, which updates itself, and a boot start that stays down
after each update is no boot start. The log is appended across starts, so the loop notes its length before
each start and reads only what that child added: an old refusal further up never lifts anything. On an
interrupt or a termination signal the loop asks the bot to `stop` over the address, waits for the child and
exits 0. Before each start, a `serve.out.log` over 10 MB is renamed `serve.out.log.1`, replacing the last.
The loop writes `<root>/data/boot.log`, one line per event after a UTC time: `loop started  <binary>`,
`started  pid <n>`, `exited  <code>  after <n> s`, `restart in <n> s (<i> of 99)`, `setup engine --yes  exit
<n>  <one line>`, `clean stop`, `giving up`. It writes no pid file: nothing stops a bot by pid.

## The installed copy

The action never names the binary setup was run from: a checkout's `bin/` is rebuilt under the bot (and on
Windows cannot be, while the bot runs), and a folder that moves takes the boot start with it. With
`paths.install` empty, `setup boot` copies this binary and the `share/` beside its parent to `<install>/bin/`
and `<install>/share/`; no `share/` there is `fix  boot  <dir>/share is missing` and `refused-boot`.
`<install>` is `<profile>/AppData/Local/Programs/Broodforge/<instance>`, `<profile>` being the account's
`ProfileImagePath` under the registry's `ProfileList` key for its SID (read there and not from the
environment, so the elevated half finds the same folder), or `${XDG_DATA_HOME:-~/.local/share}/broodforge/
<instance>`; the running copy then finds its own `share/` by the rule `paths.install` already has. A file is
written beside its place and renamed in; where the old one is in use it is first renamed `<name>.old`,
removed at the next refresh. A copy equal by SHA-256 is left. With `paths.install` set, nothing is copied and
the action names `<paths.install>/bin/broodforge`; that file missing is `fix  boot  <path> is missing` and
`refused-boot`. Because the action's path never changes, a new build reaches a boot-started bot with no
administrator: `setup boot` (the copy refreshed), `stop`, `setup start`.

## Windows: the task

The definition is `dev-task.ps1`'s (`Get-TaskXml`) with three changes: the action above with
`WorkingDirectory` `<install>`; the principal the SID of the account that ran the unelevated setup, `S4U`,
`LeastPrivilege`, no `Password` form; and the descriptor `D:(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGX;;;<sid>)` carried
in the definition as `RegistrationInfo/SecurityDescriptor`, so the owner's normal shell reads and runs the
task while changing it stays elevated. Kept as they are: the boot trigger, `IgnoreNew`, `PT0S`,
`StartWhenAvailable`, hidden, no battery or idle condition, and the host's own three restarts a minute apart,
which cover only a loop that could not be launched. The account must be a person's: a SID `S-1-5-21-...` whose
last part is 1000 or more, or an Entra ID one, `S-1-12-1-...`; the built-in Administrator (500), every other
built-in account and every well-known SID is `fix  boot  <account> cannot hold a boot start` and `refused-boot`.

The unelevated run writes the definition to `<root>/data/boot-task.xml` (UTF-16 with a byte order mark) and
nothing else registers. `setup boot --register` must be elevated (`needs-elevation` otherwise) and trusts
nothing in that file, which the unelevated account can write and whose click an administrator gives: it
reads the principal and the command from it and refuses `mismatch-boot`, naming the part, unless all of
these hold. (1) The principal is a person's SID as above. (2) `data/boot-task.xml` and `<root>/config` are
each owned by the principal, or by `BUILTIN\Administrators`, which is what an elevated process writes and no
unelevated one can, and then only when the principal is the registering process's own user; so a file can
name no account but the one that wrote it. (3) The command is `<install>/bin/broodforge.exe`, `<install>`
from this root's `paths.install` or from the principal's own `ProfileList` entry, compared as cleaned paths,
letter case ignored, and the file exists. (4) The file equals, byte for byte, the definition generated again
from that principal, that command and this root. Then `schtasks.exe /Create /TN <name> /XML <file> /F`, its
record or refusal appended to `data/setup.log`, there being no console. The task therefore runs a program
under the profile of the account it runs as, at that account's own least privilege, and nothing else.

Who runs `--register`: an elevated `setup boot` does, in process, after writing the file. Otherwise, on a
terminal and unless `--elevate no`, setup prints `S11.uac` and raises the prompt itself: `ShellExecuteExW`,
verb `runas`, this binary with `--root <root> setup boot --register`, hidden, the process handle waited on
for 60 s. Off a terminal it never raises one. Whatever happened, the task is read back (P47's read) and
counts as registered only when its command, arguments, user and logon type are the definition's. Not
registered (the prompt refused, not shown, the wait run out, the read-back differing) falls back to the
line, which is that same command for a terminal opened with "Run as administrator". Its precondition is
`HostCommand` printing the binary in forward slashes with no environment prefix, which P45's second half
does when it folds in the printed-commands idea; P49's brief checks that first. A path holding a space is
printed in double quotes, which Git Bash runs and PowerShell does not when the line opens with it, so the
text then adds `S11.space`, the `& ` to type before it. `--remove` takes the same route with `--remove`
itself as the elevated command (`schtasks.exe /Delete /TN <name> /F`, only for a task whose action names
this root).

## Linux: the unit, the crontab line

`systemd`: `${XDG_CONFIG_HOME:-~/.config}/systemd/user/broodforge-<instance>.service` with `Description`
naming the instance and root, `Type=simple` (`exec` would ask for systemd 240), `ExecStart=` the action,
`Environment="PATH=<the PATH of the run that installs it>"` (the `PATH` the `check` step passed under, since
a user unit reads no shell profile), `KillMode=mixed`, `TimeoutStopSec=45`, `Restart=no`,
`WantedBy=default.target`; then `systemctl --user daemon-reload` and `enable` (never `--now`). A user manager
that does not answer (a `su` or `sudo` shell) is `fix  boot  systemd does not answer for <user> in this
shell` and `refused-boot`, the unit file removed. Linger: `loginctl show-user <user> --property=Linger`; when
off, `loginctl --no-ask-password enable-linger <user>`, so the host's own policy grants it or refuses without
a prompt of its own; still off, on a terminal and unless `--elevate no`, `S11.sudo` and `sudo loginctl
enable-linger <user>` with the terminal attached, sudo asking in its own words; still off, the unit stays (it
starts at the account's login) and the line `sudo loginctl enable-linger <user>` is printed. `cron`: `crontab
-l` read, any line ending `# broodforge-<instance>` dropped, `@reboot PATH="<that PATH>" <the action>
>/dev/null 2>&1 # broodforge-<instance>` appended, written back through `crontab -`. A root or binary path
holding `%`, `$`, `"`, a backtick, a backslash or a line break is `refused-boot` naming the character; a
`PATH` holding one is left out with a `warning:` line. (2026-11-29, found in P49's review: the backtick
added, a command substitution under `/bin/sh` inside the double quotes.)

## The commands

Drive. `broodforge --root <root> setup boot [--by task|systemd|cron] [--elevate yes|no]` installs, or
replaces what differs, the command itself being the yes; it binds nothing and runs beside a bot or a setup.
It starts nothing: `setup start` does. `--remove` unregisters and stops nothing, leaving `<install>` (a
running bot may be it). `--register` is the Windows elevated half. In a full run the step `boot` sits
between `check` and `start` (the owner, 2026-11-27: before the start), with the flag `--boot yes|no`. What
the step does, the first row that fits:

| In a run | The step | Record |
|---|---|---|
| `--boot no` | touches nothing, whatever is there | `skip  boot  no` |
| registered for this root in this command's own form, the copy equal | nothing, no question | `skip  boot  <name>  installed` |
| the same, the copy differing from this binary | refreshes the copy; no question, no administrator; guided, `S11.refreshed` | `ok  boot  <name>  <mechanism>  <installed binary>  copy refreshed` |
| registered for this root in another form (`dev-task.ps1`'s, another program) and no `--boot yes` | leaves it; no question | `skip  boot  <name>  installed  <what it runs>` |
| `--boot yes` | installs, or replaces that other form: a demand | the rows below |
| none registered, guided | asks `S11.ask`, default no (the owner, 2026-11-27), again in every run while none is registered (the same day: nothing records a no); a yes is a wish | the rows below, or `skip  boot  no` |
| none registered, not guided | the default | `skip  boot  no` |

| Installing | Record (stdout, and `data/setup.log`) | Exit |
|---|---|---|
| done | `ok  boot  <name>  <mechanism>  <installed binary>` | 0 |
| done under systemd, linger left off | the same record ending `  linger off`; guided `S11.linger`, otherwise `warning: linger is off for <user>: <the line>` on stderr; never a failure, so a later refresh of the copy exits 0 too | 0 |
| a wish that ends unregistered, whatever the cause | `skip  boot  not registered`, then the cause's text (`S11.refused`, `S11.nouser`, `S11.none`, `S11.other`, else `S11.failed`); the run goes on to `start` | 0 |
| a demand: no administrator | `fix  boot  needs an administrator: <the line>`, `needs-elevation` | 1 |
| a demand: the name is registered for another root | `fix  boot  <name> starts <that root>; remove it there first`, `mismatch-boot` | 1 |
| a demand: the host refuses, or a `fix` named in the sections above | that `fix  boot  ...` line, `refused-boot` | 1 |
| `--remove` | `ok  boot  removed <name>  kept <install>`, or `skip  boot  not installed` | 0 |

`setup boot` and `--boot yes` are demands: a failure ends the run, the next run continuing there. A typed yes
is a wish that never ends a run, so a person who clicked no at the prompt still gets a bot.

Observe. `setup --check` (and `setup --check boot`) prints one line and changes nothing: `skip  boot  not
installed`, never a `fix` for an absent one; `ok  boot  <name>  <mechanism>  <what it runs>` for any
registration that names this root and can run, `dev-task.ps1`'s form included, with `  linger off` when so
(a boot start the owner accepted that way is not a failed check); `fix  boot  <what>` only for one that
cannot work as registered: its program missing, the unit not enabled, or P23's `Broodforge` naming this root
as well. `setup boot --status` prints `boot  <name>  <mechanism>  installed|not-installed|broken  <detail>`,
`binary  <installed binary>  current|differs|missing` against this binary, under systemd `linger  on|off`
and, when off, `fix  boot  linger is off for <user>: <the line>`, up to three `log  <line>` lines from
`data/boot.log`, then `status`'s own lines; exit 0 only when installed, not broken, and the bot answers
(`--json`: one object with those fields). `data/boot.log` is how an agent reads what happened at a start
nobody watched.

Reproduce. `setup boot --print [--by ...]` prints the definition, the unit or the crontab line it would
register and the copy's paths, on any host and any configured root, and registers and copies nothing; three
golden files hold them. The loop's harness is a scratch root: `serve --restart --restart-delay 1 --discord
dry-run`. Every host call goes through `Env.Boot`, a struct of functions (run a program, the mechanisms here,
whether elevated, raise the prompt, the account and a file's owner, `<install>`), so the Go tests script the
host; nil is `skip  boot  no host`.

Isolation. A root that is not live never registers, so no scratch root, test or dry-run instance reaches the
host's scheduler; only an owner step does. Elevated code is `--register` and an elevated `--remove`: the four
checks, one `schtasks.exe` call. No Windows password is asked, stored or passed. Nothing here prints a secret.

## What `start` sees

`Env.ServiceInstalled` (P47; its read and its parse of the root are `0027-setup-guided.md`'s, The start) is
true on Windows for the task `Broodforge-<instanceName>` or `Broodforge` whose action names this root; `setup
boot`'s task and `dev-task.ps1`'s share the first name on purpose, so one instance has one boot start. On
Linux it becomes true for the user unit of this name whose `ExecStart` names this root, or the crontab line of
this mark that does; P26 adds its own unit. `Env.ServiceStart` is `schtasks.exe /Run` as P47 has it,
`systemctl --user start <unit>`, or for cron `spawn.StartDetached(<installed binary>, ["--root", <root>,
"serve", "--restart"], <root>/data/serve.out.log)`. So after a yes the run's `start` starts the bot through
the boot start, never a detached `serve` beside it, and prints `S9.task`; after a no it is P47's detached
start. A loop between restarts starts the bot itself within its delay, and `start`'s first bound is that long.

## Not verified, and what settles each

Read on the PC, 2026-11-27: a task registered by `dev-task.ps1` is read from an unelevated shell, its XML
carries the descriptor as `RegistrationInfo/SecurityDescriptor`, and Task Scheduler's parser takes a
definition written with that element; what the read's bytes look like is in `0027-setup-guided.md`, The
start, with its own open item (a root with a letter outside ASCII). Not verified, each settled by the owner
step of P49 named, or open until its case turns up:

- `schtasks.exe /Create /XML` registers an `S4U` principal without asking a password and applies the
  element's descriptor (step 1). Failing either, `--register` makes `dev-task.ps1`'s own call instead, the
  scheduler's `RegisterTask` with the descriptor as its argument, through `powershell.exe -NoProfile
  -NonInteractive -File` on a script written beside the definition, after the same four checks, in that pass.
- A file an administrator's unelevated process writes is owned by his account, and one his elevated process
  writes by `BUILTIN\Administrators`: check (2) rests on both (step 1 reads the two owners).
- A bot whose task, unit or crontab line was removed keeps running, as `S11.removed` says (step 2 on
  Windows; Linux with its VM step).
- What a session lacks under `S4U`, which carries no logon credentials, such as an ssh key only an agent
  holds (step 4).
- Open: an owner who is no administrator (another person's elevation registering an `S4U` task for him; his
  account's right to log on as a batch job); `S4U` for an Entra ID account; the `& ` form on a path with a
  space, the PC's paths having none; a cron without `@reboot`, which nothing detects before the restart.
