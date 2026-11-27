// SPDX-License-Identifier: GPL-3.0-or-later

package setup

import (
	"context"
	"fmt"
	"net/http"
	"os/user"
	"sort"
	"strings"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/control"
	"github.com/jasondorjeshort/broodforge/internal/discord"
)

// The guided parts of the Discord steps (decisions/0027-setup-guided.md, The guided run; The
// picks; 04's steps 5 to 8): the token's walk, the server as a numbered list, the four channel
// picks and the role pick over discord.List, and the picks' flags. Rows come from the step's own
// connection (SetupAPI.List); nothing here writes to Discord.

// guidedToken is the token step asked at a terminal or under --guided: S2's walk when no token is
// stored, S3.stale's when the stored one was refused, then S3.ask and the hidden read, asked
// again after S3.shape and S3.refused; while Discord does not answer the token is held in memory
// and S3.offline's Enter tries it again, so nothing is stored until Discord accepts it.
func (s *State) guidedToken(ctx context.Context, inst *config.Doc, old string, ask bool) (Line, error) {
	const step = "token"
	s.title(5)
	switch {
	case ask: // `setup token`: a new token for a working one
		s.say(textTokenAbout + textTokenWhere)
	case old != "": // the stored token was refused
		s.sayWrapped(textTokenStale)
		s.say(textTokenWhere)
	default:
		s.say(textAppAsk)
		have, err := s.prompt.YesNo(step, "yes", textAppQuestion, false)
		if err != nil {
			return Line{}, err
		}
		if have {
			s.sayWrapped(textAppHave)
		} else {
			s.say("\n" + textAppCreate)
			if err := s.prompt.Enter(step, textAppCreatePrompt); err != nil {
				return Line{}, err
			}
		}
		s.say("\n" + textTokenAbout + textTokenWhere)
	}
	for {
		v, err := s.prompt.Hidden(step, textTokenAgain)
		if err != nil {
			return Line{}, err
		}
		value := strings.TrimSpace(v)
		if _, err := discord.CheckToken(value); err != nil {
			s.sayWrapped(textTokenShape)
			continue
		}
		for {
			app, verr := s.tryToken(ctx, value)
			if se, ok := discord.Refused(verr); ok {
				if se.Status == http.StatusUnauthorized || se.Status == 0 {
					s.sayWrapped(textTokenRefused)
				} else {
					s.sayWrapped(fmt.Sprintf(textTokenRefusedOther, strings.TrimSuffix(se.Reason, ".")))
				}
				break
			}
			if verr != nil {
				msg := strings.TrimSuffix(control.OneLine(verr.Error()), ".")
				if err := s.prompt.Enter(step, wrap(fmt.Sprintf(textTokenOffline, msg))); err != nil {
					return Line{}, err
				}
				continue
			}
			l, id, err := s.storeToken(inst, old, ask, value)
			if err == nil && id != "" {
				s.sayWrapped(fmt.Sprintf(textTokenOK, app.BotName, app.Name))
				s.say(fmt.Sprintf(textTokenStored, id))
			}
			return l, err
		}
	}
}

// botAccount is 5d's account, the one the bot runs as, and its clause: this account and ", which
// is you" on a same-account root; the service account otherwise.
func (s *State) botAccount() (string, string) {
	backend := config.BackendSameAccount
	if inst, err := s.instanceDoc(); err == nil && inst != nil && inst.String("spawn", "backend") != "" {
		backend = inst.String("spawn", "backend")
	}
	if backend != config.BackendSameAccount {
		return config.SetupAllow[0], ""
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		// Windows names the account HOST\user; the prose names the user alone.
		name := u.Username
		if i := strings.LastIndex(name, `\`); i >= 0 {
			name = name[i+1:]
		}
		return name, textWhichIsYou
	}
	return "this account", textWhichIsYou
}

// pickGuild is S4.pick: the bot's servers by name, then id, as a numbered list, no default. The
// application read for the bot's name failing is the step's line (a refusal, or a wait).
func (s *State) pickGuild(ctx context.Context, api discord.SetupAPI, gs []discord.SetupGuild) (discord.SetupGuild, *Line, error) {
	const step = "guild"
	app, err := api.Application(ctx)
	if err != nil {
		l, err := discordFail(step, "the application", err)
		return discord.SetupGuild{}, &l, err
	}
	s.title(6)
	gs = append([]discord.SetupGuild(nil), gs...)
	sort.Slice(gs, func(i, j int) bool {
		return gs[i].Name < gs[j].Name || gs[i].Name == gs[j].Name && gs[i].ID < gs[j].ID
	})
	s.say(fmt.Sprintf(textPickGuildHead, app.BotName))
	for i, g := range gs {
		s.say(fmt.Sprintf("  %d. %s", i+1, g.Name))
	}
	n, _, err := s.prompt.Pick(step, "guild", textPickGuild, len(gs), false, 0)
	if err != nil {
		return discord.SetupGuild{}, nil, err
	}
	return gs[n-1], nil, nil
}

// noneText is S4.none, the note of the guild step's wait for the bot to join: the invite link,
// and with a yes to the role question the sentence on Manage Roles.
func (s *State) noneText(app discord.SetupApp, link string, manage bool) string {
	perms := textNonePerms
	if manage {
		perms += textNoneManage
	}
	return fmt.Sprintf(textNoneHead, app.BotName) + "\n  " + link + "\n\n" + wrap(perms) + "\n\n" + textNoneWait
}

// pickUse is what a picked channel is for: the bot's permissions are judged against that use.
type pickUse int

const (
	useLobby pickUse = iota
	useNotice
	useSessions
	useEnded
)

// pickSlot is one of the four picks: its slot of the channels step, its use, its flag's name and
// value, and the slot it may not repeat (the project and notice channels, the two categories).
type pickSlot struct {
	sl   *slot
	use  pickUse
	flag string
	id   string
	pair *slot
}

// usePurpose names a use in a refusal. not 04.
var usePurpose = map[pickUse]string{useLobby: "the project channel", useNotice: "the notice channel",
	useSessions: "the sessions category", useEnded: "the ended-sessions category"}

// pairUse is the use of the slot a use may not repeat.
func pairUse(u pickUse) pickUse {
	switch u {
	case useLobby:
		return useNotice
	case useNotice:
		return useLobby
	case useSessions:
		return useEnded
	case useEnded:
		return useSessions
	}
	return u
}

// sameSlots is the channels step's refusal of one id for two slots (recordSameChannel,
// recordSameCategory), when one of the two was set in this run; "" when they differ.
func sameSlots(lobby, notice, cat, ended *slot) string {
	switch {
	case lobby.have != "" && lobby.have == notice.have && (lobby.set || notice.set):
		return fmt.Sprintf(recordSameChannel, lobby.have)
	case cat.have != "" && cat.have == ended.have && (cat.set || ended.set):
		return fmt.Sprintf(recordSameCategory, cat.have)
	}
	return ""
}

// pickEntry is one row a pick lists: a text channel not carrying a venue mark, or a category.
type pickEntry struct {
	id      string
	name    string   // #<name>, or the category's name
	label   string   // name, with ` (in <category>)` for a text channel inside one
	missing []string // Discord's labels of the permissions the bot lacks for the use
}

// pickEntries is the rows a pick of use lists from res, in List's order.
func pickEntries(res discord.ListResult, use pickUse) []pickEntry {
	var out []pickEntry
	switch use {
	case useSessions, useEnded:
		for _, c := range res.Categories {
			out = append(out, pickEntry{id: c.ID, name: c.Name, label: c.Name, missing: permLabels(c.Sessions)})
		}
	case useLobby, useNotice:
		for _, c := range res.Channels {
			if c.Venue != nil {
				continue // a session's own channel
			}
			e := pickEntry{id: c.ID, name: "#" + c.Name, label: "#" + c.Name}
			if c.ParentName != nil {
				e.label += " (in " + *c.ParentName + ")"
			}
			perms := c.Project
			if use == useNotice {
				perms = c.Notice
			}
			e.missing = permLabels(perms)
			out = append(out, e)
		}
	}
	return out
}

// permLabels is a `perms:ok` or `missing:<names>` column as Discord's labels; nil for perms:ok.
func permLabels(perms string) []string {
	names, ok := strings.CutPrefix(perms, "missing:")
	if !ok {
		return nil
	}
	var out []string
	for _, n := range strings.Split(names, ",") {
		if l := discord.PermissionLabel(n); l != "" {
			out = append(out, l)
		} else {
			out = append(out, n)
		}
	}
	return out
}

// guildName is the guild's name in a guild listing.
func guildName(res discord.ListResult) string {
	if len(res.Guilds) > 0 {
		return res.Guilds[0].Name
	}
	return ""
}

// botRoleName is the bot's own managed role, as S5.perms names it; the bot's name without one.
func botRoleName(res discord.ListResult) string {
	for _, r := range res.Roles {
		if r.Use == discord.RoleBot {
			return r.Name
		}
	}
	return res.Bot.Name
}

// channelFlags takes the picks' flags for slots with no id yet: each id must be in the guild, of
// the slot's kind, usable by the bot for it, and not its pair's id, else `fix  channels  ...`
// and refused-channels.
func (s *State) channelFlags(ctx context.Context, api discord.SetupAPI, guild string, picks []pickSlot) (*Line, error) {
	const step = "channels"
	var res *discord.ListResult
	for _, p := range picks {
		if p.id == "" || p.sl.have != "" {
			continue
		}
		if res == nil {
			r, err := api.List(ctx, guild)
			if err != nil {
				l := noAnswer(step, err)
				return &l, nil
			}
			res = &r
		}
		var e *pickEntry
		for _, c := range pickEntries(*res, p.use) {
			if c.id == p.id {
				e = &c
				break
			}
		}
		kind := "a text channel"
		if p.use == useSessions || p.use == useEnded {
			kind = "a category"
		}
		var msg string
		switch {
		case e == nil: // not 04
			msg = "--" + p.flag + " " + p.id + " is not " + kind + " of " + guildName(*res)
		case len(e.missing) > 0: // the companion's line
			msg = e.name + ": the bot has no " + strings.Join(e.missing, ", ") + " there"
		case p.pair.have == e.id: // not 04
			msg = "--" + p.flag + " " + p.id + " is " + usePurpose[pairUse(p.use)] + " already; pick another"
		}
		if msg != "" {
			l := fix(step, msg)
			return &l, refused(step, msg)
		}
		p.sl.have, p.sl.set = e.id, true
	}
	return nil, nil
}

// pickChannels is S5.picks: the picks for the slots still missing, in 04's order (the project
// channel, the notice channel, the sessions category, the ended-sessions category).
func (s *State) pickChannels(ctx context.Context, api discord.SetupAPI, guild string, picks []pickSlot) (*Line, error) {
	s.sayWrapped(textChannelsPicks)
	for _, p := range picks {
		if p.sl.have != "" {
			continue
		}
		if l, err := s.pickOne(ctx, api, guild, p); err != nil || l != nil {
			return l, err
		}
	}
	return nil, nil
}

// pickOne is one pick: its explanation, then the list (read again on r) and its prompt; an entry
// the bot cannot use gets S5.perms and the list again; an empty list S5.nochannel or
// S5.nocategory and a wait for r.
func (s *State) pickOne(ctx context.Context, api discord.SetupAPI, guild string, p pickSlot) (*Line, error) {
	const step = "channels"
	explain, head, prompt, none := textPickLobby, textHeadChannels, textPromptLobby, textNoChannel
	switch p.use {
	case useLobby:
	case useNotice:
		explain, prompt = textPickNotice, textPromptNotice
	case useSessions:
		explain, head, prompt, none = textPickSessions, textHeadCategories, textPromptSessions, textNoCategory
	case useEnded:
		explain, head, prompt, none = textPickEnded, textHeadCategories, textPromptEnded, textNoCategory
	}
	s.say("\n" + explain + "\n")
	for {
		res, err := api.List(ctx, guild)
		if err != nil {
			l := noAnswer(step, err)
			return &l, nil
		}
		entries := pickEntries(res, p.use)
		if len(entries) == 0 {
			s.sayWrapped(fmt.Sprintf(none, guildName(res)))
			if _, _, err := s.prompt.Pick(step, p.flag, prompt, 0, true, 0); err != nil {
				return nil, err
			}
			continue
		}
		s.say(fmt.Sprintf(head, guildName(res)))
		for i, e := range entries {
			row := fmt.Sprintf("  %d. %s", i+1, e.label)
			if len(e.missing) > 0 {
				row += "  " + fmt.Sprintf(textCannotUse, strings.Join(e.missing, ", "))
			}
			s.say(row)
		}
		s.say(textReadAgain)
		n, again, err := s.prompt.Pick(step, p.flag, prompt, len(entries), true, 0)
		if err != nil {
			return nil, err
		}
		if again {
			continue
		}
		e := entries[n-1]
		switch {
		case len(e.missing) > 0:
			perms := strings.Join(e.missing, ", ")
			s.sayWrapped(fmt.Sprintf(textPickPerms, e.name, perms, botRoleName(res), perms))
			continue
		case e.id == p.pair.have && p.use == useEnded:
			s.sayWrapped(textPickEndedSame)
			continue
		case e.id == p.pair.have && p.use == useNotice:
			s.sayWrapped(textPickNoticeSame)
			continue
		}
		p.sl.have, p.sl.set = e.id, true
		return nil, nil
	}
}

// waitByName is the channels step's wait when some slots came from the picks' flags: the rest by
// name. not 04: the plain run's wait names all four.
func waitByName(slots []*slot) string {
	var want []string
	for _, sl := range slots {
		if sl.have != "" {
			continue
		}
		if sl.category {
			want = append(want, "the category "+sl.name)
		} else {
			want = append(want, "the text channel "+sl.label)
		}
	}
	return "create " + strings.Join(want, " and ") + ", or pass their flags; setup is waiting"
}

// roleFlag is --role-id: a role of the guild a person can be given, else `fix  role  ...` and
// refused-role (not 04).
func (s *State) roleFlag(ctx context.Context, api discord.SetupAPI, guild string, roles []discord.SetupRole) (discord.SetupRole, *Line, error) {
	const step = "role"
	res, err := api.List(ctx, guild)
	if err != nil {
		l := noAnswer(step, err)
		return discord.SetupRole{}, &l, nil
	}
	for _, r := range res.Roles {
		if r.ID == s.opt.RoleID && r.Use == discord.RoleAssignable {
			if sr, ok := findRole(roles, func(x discord.SetupRole) bool { return x.ID == r.ID }); ok {
				return sr, nil, nil
			}
		}
	}
	msg := "--role-id " + s.opt.RoleID + " is not a role of " + guildName(res) + " you can give to people"
	l := fix(step, msg)
	return discord.SetupRole{}, &l, refused(step, msg)
}

// pickRole is step 8's pick among the roles a person can be given (not @everyone, not a bot's
// or an integration's), read again on r; none is S5.norole and a wait for r.
func (s *State) pickRole(ctx context.Context, api discord.SetupAPI, guild string, roles []discord.SetupRole) (discord.SetupRole, *Line, error) {
	const step = "role"
	s.title(8)
	for {
		res, err := api.List(ctx, guild)
		if err != nil {
			l := noAnswer(step, err)
			return discord.SetupRole{}, &l, nil
		}
		var list []discord.ListRole
		for _, r := range res.Roles {
			if r.Use == discord.RoleAssignable {
				list = append(list, r)
			}
		}
		if len(list) == 0 {
			s.sayWrapped(fmt.Sprintf(textNoRole, guildName(res)))
			if _, _, err := s.prompt.Pick(step, "role-id", textPromptRole, 0, true, 0); err != nil {
				return discord.SetupRole{}, nil, err
			}
			continue
		}
		s.say(fmt.Sprintf(textHeadRoles, guildName(res)))
		for i, r := range list {
			s.say(fmt.Sprintf("  %d. %s", i+1, r.Name))
		}
		s.say(textReadAgain)
		n, again, err := s.prompt.Pick(step, "role-id", textPromptRole, len(list), true, 0)
		if err != nil {
			return discord.SetupRole{}, nil, err
		}
		if again {
			continue
		}
		id := list[n-1].ID
		if sr, ok := findRole(roles, func(x discord.SetupRole) bool { return x.ID == id }); ok {
			return sr, nil, nil
		}
		// A role made since the step read the roles: as List shows it.
		return discord.SetupRole{ID: id, Name: list[n-1].Name, Position: list[n-1].Position}, nil, nil
	}
}

// firstOf is the first of its arguments that is not "".
func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
