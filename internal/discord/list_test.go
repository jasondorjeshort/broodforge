// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	dg "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

// listRest is fakeRest with what `discord list` reads made configurable: the guild pages, the
// bot's roles, and an error for the application, the guild, the member or the channels call.
type listRest struct {
	*fakeRest
	pages       [][]dg.OAuth2Guild
	memberRoles []snowflake.ID
	appErr      error
	guildErr    error
	memberErr   error
	channelsErr error
}

func (f *listRest) GetBotApplicationInfo(...rest.RequestOpt) (*dg.Application, error) {
	f.record("GetBotApplicationInfo", "")
	if f.appErr != nil {
		return nil, f.appErr
	}
	return &dg.Application{ID: sf(testApp), Name: "Forge App", Bot: &dg.User{ID: sf(testBot), Username: "forge-bot"},
		Flags: dg.ApplicationFlagGatewayMessageContentLimited}, nil
}

func (f *listRest) GetCurrentUserGuilds(bearer string, _, after snowflake.ID, limit int, _ bool, _ ...rest.RequestOpt) ([]dg.OAuth2Guild, error) {
	f.record("GetCurrentUserGuilds", "", bearer, after.String(), strconv.Itoa(limit))
	n := 0
	f.mu.Lock()
	for _, c := range f.calls {
		if c.name == "GetCurrentUserGuilds" {
			n++
		}
	}
	f.mu.Unlock()
	if n > len(f.pages) {
		return nil, nil
	}
	return f.pages[n-1], nil
}

func (f *listRest) GetGuild(g snowflake.ID, _ bool, _ ...rest.RequestOpt) (*dg.RestGuild, error) {
	f.record("GetGuild", "", g.String())
	if f.guildErr != nil {
		return nil, f.guildErr
	}
	return &dg.RestGuild{Guild: dg.Guild{ID: g, Name: "Test"}, Roles: f.roles}, nil
}

func (f *listRest) GetMember(g, u snowflake.ID, _ ...rest.RequestOpt) (*dg.Member, error) {
	f.record("GetMember", "", g.String(), u.String())
	if f.memberErr != nil {
		return nil, f.memberErr
	}
	return &dg.Member{User: dg.User{ID: u}, RoleIDs: f.memberRoles}, nil
}

func (f *listRest) GetGuildChannels(g snowflake.ID, _ ...rest.RequestOpt) ([]dg.GuildChannel, error) {
	f.record("GetGuildChannels", "", g.String())
	if f.channelsErr != nil {
		return nil, f.channelsErr
	}
	return f.channels, nil
}

// guildChannel is a guild channel of any type from its JSON fields after the id.
func guildChannel(t *testing.T, id string, typ int, fields string) dg.GuildChannel {
	t.Helper()
	raw := `{"id":"` + id + `","type":` + strconv.Itoa(typ) + `,"guild_id":"` + testGuild + `"` + fields + `}`
	var c dg.UnmarshalChannel
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return c.Channel.(dg.GuildChannel)
}

func restError(status int, code rest.JSONErrorCode) error {
	return &rest.Error{Response: &http.Response{StatusCode: status, Status: strconv.Itoa(status)}, Code: code, Message: "from Discord"}
}

// TestListGuilds: a page of 200 guilds and a short one, sorted by name, then id, the second page
// asked after the highest id of the first with an empty bearer; a bot in no guild has its row
// alone.
func TestListGuilds(t *testing.T) {
	ctx := context.Background()
	var first []dg.OAuth2Guild
	for i := range guildsPage {
		first = append(first, dg.OAuth2Guild{ID: snowflake.ID(10000 + i), Name: fmt.Sprintf("g%03d", guildsPage-i)})
	}
	// Ids not ascending in the page: the highest first, so the next page's `after` is the
	// highest id seen, not the last one.
	first[0], first[guildsPage-1] = first[guildsPage-1], first[0]
	r := &listRest{fakeRest: &fakeRest{}, pages: [][]dg.OAuth2Guild{first, {{ID: 20000, Name: "g001"}}}}
	res, err := list(ctx, r, "")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(res.Bot); string(b) != `{"kind":"bot","id":"5000","name":"forge-bot","applicationId":"4000","applicationName":"Forge App","messageContent":true}` {
		t.Errorf("bot row %s", b)
	}
	if len(res.Guilds) != guildsPage+1 || res.Guilds[0] != (ListGuild{ListKindGuild, "10199", "g001"}) ||
		res.Guilds[1] != (ListGuild{ListKindGuild, "20000", "g001"}) || res.Guilds[guildsPage].Name != "g200" {
		t.Errorf("guilds: %d, first %+v %+v, last %+v", len(res.Guilds), res.Guilds[0], res.Guilds[1], res.Guilds[len(res.Guilds)-1])
	}
	if res.Categories != nil || res.Channels != nil || res.Roles != nil {
		t.Errorf("a guild listing holds a guild's rows: %+v", res)
	}
	var pages []string
	for _, c := range r.calls {
		if c.name == "GetCurrentUserGuilds" {
			pages = append(pages, strings.Join(c.args, " "))
		}
	}
	if strings.Join(pages, "|") != " 0 200| 10199 200" {
		t.Errorf("guild pages %q", pages)
	}
	if _, ok := r.find("GetGuild", nil); ok {
		t.Error("the guilds listing read a guild")
	}

	// A full last page asks once more and stops at the empty one.
	r = &listRest{fakeRest: &fakeRest{}, pages: [][]dg.OAuth2Guild{first}}
	if res, err = list(ctx, r, ""); err != nil || len(res.Guilds) != guildsPage {
		t.Errorf("one full page: %d %v", len(res.Guilds), err)
	}
	if n := strings.Count(r.dump(), "GetCurrentUserGuilds"); n != 2 {
		t.Errorf("one full page: %d guild calls", n)
	}

	// A bot in no guild: its row alone.
	res, err = list(ctx, &listRest{fakeRest: &fakeRest{}}, "")
	if err != nil || res.Guilds != nil || res.Bot.ID != testBot {
		t.Errorf("no guild: %+v %v", res, err)
	}
}

// repeatRest answers every guild page with the same full page, as a server that ignores
// `after` would.
type repeatRest struct {
	*listRest
	page []dg.OAuth2Guild
}

func (f *repeatRest) GetCurrentUserGuilds(string, snowflake.ID, snowflake.ID, int, bool, ...rest.RequestOpt) ([]dg.OAuth2Guild, error) {
	return f.page, nil
}

// TestListGuildsRepeatedPage: a full page that brings no id above the last `after` ends the
// paging instead of asking the same page again until the deadline.
func TestListGuildsRepeatedPage(t *testing.T) {
	var page []dg.OAuth2Guild
	for i := range guildsPage {
		page = append(page, dg.OAuth2Guild{ID: snowflake.ID(10000 + i), Name: "g"})
	}
	r := &repeatRest{listRest: &listRest{fakeRest: &fakeRest{}}, page: page}
	done := make(chan int, 1)
	go func() {
		res, err := list(context.Background(), r, "")
		if err != nil {
			t.Error(err)
		}
		done <- len(res.Guilds)
	}()
	select {
	case n := <-done:
		if n != guildsPage {
			t.Errorf("%d guilds listed, want %d (each once)", n, guildsPage)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the guild paging asked the same full page again and again")
	}
}

// TestListGuild is 05's Reproduce list for one guild: a channel outside any category, a category
// with two channels (one denied view by an overwrite), a channel carrying a venue mark, a voice
// and an announcement channel, a channel whose parent is unknown; @everyone, the bot's managed
// role, another managed role and assignable ones, two at one position.
func TestListGuild(t *testing.T) {
	botRole, otherBot := sf(testBot), sf("7777")
	everyone := dg.PermissionViewChannel | dg.PermissionSendMessages | dg.PermissionReadMessageHistory
	r := &listRest{fakeRest: &fakeRest{
		roles: []dg.Role{
			{ID: sf(testGuild), Name: "@everyone", Position: 0, Permissions: everyone},
			{ID: 32, Name: "OtherBot", Position: 3, Managed: true, Tags: &dg.RoleTag{BotID: &otherBot}},
			{ID: 31, Name: "Forge", Position: 5, Managed: true, Tags: &dg.RoleTag{BotID: &botRole}, Permissions: categoryPerms},
			{ID: 34, Name: "helpers", Position: 4}, // the same position as 33: by id
			{ID: 33, Name: "trusted", Position: 4},
		},
		channels: []dg.GuildChannel{
			// A parent the listing has no category for: its id kept, no name, sorted as position 0.
			guildChannel(t, "204", 0, `,"name":"orphan","position":0,"parent_id":"999"`),
			guildChannel(t, "201", 0, `,"name":"s0001-ada","position":1,"parent_id":"900","topic":"pc:s000a"`),
			guildChannel(t, "900", 4, `,"name":"sessions","position":2`),
			guildChannel(t, "202", 0, `,"name":"hidden","position":0,"parent_id":"900","permission_overwrites":[{"id":"31","type":0,"allow":"0","deny":"1024"}]`),
			guildChannel(t, "300", 2, `,"name":"voice","position":0,"parent_id":"900"`),
			guildChannel(t, "301", 5, `,"name":"news","position":3`),
			guildChannel(t, "203", 0, `,"name":"general","position":0,"parent_id":"901","topic":"just a topic"`),
			guildChannel(t, "901", 4, `,"name":"other","position":1,"permission_overwrites":[{"id":"31","type":0,"allow":"0","deny":"16"}]`),
			guildChannel(t, testLobby, 0, `,"name":"lobby","position":0`),
		}},
		memberRoles: []snowflake.ID{31}}
	res, err := list(context.Background(), r, testGuild)
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{js(json.Marshal(res.Guilds)), js(json.Marshal(res.Categories)), js(json.Marshal(res.Channels)), js(json.Marshal(res.Roles))}
	want := []string{
		`[{"kind":"guild","id":"3000","name":"Test"}]`,
		`[{"kind":"category","id":"901","name":"other","position":1,"sessions":"missing:manage-channels"},` +
			`{"kind":"category","id":"900","name":"sessions","position":2,"sessions":"perms:ok"}]`,
		`[{"kind":"channel","id":"100","name":"lobby","parent":null,"parentName":null,"position":0,"project":"perms:ok","notice":"perms:ok","venue":null},` +
			`{"kind":"channel","id":"204","name":"orphan","parent":"999","parentName":null,"position":0,"project":"perms:ok","notice":"perms:ok","venue":null},` +
			`{"kind":"channel","id":"203","name":"general","parent":"901","parentName":"other","position":0,"project":"perms:ok","notice":"perms:ok","venue":null},` +
			`{"kind":"channel","id":"202","name":"hidden","parent":"900","parentName":"sessions","position":0,"project":"missing:view","notice":"missing:view","venue":null},` +
			`{"kind":"channel","id":"201","name":"s0001-ada","parent":"900","parentName":"sessions","position":1,"project":"perms:ok","notice":"perms:ok","venue":"pc:s000a"}]`,
		`[{"kind":"role","id":"31","name":"Forge","position":5,"use":"bot"},{"kind":"role","id":"33","name":"trusted","position":4,"use":"assignable"},` +
			`{"kind":"role","id":"34","name":"helpers","position":4,"use":"assignable"},` +
			`{"kind":"role","id":"32","name":"OtherBot","position":3,"use":"managed"},{"kind":"role","id":"3000","name":"@everyone","position":0,"use":"everyone"}]`,
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("row %d\n got %s\nwant %s", i, lines[i], want[i])
		}
	}
	if _, ok := r.find("GetCurrentUserGuilds", nil); ok {
		t.Error("a guild's listing read the guild list")
	}
	if c, ok := r.find("GetMember", nil); !ok || strings.Join(c.args, " ") != testGuild+" "+testBot {
		t.Errorf("the bot's member: %+v", c)
	}
	// Read-only: the calls are the four reads and nothing else.
	for _, c := range r.calls {
		switch c.name {
		case "GetBotApplicationInfo", "GetGuild", "GetMember", "GetGuildChannels":
		default:
			t.Errorf("a call that is not a read of the listing: %s", c.name)
		}
	}
}

// TestListRefusals: a 401 from any call is discord-unauthorized; the guild call's 404 with 10004
// or 403 with 50001 is discord-no-guild; the same answers to the member or the channels call,
// and any other failure, are not a ListError (start-discord at the command).
func TestListRefusals(t *testing.T) {
	ctx := context.Background()
	var le *ListError
	for name, r := range map[string]*listRest{
		"application": {fakeRest: &fakeRest{}, appErr: restError(401, 0)},
		"guild":       {fakeRest: &fakeRest{}, guildErr: restError(401, 0)},
		"channels":    {fakeRest: &fakeRest{}, channelsErr: restError(401, 0)},
	} {
		if _, err := list(ctx, r, "42"); !errors.As(err, &le) || le.Code != CodeUnauthorized ||
			le.Message != "Discord answered 401 for the bot token: it was reset since it was stored, or it is not a bot's" {
			t.Errorf("401 on %s: %v", name, err)
		}
	}
	for _, e := range []error{restError(404, rest.JSONErrorCodeUnknownGuild), restError(403, rest.JSONErrorCodeMissingAccess)} {
		if _, err := list(ctx, &listRest{fakeRest: &fakeRest{}, guildErr: e}, "42"); !errors.As(err, &le) || le.Code != CodeNoGuild ||
			le.Message != "42: the bot is not in that guild, or it does not exist" {
			t.Errorf("%v: %v", e, err)
		}
		for name, r := range map[string]*listRest{
			"member":   {fakeRest: &fakeRest{}, memberErr: e},
			"channels": {fakeRest: &fakeRest{}, channelsErr: e},
		} {
			if _, err := list(ctx, r, "42"); err == nil || errors.As(err, &le) {
				t.Errorf("%v on %s: %v", e, name, err)
			}
		}
	}
	for _, r := range []*listRest{
		{fakeRest: &fakeRest{}, guildErr: restError(500, 0)},
		{fakeRest: &fakeRest{}, guildErr: restError(404, rest.JSONErrorCodeUnknownChannel)},
	} {
		if _, err := list(ctx, r, "42"); err == nil || errors.As(err, &le) {
			t.Errorf("%v: %v", r.guildErr, err)
		}
	}
	if _, err := list(ctx, &listRest{fakeRest: &fakeRest{}}, "nope"); err == nil {
		t.Error("a guild that is not an id passed")
	}
	if _, err := List(ctx, "placeholder", ""); err == nil || strings.Contains(err.Error(), "placeholder") {
		t.Errorf("a malformed token: %v", err)
	}
}

// TestVenueMark: the topic the gateway writes parses, so does another instance's; a plain topic
// and one with a bad session id do not.
func TestVenueMark(t *testing.T) {
	g := &Gateway{cfg: GatewayConfig{Instance: "scratch-0123456789ab"}}
	if inst, sess, ok := VenueMark(g.venueTopic("s000a")); !ok || inst != "scratch-0123456789ab" || sess != "s000a" {
		t.Errorf("the gateway's topic: %q %q %v", inst, sess, ok)
	}
	if inst, sess, ok := VenueMark("pc:s0001"); !ok || inst != "pc" || sess != "s0001" {
		t.Errorf("another instance's: %q %q %v", inst, sess, ok)
	}
	for _, topic := range []string{"", "just a topic", "pc:s00", "pc:S0001", "pc:s0001:x", ":s0001", "p c:s0001"} {
		if _, _, ok := VenueMark(topic); ok {
			t.Errorf("%q parsed", topic)
		}
	}
}

// TestListPermissionLabel: every name `check` prints has Discord's label; another name none.
func TestListPermissionLabel(t *testing.T) {
	for _, p := range permNames {
		if PermissionLabel(p.name) == "" {
			t.Errorf("no label for %s", p.name)
		}
	}
	if PermissionLabel("view") != "View Channels" || PermissionLabel("nope") != "" {
		t.Error("labels")
	}
}
