---
date: 2026-11-25
status: resolved
promoted_to: docs/design/decisions/0027-setup-guided.md
area: setup
---

# A second setup was built on a month-old checkout: main has most of it already, and four of its review fixes apply to main

## Question

On 2026-11-24 and 25 a guided Discord setup was designed, approved by the owner and built on a checkout whose
`main` stood at `5dc5759` (2026-10-25). It is parked on the local branch `setup-redo-2026-11-25` (design
`33401c8`, `7222c01`, `22c3348`; `discord list` `869f395`, `2e4110a`; `setup discord` `886db92`; a script
`56936b7`). The real `main` (`0458ca4`) has had its own setup since 2026-10-26 (ADR 0027, P20 to P27). What of
the branch is worth porting as new work, which of the owner's decisions of those two days carry over, and which
bugs the branch's reviews found are in main's code too?

## What was tried

Reading only; nothing was built, run, merged or cherry-picked. Main: the handoff, ADR 0027 and its two
companions, `08-implementation-plan-setup.md`, `05-debug-interface-setup.md`, the findings of 2026-10-25, 10-26
and 10-31, and the code of `internal/setup`, `cli`, `credentials`, `git`, `control`, `spawn` and `config`. The
branch: `git show setup-redo-2026-11-25:<path>` for its ADR, both `04-ux-setup*.md`, both 05 siblings, its plan
and handoff; `git diff 5dc5759 setup-redo-2026-11-25` for the shared code. The branch's tests were not run on
main. The branch's own owner steps were never run, so its "Assumed, not observed" list (the hidden paste in Git
Bash, ssh in batch mode, the piped login on today's engine) is unobserved on either line.

## Result

**Main's setup.** ADR 0027 (accepted 2026-10-26, option C, critic-reviewed) is one command, `broodforge setup
[<step>]`: a step runner printing one `ok`, `skip` or `fix` line per step, asking only what has no default (a
flag per prompt, `--yes`, `--check`, `--json`, `setup <step>` as the one overwrite), holding the control address
while it writes, the bot creating its category, lobby, notice channel and `Trusted` role by name. Built and
reviewed: P21 (`internal/setup/`: the runner, the prompts, the bind, the host-neutral steps), P22 (the five
Discord steps over `discord.SetupAPI` and a scripted fake), P24 (`config export`, `config import`, `setup
--from`), P27 (`--discord dry-run`, the dev instance), the P20 spike (run once; W6's last step open), and a live
run on 2026-10-31 (milestone 2, `dev-live`, five texts reworded after it; `scripts/dev-task.ps1` is its
always-up task). Not built: `setup host` and `setup service` (P23), `setup login` (P25), the droplet (P26).

**It cannot be merged.** Both lines use the same names for different things: ADR 0027, P20 to P22,
`08-implementation-plan-setup.md`, `internal/cli/setup.go` and its test, a command `setup discord` beside main's
flag `setup --discord`. The branch's root is scratch-shaped (`scratch-<12 hex>`, project id `scratch`, the key
under the root); main's is an instance root. Every item below is rebuilt on main with the branch as reference.

| # | Capability of the branch | On main | Detail |
|---|---|---|---|
| 1 | Guided flow: numbered steps, prose per value, a review before one write | partly | same questions, shown defaults, resumable; records and one-line `fix` texts, no prose, a write per step, no review, no `setup.log` |
| 2 | Portal walk-through | partly | one line (`internal/setup/discord.go:32,43`); main switches Message Content on itself (`PATCH /applications/@me`), which the branch has the owner click |
| 3 | Token checked against Discord before it is stored | yes | shape, then the application call, a refusal asked again; but a token Discord did not answer for is stored (`discord.go:270`), never on the branch |
| 4 | Ids picked from lists; `discord list` (what the bot sees, permissions per use, venue marks) | partly | a guild list when several; channels and role found or created by name, so the default path has nothing to pick; on `--channels no` or `--create-role no` main waits for objects of the expected names, with no list; no `discord list` |
| 5 | Root outside Temp, refused inside it | default only | defaults are `%ProgramData%\Broodforge\<instance>` or `/srv/broodforge/<instance>`; a `--root` under Temp is not refused (tests use one) |
| 6 | Rerun keeps hand edits (ordered JSON, `//` keys, BOM) | yes | the rerun rule per key; `config.Doc` (`internal/config/setuptemplate.go:141`) keeps order and repeated `//` keys, escapes nothing, trims a BOM and drops it on a rewrite |
| 7 | Repository asked; a git that can ask nothing; a dry-run push check, the handoff's push too | partly | `--repo` asked with no default; a URL with a credential refused; helpers cleared, askpass, and a stored git token (`AddGit`), so https works; no ssh batch mode, no push check |
| 8 | Mode asked | no | `prompt` written with no question (Decision 2); main has a third mode, `auto` |
| 9 | Engine found, version recorded | yes, narrower | pinned place, configured path, `PATH`; an updated engine is `mismatch-engine`, lifted by `setup engine --yes`; no `~/.local/bin`, no launcher reason code, no `engine.gitBashPath` discovery |
| 10 | Detached start (`CREATE_NO_WINDOW`, new group, breakaway tried, never `DETACHED_PROCESS`) | no | `next` says to run `serve`; `dev-task.ps1` covers Windows from an elevated install; `setup service` unbuilt |
| 11 | The setup holds the control address | yes | `internal/setup/writer.go`, with a `status` reply (`config: setup`) the branch lacks |
| 12 | `serve` listens from its probe; handlers registered after the gateway opens | no | bugs 2 and 3 below |
| 13 | `credentials.OpenReader`, no sweep for readers | no | bug 1 below |
| 14 | Step 10: guided `/register`, `/credential add`, the relayed sign-in (the branch's P22, unbuilt) | partly, unbuilt | main's P25 `setup login <id>` is the elevated service-account form; a first credential becomes the default (`934c79c`); on a same-account root `credential login --done` is still typed by hand |
| 15 | Hidden paste in Git Bash (`x/term`, then `stty`) | no | hidden read on a Windows console or a Unix terminal only; stdin as a pipe makes every question `needs-input` |

**The owner's decisions of 2026-11-24 and 25** (the record: the branch's `04-ux-setup-engine-and-start.md`, its end).

| Decision | Main's record it meets | Verdict |
|---|---|---|
| The shape: ids picked from lists, the owner makes channels and role by hand | option C, the owner's of 2026-10-26: the bot creates them by name, Manage Roles on the invite and removed at the end | conflict; re-ask (Q1) |
| Answers 1, 2, 10, 13: every text approved | the owner's texts of 2026-10-26 and 2026-10-31 in `0027-setup-commands.md` | approved for steps main has in another shape; `S2`, `S3`, most of `S6`'s engine texts, `S8.ok` and step 10's fit as written, the rest is rewritten and re-approved; `S1.repo-clone` and `S1.repo-push-https` are false on main, whose bot does use a stored token on https |
| 3: the stronger warning at the role (`5d`) | none | carry; "which is you" is true on a same-account root only |
| 4 and 12: the first sign-in guided; the relay hold of ADR 0020 lifted for the host, the owner passing link and code | 0020's entry of 2026-10-16 ("not enabled before an answer") stands; 0027 Decision 8: "until it exists, `setup login` and the browser step stay" | the decision stands but is recorded nowhere on main: a new dated 0020 amendment quoting it (Q6) |
| 5: the bot started in the background | the closing text of 2026-10-31, "Nothing is running yet: start the bot with <path> serve"; the task | conflict; re-ask (Q5) |
| 6: the panel command printed, none posted | none | carry |
| 7: the mode asked, acts freely recommended with the real engine | Decision 2, no question; the reason given (subagents cut short in prompt mode) ended with ADR 0029 and P40, pushed at `1f8e9ab`; `auto` exists | re-ask with today's facts (Q3) |
| 8: the repository asked, a practice one the default | asked, no default, `needs-input-repo` | the asking is main's already; the default is new (Q4) |
| 9: the notice channel required | main creates it, private | same |
| 11: pull requests deferred to an idea | main writes `forge: github` and `handoff: pull-request` for a github.com URL and stores the token since P21 | moot: the idea's premise (no credential can hold a git token) is false on main |
| Weekly HOLD 90 (`b5baf70`) | main's policy has 97 | drop |

**The reviews' bugs, in main's code.**

| # | Bug | Main | Evidence |
|---|---|---|---|
| 1 | A reader's open of the credential store removes the temp file a serving bot is about to rename | yes | the sweep is in the only open (`internal/credentials/vault.go:62`); `BotToken` (`service.go:398`) and `internal/cli/engine.go:489` call it; reached by `discord check`, `setup --check` (documented to run beside a bot; `internal/setup/discord.go:116`), `engine run --real`, `engine record` |
| 2 | `serve` probes its address early and listens late | yes | probe `internal/cli/serve.go:243`, vault open `:253`, migrations `:258`, listen `:379`; a `setup` (`writer.go:45-50`) or a second `serve` that binds in between is met only after the first has swept, migrated and reconciled |
| 3 | A `stop` sent while the bot starts can be answered "the bot is stopping already" | yes | handlers are registered and the address bound (`serve.go:378-379`) before the gateway opens (`:387`), but `Serve` runs only after `startBot` returns, so a connection made meanwhile waits, it is not refused; once served, the `stop` handler's send on the unbuffered `stopReq` (`:202`, `:664-666`) races the main loop reaching its select (`:146`) and loses to the `default`; read, not run |
| 4 | The bot's push can ask over ssh | yes, at more sites | `GIT_TERMINAL_PROMPT=0` (`internal/git/git.go:138`), helpers cleared, askpass; nothing puts ssh in batch mode on the handoff's push (`handoff.go:518`), the land's push (`:851`), the canonical's fetch (`create.go:85`) or setup's clone (`:208`); what ssh does under the task, which has no console, was not observed |
| 5 | A BOM in a configuration file | no | `config.Load`, `ParseDoc`, `readInstanceName` and the export parser trim it (`internal/config/parse.go:241`) |
| 6 | An address with a password kept in plain text | no | `config.RepoURLCredential` (`internal/config/export.go:127`), `bad-args` |

## Next

**The owner's answers, 2026-11-25** (relayed by the coordinator the same day).

- Q1, channels and role: created by name as on main; picked from lists where he declines the create.
- Q2, the guided prose: it wraps main's steps; texts that fit stay as approved; rewritten ones return to him.
- Q3, the mode: not asked; main's `prompt` with no question stands.
- Q4, the repository: a practice repository is the default answer on a root with no project.
- Q5, the start: the bot is always started in the background at the end.
- Q6, the relay lift: carried to main as a dated ADR 0020 amendment, unchanged.
- Q7, whether main's `setup` asks in Git Bash: pending his run; it is P45's first owner step.
- Q8, an existing live root: none to keep; it is remade with main's `setup`.

**Designed from them, 2026-11-25**: ADR 0027's amendment of that date with its companion
`docs/design/decisions/0027-setup-guided.md`; amendments of ADRs 0020 (the relay), 0021 (migrations: main's
`setup` migrates the store too, `internal/setup/setup.go:393`) and 0022 (the reader's open); the texts in
`docs/design/04-ux-setup.md` and `04-ux-setup-start-and-sign-in.md`, each marked approved or pending;
`docs/design/05-debug-interface-discord-list.md`; the passes in `docs/design/08-implementation-plan-setup-guided.md`,
numbered after main's last, P40. One choice made there: a starting bot answers `starting`, a code of its
own, where the branch answered `unknown-command`.

| Pass | What | From the branch (reference, never a patch) | Redone on main |
|---|---|---|---|
| P41 | the reader's open (bug 1) | `vault.go`, `service.go` of `869f395`; `engine.go` and tests of `886db92` | `setup --check`'s read covered by a test |
| P42 | `serve` listens at its probe (bugs 2, 3) | `serve.go`, `registry.go`, `status.go`, `serve_order_test.go` of `886db92` | on main's `serve.go`; the `starting` code; `dev-task.ps1` read |
| P43 | a git that can ask nothing; the push check (bug 4) | `internal/git/noprompt.go` and its test (`886db92`) | all four sites; the stored token passed; `CloneNamed`, `CheckAddress` dropped |
| P44 | `discord list` | `internal/discord/list.go`, its test, the command (`869f395`, `2e4110a`) | main's REST surface and fake; no store fallback |
| P45 | the guided run, the practice repository, the picks | both `04-ux-setup*.md` (`7222c01`, `22c3348`), `setup_text.go`, `prompt.go` (`886db92`) | texts keyed to main's steps; a log; a token stored only once accepted; no live root under Temp |
| P46 | the engine search | the `preflight.go` hunk (`886db92`) | `~/.local/bin`, `--engine-path`, `engine.gitBashPath`; no mode or engine question |
| P47 | the start | `internal/spawn/detached.go`, both `process_*.go` hunks, the test (`886db92`) | always, on a live root; through the installed task when there is one; `--start no` for scripts |
| P48 | the sign-in on a same-account root | the branch's P22 design, unbuilt there | `setup login` without an id; the piped login observed again on engine 2.1.319 |

Dropped: `setup discord` as a command, its ADR and plan numbers; the scratch-shaped root and its flags; the
ids file; `internal/cli/setup_config.go` (main's `config.Doc`); the branch's 0022 amendment for the hold
(main's ADR 0027 made it); `scripts/setup-discord-live.sh`; `golang.org/x/term` unless Q7's run asks for it;
the mode question, the engine question and the review screen; the pull-request idea, the stale-canonical
edit (P30 fetches), the HOLD commit and the branch's handoff. The branch's two TMP facts for
`docs/reference/go-on-windows.md` are still to port, a `tester` edit.

Resolves when P41 to P48 are built or declined, the pending texts are approved and the branch is deleted.

Resolved (2026-12-08): P41 to P48 are committed on main (`4179383`, `66d5257`, `1445400`, `5c93a44`, `627b9da` and
`366e149`, `7886340`, `6b3241b`, `6c42c84`), the texts in `04-ux-setup*.md` were all approved by 2026-11-28 (the last batch, `22fdd09`; `textPracticeTaken`, a
P45 string outside them in `internal/setup/state.go`, still waits on the owner) and the local branch is
gone, so the resolve conditions are met. The branch's two TMP facts meant for `docs/reference/go-on-windows.md`
were never written into this finding, and the commits that held them (`886db92` and its neighbours) are in no clone;
they were lost, unported, by the owner's decision: "facts lost. resolve it." (the owner, 2026-12-08). The two TMP facts are
not promoted; `promoted_to:` names the ADR the finding's decisions went to.
