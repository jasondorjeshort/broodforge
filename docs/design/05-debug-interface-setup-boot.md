# Debug interface: setup boot

Sibling of `05-debug-interface-setup.md`, under the Conventions of `05-debug-interface.md`: the boot start
of a live same-account root (`setup boot`, the step `boot`, `serve --restart`; P49). The surface is the
companion `decisions/0027-setup-boot.md`, whose two tables give every record and exit and are not repeated
here; the texts are 04's Step 11 (`04-ux-setup-start-and-sign-in.md`). Moved here by command when the setup
debug doc reached the size threshold.

## `setup boot`

Drive. `broodforge --root <root> setup boot [--by task|systemd|cron] [--elevate yes|no]` installs, or
replaces what differs, the command itself being the yes; like every command but `setup` it needs `--root`;
it binds nothing, runs beside a bot or a setup and starts nothing (`setup start` does). Every mechanism runs
`"<installed binary>" --root "<root>" serve --restart`; the binary is a copy of this one, and the `share/`
beside its parent, in `<install>` (Windows `<profile>/AppData/Local/Programs/Broodforge/<instance>`, the
profile from the registry; Linux `${XDG_DATA_HOME:-~/.local/share}/broodforge/<instance>`), or
`<paths.install>/bin/broodforge` when that key is set. Windows writes `data/boot-task.xml` and, unelevated
on a terminal and unless `--elevate no`, raises the administrator prompt for `setup boot --register`
(`S11.uac`), then reads the task back; `--register` is the elevated half: it refuses `mismatch-boot` unless
the companion's four checks hold, then copies the bytes it checked into a fresh directory only SYSTEM and
Administrators may change and hands that file to the one `schtasks.exe /Create`. Linux writes the user unit
(`systemctl --user daemon-reload` and `enable`, linger by `loginctl --no-ask-password`, then sudo on a
terminal) or the crontab line. `--remove` unregisters and stops nothing, keeping `<install>`. In a full run
the step `boot` sits between `check` and `start` with `--boot yes|no` (no flag: a guided run asks
`S11.ask`, default no, while none is registered). Records go to stdout and `data/setup.log`.

`serve --restart [--restart-delay <seconds>]` is the loop: it asks the address before each start (a setup
waited through every 5 s, a bot that answers left alone, exit 0), runs `serve` as a child with stdin the
null device and its output appended to `data/serve.out.log` (renamed `.1` past 10 MB), ends at the child's
exit 0, restarts any other after the delay (default 60, the start's first bound), gives up after 99 failed
starts in a row (exit 1, `restart-gave-up`), resets the count after a ten-minute run, lifts a changed
`engine.version` once by `setup engine --yes --wait 1` when that child's own output holds the refusal, and on
SIGTERM or Ctrl-C asks the bot to `stop`, then waits for it, a second signal ending the loop at once.

Observe. `setup --check` (and `setup --check boot`) prints the companion's one line and changes nothing.
`setup boot --status` prints `boot  <name>  <mechanism>  installed|not-installed|broken  <detail>`, `binary
<installed binary>  current|differs|missing`, under systemd `linger  on|off` (off adds `fix  boot  linger
is off for <user>: <the line>`), up to three `log  <line>` lines of `data/boot.log`, then `status`'s own
lines; exit 0 only when installed, not broken and the bot answers, else `check-failed`; `--json` one
object. `data/boot.log` holds the loop's lines after a UTC time: how an agent reads a start nobody watched.
No pid file.

Reproduce. `setup boot --print [--by ...]` prints the definition, the unit or the crontab line and the
copy's paths on any host and any configured root, registering and copying nothing;
`tests/setup/boot-task.golden.xml`, `boot-systemd.golden.service` and `boot-cron.golden` hold the three.
`go test ./internal/setup -run 'TestBoot|TestStart|TestPipeText'` scripts every host call through
`Env.Boot` (nil is `skip  boot  no host`); `go test ./internal/cli -run TestServeLoop` runs the loop over a
scripted clock, probe, child and lift; `bin/broodforge scratch run -- bash tests/repro/serve-restart.sh` runs
it on a scratch root, `serve --restart --restart-delay 1 --discord dry-run`.

Isolation. A root that is not live never registers (`skip  boot  dry-run`, `--register` included), so no
scratch root, test or dry-run instance reaches the host's scheduler; only an owner step does. Elevated code
is `--register` and an elevated `--remove`, one `schtasks.exe` call each. No Windows password is asked,
stored or passed; nothing here prints a secret.
