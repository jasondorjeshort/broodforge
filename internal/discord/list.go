// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	dg "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/session"
)

// `discord list` (05-debug-interface-discord-list.md, ADR 0027's amendment of 2026-11-25, (d)):
// what the bot can see, over REST only and read-only: the bot, the guilds it is in, or one
// guild's categories, text channels and roles with the bot's computed permissions for each use.
// It takes no instance name; a venue of any instance is marked.

// The row kinds, each row's first column and `--kind`'s words.
const (
	ListKindBot      = "bot"
	ListKindGuild    = "guild"
	ListKindCategory = "category"
	ListKindChannel  = "channel"
	ListKindRole     = "role"
)

// ListKinds are the row kinds in the order a listing prints them.
var ListKinds = []string{ListKindBot, ListKindGuild, ListKindCategory, ListKindChannel, ListKindRole}

// A role's use: the guild's @everyone, this bot's own managed role, another integration's
// managed role, or one a person can be given.
const (
	RoleEveryone   = "everyone"
	RoleBot        = "bot"
	RoleManaged    = "managed"
	RoleAssignable = "assignable"
)

// ListBot is the bot row: the bot user and its application; MessageContent is either of the
// application's message-content flags, as `check` reads them.
type ListBot struct {
	Kind            string `json:"kind"`
	ID              string `json:"id"`
	Name            string `json:"name"`
	ApplicationID   string `json:"applicationId"`
	ApplicationName string `json:"applicationName"`
	MessageContent  bool   `json:"messageContent"`
}

// ListGuild is one guild the bot is in.
type ListGuild struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListCategory is one category; Sessions is the bot's permissions there against what a sessions
// category needs (categoryPerms), `perms:ok` or `missing:<names>`.
type ListCategory struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	Sessions string `json:"sessions"`
}

// ListChannel is one guild text channel. Parent is its category's id, nil outside one;
// ParentName is that category's name, nil when the guild has no such category; Project and
// Notice are the bot's permissions against lobbyPerms and noticePerms; Venue is the channel's
// whole topic when VenueMark parses it, else nil.
type ListChannel struct {
	Kind       string  `json:"kind"`
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Parent     *string `json:"parent"`
	ParentName *string `json:"parentName"`
	Position   int     `json:"position"`
	Project    string  `json:"project"`
	Notice     string  `json:"notice"`
	Venue      *string `json:"venue"`
}

// ListRole is one role with its use (RoleEveryone, RoleBot, RoleManaged, RoleAssignable).
type ListRole struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	Use      string `json:"use"`
}

// ListResult is a listing in 05's order: the bot; every guild the bot is in by name, then id,
// or the one guild asked for; and for that guild its categories by position, then id, its text
// channels as the client shows them, and its roles from the highest down, @everyone last.
type ListResult struct {
	Bot        ListBot
	Guilds     []ListGuild
	Categories []ListCategory
	Channels   []ListChannel
	Roles      []ListRole
}

// The refusals `discord list` gives itself; every other failure is returned as it is.
const (
	// CodeUnauthorized: Discord answered 401 on any call.
	CodeUnauthorized = "discord-unauthorized"
	// CodeNoGuild: the guild call found no guild the bot is in (404 with 10004, 403 with 50001).
	CodeNoGuild = "discord-no-guild"
)

// ListError is a refusal of List with one of the codes above.
type ListError struct {
	Code, Message string
}

func (e *ListError) Error() string { return e.Code + ": " + e.Message }

// guildsPage is GET /users/@me/guilds's largest page.
const guildsPage = 200

// List connects with token once and lists what the bot can see: every guild it is in when guild
// is "", else that guild's categories, text channels and roles. The token is checked for its
// shape first and never printed.
func List(ctx context.Context, token, guild string) (ListResult, error) {
	if _, err := CheckToken(token); err != nil {
		return ListResult{}, err
	}
	client := rest.NewClient(token)
	defer client.Close(ctx)
	return list(ctx, rest.New(client), guild)
}

func list(ctx context.Context, r setupREST, guild string) (ListResult, error) {
	var gid snowflake.ID
	if guild != "" {
		var err error
		if gid, err = snowflake.Parse(guild); err != nil {
			return ListResult{}, fmt.Errorf("guild %q is not a Discord id", guild)
		}
	}
	opt := rest.WithCtx(ctx)
	app, err := r.GetBotApplicationInfo(opt)
	if err != nil {
		return ListResult{}, listError("the bot's application", err, false)
	}
	if app.Bot == nil {
		return ListResult{}, fmt.Errorf("the token's application has no bot user")
	}
	res := ListResult{Bot: ListBot{Kind: ListKindBot, ID: app.Bot.ID.String(), Name: app.Bot.Username,
		ApplicationID: app.ID.String(), ApplicationName: app.Name,
		MessageContent: app.Flags.Has(dg.ApplicationFlagGatewayMessageContent) || app.Flags.Has(dg.ApplicationFlagGatewayMessageContentLimited)}}
	if guild == "" {
		res.Guilds, err = listGuilds(r, opt)
		return res, err
	}

	g, err := r.GetGuild(gid, false, opt)
	if err != nil {
		return ListResult{}, listError("guild "+gid.String(), err, true)
	}
	member, err := r.GetMember(gid, app.Bot.ID, opt)
	if err != nil {
		return ListResult{}, listError("the bot in guild "+gid.String(), err, false)
	}
	chans, err := r.GetGuildChannels(gid, opt)
	if err != nil {
		return ListResult{}, listError("the channels of guild "+gid.String(), err, false)
	}
	res.Guilds = []ListGuild{{Kind: ListKindGuild, ID: gid.String(), Name: g.Name}}
	perms := func(c dg.GuildChannel) dg.Permissions {
		return channelPerms(gid, g.Roles, member.RoleIDs, app.Bot.ID, c.PermissionOverwrites())
	}
	res.Categories, res.Channels = listChannels(chans, perms)
	res.Roles = listRoles(gid, app.Bot.ID, g.Roles)
	return res, nil
}

// listChannels is a guild's categories by position, then id, and its text channels (type 0
// alone) as the client shows them: those outside a category first, then by their category's
// position (0 for a parent that is not among the categories), that category's id, their own
// position, then id.
func listChannels(chans []dg.GuildChannel, perms func(dg.GuildChannel) dg.Permissions) ([]ListCategory, []ListChannel) {
	var out []ListCategory
	cats := map[snowflake.ID]ListCategory{}
	for _, c := range chans {
		if c.Type() != dg.ChannelTypeGuildCategory {
			continue
		}
		lc := ListCategory{Kind: ListKindCategory, ID: c.ID().String(), Name: c.Name(), Position: c.Position(),
			Sessions: permsLine(perms(c), categoryPerms)}
		cats[c.ID()] = lc
		out = append(out, lc)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Position < b.Position || a.Position == b.Position && idLess(a.ID, b.ID)
	})

	type keyed struct {
		row    ListChannel
		inCat  bool
		catPos int
		catID  string
	}
	var rows []keyed
	for _, c := range chans {
		tc, ok := c.(dg.GuildTextChannel)
		if !ok || c.Type() != dg.ChannelTypeGuildText {
			continue
		}
		have := perms(c)
		lc := ListChannel{Kind: ListKindChannel, ID: c.ID().String(), Name: c.Name(), Position: c.Position(),
			Project: permsLine(have, lobbyPerms), Notice: permsLine(have, noticePerms)}
		k := keyed{}
		if p := c.ParentID(); p != nil {
			id := p.String()
			lc.Parent, k.inCat, k.catID = &id, true, id
			if cat, ok := cats[*p]; ok {
				name := cat.Name
				lc.ParentName, k.catPos = &name, cat.Position
			}
		}
		if t := tc.Topic(); t != nil {
			if _, _, ok := VenueMark(*t); ok {
				topic := *t
				lc.Venue = &topic
			}
		}
		k.row = lc
		rows = append(rows, k)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch {
		case a.inCat != b.inCat:
			return !a.inCat
		case a.catPos != b.catPos:
			return a.catPos < b.catPos
		case a.catID != b.catID:
			return idLess(a.catID, b.catID)
		case a.row.Position != b.row.Position:
			return a.row.Position < b.row.Position
		}
		return idLess(a.row.ID, b.row.ID)
	})
	var chanRows []ListChannel
	for _, k := range rows {
		chanRows = append(chanRows, k.row)
	}
	return out, chanRows
}

// listRoles is a guild's roles with their uses, from the highest position down, roles of one
// position by id ascending, @everyone last.
func listRoles(gid, bot snowflake.ID, roles []dg.Role) []ListRole {
	var out []ListRole
	for _, role := range roles {
		use := RoleAssignable
		switch {
		case role.ID == gid:
			use = RoleEveryone
		case role.Managed && role.Tags != nil && role.Tags.BotID != nil && *role.Tags.BotID == bot:
			use = RoleBot
		case role.Managed:
			use = RoleManaged
		}
		out = append(out, ListRole{Kind: ListKindRole, ID: role.ID.String(), Name: role.Name, Position: role.Position, Use: use})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Use == RoleEveryone) != (b.Use == RoleEveryone) {
			return b.Use == RoleEveryone
		}
		return a.Position > b.Position || a.Position == b.Position && idLess(a.ID, b.ID)
	})
	return out
}

// listGuilds reads GET /users/@me/guilds in pages of guildsPage until a short page, each next
// page after the highest id seen so far, with an empty bearer so the bot's own token is sent,
// and sorts the guilds by name, then id. Setup's Guilds asks one page; the paging is List's.
func listGuilds(r setupREST, opt rest.RequestOpt) ([]ListGuild, error) {
	var out []ListGuild
	var after snowflake.ID
	for {
		prev := after
		page, err := r.GetCurrentUserGuilds("", 0, after, guildsPage, false, opt)
		if err != nil {
			return nil, listError("the bot's guilds", err, false)
		}
		for _, g := range page {
			// An id at or below the last `after` was listed already (a server that ignored it).
			if g.ID <= prev {
				continue
			}
			out = append(out, ListGuild{Kind: ListKindGuild, ID: g.ID.String(), Name: g.Name})
			if g.ID > after {
				after = g.ID
			}
		}
		// A short page ends the listing; so does a full one that brought no new id, which
		// asked again would come back the same.
		if len(page) < guildsPage || after == prev {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || out[i].Name == out[j].Name && idLess(out[i].ID, out[j].ID)
	})
	return out, nil
}

// idLess orders two Discord ids as numbers.
func idLess(a, b string) bool {
	x, errA := strconv.ParseUint(a, 10, 64)
	y, errB := strconv.ParseUint(b, 10, 64)
	if errA != nil || errB != nil {
		return a < b
	}
	return x < y
}

// listError is a REST failure as List returns it: Discord's 401 is CodeUnauthorized from any
// call; on the guild's own call, 404 with 10004 or 403 with 50001 is CodeNoGuild; anything else
// is wrapped with what was being read.
func listError(what string, err error, guildCall bool) error {
	var re *rest.Error
	if errors.As(err, &re) {
		status := 0
		if re.Response != nil {
			status = re.Response.StatusCode
		}
		switch {
		case status == http.StatusUnauthorized:
			return &ListError{CodeUnauthorized, "Discord answered 401 for the bot token: it was reset since it was stored, or it is not a bot's"}
		case guildCall && (status == http.StatusNotFound && re.Code == rest.JSONErrorCodeUnknownGuild ||
			status == http.StatusForbidden && re.Code == rest.JSONErrorCodeMissingAccess):
			return &ListError{CodeNoGuild, strings.TrimPrefix(what, "guild ") + ": the bot is not in that guild, or it does not exist"}
		}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// VenueMark parses a channel topic as the mark every venue is created with,
// `<instanceName>:<session id>` (the gateway's venueTopic): split at the first colon, the
// instance name by config's rule and the session id by the session's rule. Any instance's mark
// parses; the sweep keeps its own cut on this instance's name.
func VenueMark(topic string) (instance, sessionID string, ok bool) {
	instance, sessionID, found := strings.Cut(topic, ":")
	if !found || !config.ValidInstanceName(instance) || !session.ValidSessionID(sessionID) {
		return "", "", false
	}
	return instance, sessionID, true
}

// permLabels are Discord's own labels for permNames, as its channel and role settings show them.
var permLabels = map[string]string{
	"view":            "View Channels",
	"send":            "Send Messages",
	"embed":           "Embed Links",
	"attach":          "Attach Files",
	"add-reactions":   "Add Reactions",
	"read-history":    "Read Message History",
	"manage-messages": "Manage Messages",
	"pin":             "Pin Messages",
	"manage-channels": "Manage Channels",
}

// PermissionLabel is Discord's label for one of the permission names `discord check` and `discord
// list` print (`view`, `send`, ...), for 04's texts; "" for a name that is not one of them.
func PermissionLabel(name string) string { return permLabels[name] }
