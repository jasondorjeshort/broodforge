// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/policy"
	"github.com/jasondorjeshort/broodforge/internal/session"
)

// Every string a person sees in Discord is built here, from 04-ux.md, so the wording is read
// and changed in one file. A string 04 does not give word for word is marked `not 04:`; the
// pass report lists them for the owner.
//
// not 04: names. 04 writes a first name ("driver Jason", "Allowed by Jason", "Stopped by
// Jason", "ended by Jason"); these strings show the full registered git name, which is all the
// store holds. The header, prompt answers, Stop line and summary carry it. Owner's call.

// MessageLimit is Discord's content limit; near it a working message is frozen and a new one
// continues it (R-22), and a final message is split.
const MessageLimit = 2000

// maxLineRunes bounds one line, so a line plus a header always fits in one message.
const maxLineRunes = 1900

// modeName is the mode's name people see (04, Owner 7).
func modeName(mode string) string {
	switch mode {
	case policy.ModePolicy.String():
		return "acts freely"
	case policy.ModeAuto.String():
		return modeAutoLabel
	}
	return "asks first"
}

// modelShort is the footer's model name: `Opus` for claude-opus-5-5 (04, The turn loop); an id
// policy does not know is shown as it is.
func modelShort(id string) string { return session.ModelShort(id) }

// modelLine is the header's model line (04-ux-session-controls.md, Model and effort): `Model:
// Opus (this channel's default). Effort: high.`, the parenthesis `this channel's default`,
// `chosen at start` or `from turn <n>`; `Model: the engine's own.` when nothing set one;
// `Effort:` only once set.
func modelLine(m headerState) string {
	line := modelPart(m)
	if m.effort != "" {
		line += " Effort: " + m.effort + "."
	}
	return line
}

func modelPart(m headerState) string {
	if m.model == "" {
		return "Model: the engine's own."
	}
	return "Model: " + modelShort(m.model) + " (" + m.why + ")."
}

// modelQueryText is /model's answer: the model line, then how to switch.
func modelQueryText(m headerState) string {
	a := policy.ModelAliases()
	list := strings.Join(a, ", ")
	if n := len(a); n > 1 {
		list = strings.Join(a[:n-1], ", ") + " or " + a[n-1]
	}
	return modelPart(m) + " Switch with /model " + list + "."
}

// maxEchoRunes bounds the value a refusal repeats. not 04: 04 echoes the value whole.
const maxEchoRunes = 40

func echo(v string) string {
	if r := []rune(v); len(r) > maxEchoRunes {
		return string(r[:maxEchoRunes]) + "…"
	}
	return v
}

// notAModelText and notAnEffortText are 04's refusals of a value policy does not know.
func notAModelText(v string) string {
	return "Not a model: " + echo(v) + ". Models: " + session.ModelsText() + "."
}

func notAnEffortText(v string) string {
	return "Not an effort: " + echo(v) + ". Efforts: " + session.EffortsText() + "."
}

// driverOnlyText refuses a switch of the model, effort or mode by someone who is not the
// driver, on the slash command and the menu pick alike (04-ux-session-controls.md, The header's
// menus; the owner's wording, 2026-10-24). what is "model", "effort" or "mode". The service's
// own refusal, which the CLI prints and the audit row keeps, is `<what> needs the driver, <name>`.
func driverOnlyText(name, what string) string {
	return "Only the driver, " + name + ", can change the " + what + "."
}

// sessionEndedText answers what reaches session-closed (End session, a switch or a pick, a venue
// message) on a session that is ending or ended (04-ux-session-controls.md, The header's menus).
const sessionEndedText = "This session has ended."

// interruptedRefusalText answers session-closed on an interrupted session, a plain message or any
// action but end (04, Failure flows: interrupted refusal; ADR 0026, the owner's wording).
const interruptedRefusalText = "This session was interrupted by a restart. /session end hands off its work."

// interruptedNoticeText is the venue's notice after a restart (04, Failure flows: interrupted
// (R-17); 03 Startup 10): the tree's commits, `1 commit` in the singular, `Its tree is kept.`
// when the count could not be read, `Its tree is missing.` when the tree is gone (owner-approved
// 2026-10-24).
func interruptedNoticeText(commits *int, missing bool) string {
	tree := "Its tree is kept."
	switch {
	case missing:
		tree = "Its tree is missing."
	case commits != nil:
		tree = "Its tree is kept with " + plural(*commits, "commit", "commits") + "."
	}
	return "Broodforge restarted; this session was interrupted. " + tree +
		" Resuming the conversation is not supported yet; /session end hands off what exists, or start a new session."
}

// The header's select menus (04-ux-session-controls.md, The header's menus): the placeholder of
// a menu with nothing set echoes the header's line, and the mode menu's options are Owner 7's
// names.
const (
	modelEngineOwnPlaceholder  = "Model: the engine's own"
	effortEngineOwnPlaceholder = "Effort: the engine's own"
	modeAsksFirstLabel         = "asks first"
	modeActsFreelyLabel        = "acts freely (within reach)"
	// modeAutoLabel is the third mode's label wherever the other two appear (the header's Mode:
	// line, the footer, the menu). Placeholder (04-ux-session-controls.md, the third mode;
	// Owner 7): not owner-worded.
	modeAutoLabel = "auto (within reach)"
)

// modelPlaceholder is the model menu's placeholder for a model the map does not name: the
// header's words, `Model: <id>`.
func modelPlaceholder(id string) string { return "Model: " + id }

// tokens is a token count as 04 writes it: 950, 48.2k, 212k, 1.2M.
func tokens(n int64) string {
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 100_000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
}

// clock is a turn's elapsed time as 04 writes it: 0:12, 1:42; past an hour 1:02:03.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// span is a session's length as the summary writes it: 1h 12m; not 04: 12m under an hour and
// 45s under a minute.
func span(d time.Duration) string {
	s := int64(d / time.Second)
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh %dm", s/3600, s/60%60)
	case s >= 60:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%ds", s)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// mention is a user mention as Discord sends it; Discord shows it as @<name>.
func mention(user string) string { return "<@" + user + ">" }

// channelRef is a channel mention as Discord sends it; Discord shows it as #<name>.
func channelRef(id string) string { return "<#" + id + ">" }

// venueName is a private channel's name (04, Venue): `s0001-jason`, the driver's first name
// lowercased, letters and digits only.
func venueName(id, driverName string) string {
	first := ""
	if f := strings.Fields(driverName); len(f) > 0 {
		first = strings.ToLower(f[0])
	}
	var b strings.Builder
	for _, r := range first {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return id
	}
	return id + "-" + b.String()
}

// roleList names a channel's role list for people: `the driver`, a group name capitalised
// (`Trusted`), a raw role id as a role mention. not 04: the joining with commas.
func roleList(list []string) string {
	if len(list) == 0 {
		return "nobody"
	}
	out := make([]string, len(list))
	for i, e := range list {
		switch {
		case e == policy.RoleDriver:
			out[i] = "the driver"
		case channelIDRE.MatchString(e):
			out[i] = "<@&" + e + ">"
		default:
			out[i] = strings.ToUpper(e[:1]) + e[1:]
		}
	}
	return strings.Join(out, ", ")
}

// credentialKindName is the header's credential kind: 04's `Claude subscription`; not 04:
// `API key` for a key.
func credentialKindName(kind string) string {
	if kind == "api-key" {
		return "API key"
	}
	return "Claude subscription"
}

// headerText is the venue's pinned header (04, Starting and the first message).
// not 04: the name in it is the full registered name (see the top of this file).
func headerText(id string, st *session.StartInfo, m headerState) string {
	return "Session " + id + " on " + st.ProjectName + ", branch " + st.Branch + ", driver " + st.DriverName + ".\n" +
		canonicalStaleLine(st.CanonicalStale) +
		"Mode: " + modeName(m.mode) + " (" + m.modeWhy + "). Credential: " + st.Credential + " (" + credentialKindName(st.CredentialKind) + ").\n" +
		modelLine(m) + "\n" + // not 04: the line's place in the header
		"Reach: " + st.Reach + ". " + idleSentence(m.idle) + " Who may answer prompts: " + roleList(st.Answer) + ".\n" +
		"Write what you want done. Everyone who writes here is handed to the agent by name."
}

// canonicalStaleLine is the header's second line when the fetch at session start failed (04,
// canonical-stale, wording pending the owner), "" otherwise. not 04: <when> is the store time of
// the last fetch that succeeded, or "before the bot started" when this bot has made none.
func canonicalStaleLine(st *session.CanonicalStale) string {
	if st == nil {
		return ""
	}
	when := st.LastFetched
	if when == "" {
		when = "before the bot started"
	}
	return "The project's " + st.Branch + " could not be fetched (" + firstOf(splitLines(st.Error)) +
		"); this session starts from the copy on the host, last fetched " + when + ".\n"
}

// canonicalDivergedText is 04's canonical-diverged refusal in the venue (the owner's answer
// 2026-10-31).
func canonicalDivergedText(branch string) string {
	return "Could not start a session: the remote's " + branch + " history was rewritten, so the host's copy no longer matches. The owner needs to reset it."
}

// DivergedNotice is the line the notice channel gets beside canonicalDivergedText, with the
// command that resets the host's copy (owner's answer 2026-10-31, the command as the reviewer
// corrected it: the canonical has its default branch checked out, where `branch -f` is
// refused, so `reset --keep`, 05-debug-interface-git.md, The fetch at session start). The
// canonical is written with the home directory as `~`, since the channel is read in Discord.
func DivergedNotice(project, branch, canonical, remote string) string {
	return project + ": host copy of " + branch + " diverged from the remote. Fix: git -C " + quoteSpace(tildePath(canonical)) +
		" reset --keep " + remote + "/" + branch
}

// tildePath writes p with the current user's home directory as `~` (bash and PowerShell both
// expand it), so a host path posted to Discord does not name the account; p is unchanged
// outside the home directory or when it cannot be read.
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	slash, h := filepath.ToSlash(p), strings.TrimSuffix(filepath.ToSlash(home), "/")
	if len(slash) > len(h) && strings.EqualFold(slash[:len(h)], h) && slash[len(h)] == '/' {
		return "~" + slash[len(h):]
	}
	return p
}

// quoteSpace double-quotes a path that holds a space, so a pasted command keeps it one word.
func quoteSpace(p string) string {
	if strings.Contains(p, " ") {
		return `"` + p + `"`
	}
	return p
}

// idleSentence is the header's idle timeout (04-ux-session-controls.md, Idle timeout): `Ends
// after 60 minutes without activity.`, or for none `Never ends for inactivity.`
func idleSentence(idle string) string {
	if idle == "" || idle == "never" {
		return "Never ends for inactivity."
	}
	return "Ends after " + idle + " without activity."
}

// workingHeader is the working message's first line (04, The turn loop): the current step
// after the clock, `running Bash` or `writing`, once the turn has one (owner, 2026-10-24).
func workingHeader(turn int, elapsed time.Duration, step string) string {
	head := "Working · turn " + strconv.Itoa(turn) + " · " + clock(elapsed)
	if step != "" {
		head += " · " + step
	}
	return head
}

// The working header's steps (04, The turn loop; owner, 2026-10-24): a tool call outstanding,
// named by its tool, or the agent's text.
const stepWriting = "writing"

func stepRunning(tool string) string { return "running " + tool }

// waitingHeader replaces it on a working message frozen while a call waits for an answer.
// not 04.
func waitingHeader(turn int, elapsed time.Duration) string {
	return "Waiting for an answer · turn " + strconv.Itoa(turn) + " · " + clock(elapsed)
}

// Footer labels: 04's Idle (owner, 2026-10-24; was Done) and Stopped; not 04: Failed, for a
// turn that ended in an error.
const (
	labelIdle    = "Idle"
	labelStopped = "Stopped"
	labelFailed  = "Failed"
)

// idleLabel is a completed turn's label: `Idle`, and when the turn's last step was a tool call
// or its result, `Idle · ended on a tool call, no closing message` (04; owner, 2026-10-24).
func idleLabel(endedOnCall bool) string {
	if endedOnCall {
		return labelIdle + " · ended on a tool call, no closing message"
	}
	return labelIdle
}

// footer is a turn's last line (04, The turn loop; Owner 5).
func footer(label string, turn int, elapsed time.Duration, u *session.TurnUsage) string {
	if u == nil {
		u = &session.TurnUsage{}
	}
	out := tokens(u.Out) + " out"
	if u.OutUnknown {
		out = "out unknown"
	}
	parts := []string{label, "turn " + strconv.Itoa(turn), clock(elapsed), tokens(u.In) + " in / " + out,
		"session " + tokens(u.SessionIn)}
	if u.Model != "" {
		parts = append(parts, modelShort(u.Model))
	}
	parts = append(parts, modeName(u.Mode))
	return strings.Join(parts, " · ")
}

// stoppedText is 04's Stop line, above the footer.
// not 04: the name in it is the full registered name (see the top of this file).
func stoppedText(by string, elapsed time.Duration) string {
	return "Stopped by " + by + " after " + clock(elapsed) + ". What was done so far stays in the tree. Say what to do next."
}

// turnFailedText is 04's turn-failed flow; not 04: `exit unknown` when no code was seen.
func turnFailedText(exit string) string {
	if exit == "" {
		exit = "unknown"
	}
	return "The agent's process ended without a result (exit " + exit + "). Nothing in the tree was lost; tokens so far are recorded. Send your message again, or end the session."
}

// turnErrorText is a turn that ended in an error with a reason. not 04: 04's turn-failed
// wording with the reason in place of the exit code.
func turnErrorText(reason string) string {
	return "The agent's turn ended in an error (" + reason + "). Nothing in the tree was lost; tokens so far are recorded. Send your message again, or end the session."
}

// promptText is the permission prompt (04, Permission prompts): the mention so a phone buzzes,
// the call's trace line, the full command, and the parallel-calls line when the engine dropped
// some (C28). A subagent's live request names its agent type after the turn number (ADR 0029
// rule 4; the owner's answer of 2026-11-07: the agent type after the turn number).
func promptText(driver string, turn int, agent, trace, command string, dropped int, byEngine bool, reason string) string {
	head := mention(driver) + " Permission needed · turn " + strconv.Itoa(turn)
	if agent != "" {
		head += " · " + agent
	}
	lines := []string{head, trace}
	if command != "" {
		lines = append(lines, "Command: "+command)
	}
	if dropped > 0 {
		lines = append(lines, "The agent asked for "+strconv.Itoa(dropped+1)+" actions at once; this is the last. The others will be asked again one at a time.")
	}
	if byEngine {
		// Shape A of the hook contract's Auto mode: the engine's own check asked. Placeholder
		// (04-ux-session-controls.md, the third mode; Owner 7): not owner-worded.
		if reason == "" {
			reason = "no reason given"
		}
		lines = append(lines, "The engine's check asked: "+reason)
	}
	return strings.Join(lines, "\n")
}

// promptButtons are the prompt's three buttons (04, Owner 6).
func promptButtons(id, toolUseID, tool string) []Button {
	cid := func(d string) string {
		return CustomID{Kind: IDAnswer, Session: id, ToolUseID: toolUseID, Decision: d}.String()
	}
	return []Button{
		{Label: "Allow", CustomID: cid(DecisionAllow), Style: StyleSuccess},
		{Label: "Deny", CustomID: cid(DecisionDeny), Style: StyleDanger},
		{Label: "Allow " + tool + " this session", CustomID: cid(DecisionAllowSession), Style: StyleSecondary},
	}
}

// answeredText is what a prompt becomes once answered (04): `Allowed by Jason`, `Denied by
// Jason`, `No answer; denied`. not 04: the trace line kept under it, and `No answer; <cause>`
// for a call dropped because the session ended or the bot stopped.
// not 04: the name in it is the full registered name (see the top of this file).
func answeredText(ev session.Event, by, trace string) string {
	var first string
	switch {
	case ev.DecidedBy == session.DecidedByPromptTimeout:
		first = "No answer; denied"
	case ev.Decision == session.DecisionDropped:
		first = "No answer; " + ev.Reason
	case ev.Decision == session.DecisionAllow:
		first = "Allowed by " + by
	default:
		first = "Denied by " + by
	}
	return first + "\n" + trace
}

// modeChangedText is the mode switch's post (04-ux-session-controls.md, Policy mode); not 04:
// the asks-first form.
func modeChangedText(mode, reach string) string {
	switch mode {
	case policy.ModePolicy.String():
		return "From the next turn: acts freely. Broodforge answers permission prompts itself, inside this\nchannel's reach (" + reach + "). Switch back with /session mode asks-first."
	case policy.ModeAuto.String():
		// Placeholder (04-ux-session-controls.md, the third mode; Owner 7): not owner-worded.
		return "From the next turn: auto (within reach). Broodforge still decides what is inside this channel's\nreach (" + reach + "); the engine's own check reviews each action there and only the risky ones stop.\nSwitch back with /session mode asks-first."
	}
	return "From the next turn: asks first. Permission prompts come here for an answer. Switch with /session mode acts-freely."
}

// handoffRefusedText is 04's handoff-refused flow around the refusal's own message.
func handoffRefusedText(message string) string {
	return "Not handed off: " + strings.TrimSuffix(message, ".") + ". Ask the agent to amend them, then end the session again."
}

// handoffRefusedHeldText is 04's handoff-refused flow on an interrupted session: the same first
// sentences, then the owner's retry, which the event's text already ends with
// (session.HeldHandoffSentence; owner-approved 2026-10-24).
func handoffRefusedHeldText(text string) string { return "Not handed off: " + text }

// handoffFailedText is 04's handoff-failed flow; not 04: the refusal code as the one line.
func handoffFailedText(id, code string, commits int) string {
	return "Push rejected by the remote: " + code + ". Your " + plural(commits, "commit is", "commits are") +
		" kept on the host as " + id + "; the owner can retry with broodforge worktree handoff " + id + "."
}

// summaryText is the session's summary (04, Ending a session).
// not 04: the name in it is the full registered name (see the top of this file).
func summaryText(id string, end *session.EndInfo, ended time.Time) string {
	by := end.By
	if by == "" {
		by = "the idle timeout" // not 04
	}
	head := "Session " + id + " ended by " + by
	if end.Commits == 0 && (end.Outcome == "none" || end.Outcome == "" || end.Outcome == "discarded") {
		return head + " · 0 commits · nothing to push; the tree was removed."
	}
	started, err := time.Parse(time.RFC3339, end.StartedAt)
	length := ""
	if err == nil {
		length = " · " + span(ended.Sub(started))
	}
	model := ""
	if end.Model != "" {
		model = " · " + modelShort(end.Model)
	}
	lines := []string{head + length + " · " + plural(end.Turns, "turn", "turns") + " · " + tokens(end.In) + " in / " + tokens(end.Out) + " out" + model}
	switch {
	case end.Outcome == "pull-request":
		branch := "Branch " + end.Branch + " -> pull request " + pullNumber(end.URL) + end.URL
		if end.WIP != "" {
			branch += " " + wipNote // not 04: the owner's note on the request's line
		}
		lines = append(lines, branch)
		if end.Title != "" {
			lines = append(lines, "Title: "+cutRunes(end.Title, summaryTitleRunes)) // not 04: 04 says the summary shows the title, not how
		}
	case end.Outcome == "pushed" && end.WIP != "":
		// 04-ux-session-end.md: the owner's line in place of the branch line.
		lines = append(lines, plural(end.Commits, "commit", "commits")+" · pushed to "+end.Branch+" "+wipNote)
	case end.Outcome == "pushed":
		lines = append(lines, "Branch "+end.Branch+" -> pushed") // not 04
	case end.Outcome == "discarded":
		// 04-ux-session-end.md: the owner's line in place of the branch line, then the ref.
		lines = append(lines, plural(end.Commits, "commit", "commits")+" · discarded; recoverable on request")
		if end.Ref != "" {
			lines = append(lines, "Kept as "+end.Ref+" in the project's canonical.") // not 04
		}
	case end.Outcome == session.OutcomeTreeMissing:
		// 04, Ending a session: a held session's tree gone, its commits still on the host.
		lines = append(lines, "Branch "+end.Branch+" -> not handed off: its tree is missing on the host; the owner can recover refs/sessions/"+
			id+" from the canonical.")
	case end.Outcome == "none" && end.Commits == session.CommitsUnknown:
		// 04, Ending a session: the owner's worktree handoff ran earlier and pushed nothing.
		lines = append(lines, "Branch "+end.Branch+" -> handed off earlier on the host; nothing more to push.")
	default:
		lines = append(lines, "Branch "+end.Branch+" -> not handed off ("+end.Outcome+")") // not 04
	}
	switch {
	case len(end.Log) > 0:
		lines = append(lines, commitsLine(end.Log))
	case end.Commits != session.CommitsUnknown: // an escape's count is not known: no line
		// not 04: a handoff that did not read its commits (refused before the check) has the count only.
		lines = append(lines, "Commits: "+strconv.Itoa(end.Commits))
	}
	co := "none" // not 04
	if len(end.CoAuthors) > 0 {
		co = strings.Join(end.CoAuthors, ", ")
	}
	lines = append(lines, "Author: "+end.Author+". Co-authors: "+co+".", "Unmerged subagent branches removed: none.")
	return strings.Join(lines, "\n")
}

// The summary's bounds, so it stays one message: the commits listed, each subject's length, and
// the title's.
const (
	summaryCommits      = 10
	summarySubjectRunes = 72
	summaryTitleRunes   = 200
)

// commitsLine is 04's `Commits: a1b2c3d Add config reload · 9f8e7d6 Test last-good fallback`:
// each commit's short hash and subject, oldest first. not 04: past summaryCommits the rest are
// counted (` · and 4 more`), and a subject past summarySubjectRunes is cut with `...`.
func commitsLine(log []session.CommitLine) string {
	parts := make([]string, 0, min(len(log), summaryCommits)+1)
	for i, c := range log {
		if i == summaryCommits {
			parts = append(parts, "and "+strconv.Itoa(len(log)-summaryCommits)+" more")
			break
		}
		hash := c.Hash
		if len(hash) > 7 {
			hash = hash[:7]
		}
		parts = append(parts, hash+" "+cutRunes(c.Subject, summarySubjectRunes))
	}
	return "Commits: " + strings.Join(parts, " · ")
}

// cutRunes is s cut to n runes, the cut marked `...`.
func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

// discardConfirmText is End and discard's confirm (04-ux-session-end.md; the owner's line,
// 2026-10-31): `Discard session <id>? Its <n> commits stay recoverable.`. not 04: `Its 1
// commit stays` in the singular, as the interrupted notice's `1 commit`, and `Its commits` when
// the count could not be read.
func discardConfirmText(id string, commits int) string {
	what := "Its commits stay"
	switch {
	case commits == 1:
		what = "Its 1 commit stays"
	case commits >= 0:
		what = "Its " + strconv.Itoa(commits) + " commits stay"
	}
	return "Discard session " + id + "? " + what + " recoverable."
}

// wipNote is the end's WIP commit in the summary (04-ux-session-end.md; the owner's line,
// 2026-10-31): `(WIP: uncommitted changes committed at end)`.
const wipNote = "(WIP: uncommitted changes committed at end)"

// endingText is 04's line while the end's handoff runs (Ending a session): `Ending: checking
// and handing off 3 commits...`. not 04: `the commits` when the count could not be read.
func endingText(commits *int) string {
	what := "the commits"
	if commits != nil {
		what = plural(*commits, "commit", "commits")
	}
	return "Ending: checking and handing off " + what + "..."
}

// pullNumber is `#42 ` from a pull request URL ending in /pull/42, "" otherwise.
func pullNumber(url string) string {
	i := strings.LastIndex(url, "/pull/")
	if i < 0 {
		return ""
	}
	n := url[i+len("/pull/"):]
	if _, err := strconv.Atoi(n); err != nil {
		return ""
	}
	return "#" + n + " "
}

// Inbound replies and refusals (04, Registration; The project channel and the panel;
// Credentials). Every refusal is ephemeral.
const (
	notRegisteredText = "You are not registered. Run /register with your name and email first; it takes ten seconds."
	keyPastedText     = "Never paste a key in chat. Use /credential add kind:api-key, which opens a private form."
	lobbyHintText     = "Start a session with the button above or /session start; this channel is the lobby."
)

// pairText is `Name <email>` for a Discord reply: Discord reads a bare <...> as its own markup and
// drops the brackets, so they are escaped (04, Registration; approved 2026-11-27).
func pairText(name, email string) string {
	return name + ` \<` + email + `\>`
}

func registeredText(name, email string) string {
	return "Registered. Commits you drive are authored as " + pairText(name, email) + ".\nNext: add a credential with /credential add, then start a session from a project channel."
}

func updatedText(oldName, oldEmail, name, email string) string {
	return "Updated. Commits you drive are now authored as " + pairText(name, email) + " (was " + pairText(oldName, oldEmail) + ")."
}

func unchangedText(name, email string) string {
	return "Already registered as " + pairText(name, email) + "; nothing changed."
}

func startRolesText(channel string) string {
	return "Your roles do not allow starting a session in " + channelRef(channel) + ". Ask a server admin."
}

// contributeRolesText is a venue message refused for roles. not 04: adapted from the invite's.
func contributeRolesText(channel string) string {
	return "Your roles do not allow contributing in " + channelRef(channel) + "."
}

func couldNotStartText(reason string) string { return "Could not start a session: " + reason + "." }

// subscriptionReadyText is 04's reply to /credential add kind:subscription (the relay off), in
// two forms by who asks (the owner's answer 2026-10-31): the owner gets the host command, host
// being the prefix every printed host command takes (Config.HostCommand), a member what the
// owner does for them. Who the owner is (the bot application's owner): pending the owner's
// review, 2026-10-31. The command on a line of its own (hostLoginLines): pending the owner's
// review, 2026-11-27.
func subscriptionReadyText(id string, owner bool, host string) string {
	if owner {
		return id + " is added. Sign it in on the host:" + hostLoginLines(id, host)
	}
	return id + " is added. The owner signs it in on the host and sends you a link; reply with the code."
}

// spaceText is 04's S11.space (approved 2026-11-27): after a command printed on a line of its
// own whose program path is quoted, which PowerShell runs only after `& `.
const spaceText = "In PowerShell, type & and a space before that line."

// hostLoginLines is the host sign-in command on a line of its own after the sentence that names
// it (P50: it runs the engine's own sign-in in the owner's terminal), and spaceText on the next
// line when the command opens with a quote.
func hostLoginLines(id, host string) string {
	lines := "\n" + host + " credential login " + id
	if strings.HasPrefix(host, `"`) {
		lines += "\n" + spaceText
	}
	return lines
}

// withDefaultText adds to a /credential add reply that the credential became the member's
// default, their first (the rule is the owner's answer 2026-10-31; the sentence `It is your
// default.` is pending the owner's review, 2026-10-31): a sentence of its own, on a line of its
// own after a reply of several lines or one that ends in a command, so the command is copied
// alone.
func withDefaultText(reply string) string {
	if strings.HasSuffix(reply, ".") && !strings.Contains(reply, "\n") {
		return reply + " It is your default."
	}
	return reply + "\nIt is your default."
}

// noDefaultText is the start refusal of a member with no default (the owner's answer
// 2026-10-31): their one credential named; several named `id:cred-a (or cred-b)`; with listed
// false (the list could not be read) `id:<id>`. Pending the owner's review, 2026-10-31: the
// several form, and with none the reason naming /credential add instead.
func noDefaultText(ids []string, listed bool) string {
	switch {
	case !listed:
		return couldNotStartText("you have no default credential; set one with /credential default id:<id>")
	case len(ids) == 0:
		return couldNotStartText("you have no default credential; add one with /credential add")
	case len(ids) == 1:
		return couldNotStartText("you have no default credential; set one with /credential default id:" + ids[0])
	}
	return couldNotStartText("you have no default credential; set one with /credential default id:" + ids[0] +
		" (or " + strings.Join(ids[1:], " or ") + ")")
}

// apiKeyStoredText is 04's reply to the API-key form.
func apiKeyStoredText(id, last4 string) string {
	return "Stored " + id + " (API key, ends in ..." + last4 + ")."
}

// credentialListText is /credential list: id, kind, label, status and the date last used, one
// credential a line (04). not 04: the layout, and `none yet` for an empty list.
func credentialListText(infos []CredentialInfo) string {
	if len(infos) == 0 {
		return "You have no credentials yet. Add one with /credential add."
	}
	lines := make([]string, 0, len(infos))
	for _, c := range infos {
		status := c.Status
		if status == "needs-login" {
			status = "needs login"
		}
		used := "never used"
		if len(c.LastUsedAt) >= 10 {
			used = "last used " + c.LastUsedAt[:10]
		}
		kind := credentialKindName(c.Kind)
		lines = append(lines, c.ID+" · "+kind+" · "+c.Label+" · "+status+" · "+used)
	}
	return strings.Join(lines, "\n")
}

// The API-key form (04, Credentials): the field's label is 04's; not 04: the title.
const (
	apiKeyModalTitle = "Add an Anthropic API key"
	apiKeyFieldLabel = "Anthropic API key"
)

// otherGuildText answers an interaction from outside the one server the instance serves
// (R-11). not 04.
const otherGuildText = "Broodforge serves one server; use it there."

// credentialRemovedText and credentialDefaultText answer remove and default. not 04.
func credentialRemovedText(id string) string { return "Removed " + id + "." }

func credentialDefaultText(id string) string {
	return "Sessions you start use " + id + " from now on."
}

// loginOnHostText is 04's reply to /credential login with the relay off, in two forms by who
// asks: the owner gets the host command on a line of its own (hostLoginLines), a member what the
// owner does for them. Pending the owner's review, 2026-11-27.
func loginOnHostText(id string, owner bool, host string) string {
	if owner {
		return "Sign " + id + " in on the host:" + hostLoginLines(id, host)
	}
	return "The owner signs " + id + " in on the host and sends you a link; reply with the code."
}

// The login relay's texts (04, Credentials, with relay.loginByDirectMessage on). Standing from
// 2026-10-14: relayDoneText, dmRefusedText, relayNoCodeText and relayExitText. Pending the
// owner's review, 2026-11-27: every other one 04 words. not 04, the coder's: relayExitBareText,
// relayStoppingText and relayNotYoursText; the coordinator's: relayNotRecordedText,
// notLoginButtonText and notLoginFormText.

// subscriptionRelayText is /credential add kind:subscription's reply to the owner and a member
// alike while the relay is on.
func subscriptionRelayText(id string) string {
	return id + " is added. Sign it in with /credential login id:" + id + "; Broodforge sends you the link by direct message."
}

// checkDMText answers /credential login once the link is out by direct message.
const checkDMText = "Check your direct messages from Broodforge."

// relayLinkText is the direct message: the link, unmasked (the one text past the outbound mask),
// and what to do with the button under it.
func relayLinkText(url string) string {
	return "Sign in at " + url + ", then press Enter code and paste the code Claude shows you. The link is valid for 10 min."
}

// The button and the form only the bot receives.
const (
	relayButtonLabel = "Enter code"
	relayModalTitle  = "Sign-in code"
	relayFieldLabel  = "Code"
)

// relayCheckingText replaces the direct message once the form is in, the button gone.
const relayCheckingText = "Checking the code..."

func relayDoneText(id string) string {
	return "Signed in. " + id + " is usable. Broodforge did not see or keep your token; Claude Code wrote it into your own login directory on the host."
}

const (
	dmRefusedText         = "I cannot message you. Enable direct messages from server members in this server's privacy settings and run /credential login again."
	relayNoCodeText       = "No code arrived; the login was cancelled. Run /credential login to try again."
	relayNotConfirmedText = "Login failed: the host could not confirm the sign-in. Run /credential login to try again."
	relayNoAnswerText     = "Login failed: the host's sign-in did not answer. Run /credential login to try again."
	relayReplacedText     = "Replaced by a newer sign-in."
	relayEndedText        = "This sign-in has ended. Run /credential login again."
	relayBusyText         = "Too many sign-ins are running on this host. Try again in a few minutes."
	relayExitBareText     = "Login failed: the engine's sign-in exited without a message. Run /credential login to try again."
	relayStoppingText     = "Broodforge is stopping; run /credential login again once it is back."
	relayNotYoursText     = "This sign-in is another member's."
	// not 04 (the coordinator's wording, for the owner): the status confirmed the sign-in but
	// recording it failed (reason record).
	relayNotRecordedText = "Signed in, but the host could not record it. Run /credential login to try again."
	// not 04: a button or a form whose custom id is the relay's prefix but not its shape.
	notLoginButtonText = "This is not a sign-in button this bot sent."
	notLoginFormText   = "This is not a sign-in form this bot sent."
)

// relayExitText is a non-zero exit's edit: the engine's last line, masked by the caller, its own
// closing full stop folded into 04's; with no line, relayExitBareText.
func relayExitText(line string) string {
	line = strings.TrimSuffix(strings.TrimSpace(line), ".")
	if line == "" {
		return relayExitBareText
	}
	return "Login failed: " + line + "."
}

// relayOffText replaces the direct message when a reload switched the relay off while it waited.
func relayOffText(id string) string {
	return "Sign-in by direct message was switched off on this host, and this sign-in was cancelled. Ask the owner to sign " + id + " in."
}

// startedText is the start's ephemeral reply, naming the venue (a dry run's is the session id).
// not 04.
func startedText(id, venue string) string {
	return "Session " + id + " is open in " + channelRef(venue) + "."
}

// panelText is the project channel's panel (04, The project channel and the panel).
func panelText(projectName, handoff string, start []string) string {
	ending := "ending it makes a pull request"
	if handoff == "push" {
		ending = "ending it pushes the branch" // not 04
	}
	return "Work on " + projectName + " with Claude Code: one session is one branch; " + ending + ". May start: " + roleList(start) + "."
}
