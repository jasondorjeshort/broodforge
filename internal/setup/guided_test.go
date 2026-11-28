// SPDX-License-Identifier: GPL-3.0-or-later

package setup_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jasondorjeshort/broodforge/internal/config"
	"github.com/jasondorjeshort/broodforge/internal/credentials"
	"github.com/jasondorjeshort/broodforge/internal/discord"
	"github.com/jasondorjeshort/broodforge/internal/setup"
)

// The second half of P45 (08-implementation-plan-setup-guided.md): the guided run
// (decisions/0027-setup-guided.md, The guided run; The picks) driven by --guided with its answers
// on a pipe, its texts asserted by 04's constants, its records equal to a --yes run's with the
// picks' flags; the picks' flags alone; a ~ expanded; a root in a git working tree refused.

// sendMessages is Discord's Send Messages bit, which a channel's @everyone overwrite denies.
const sendMessages = 1 << 11

// answers is a guided run's stdin: one line per Read, so the run's buffered reader takes no line
// before it asks for it, and before[i] runs as line i is handed over, the owner's hand in the
// server while setup waits at a question.
type answers struct {
	lines  []string
	before map[int]func()
	i      int
}

func (a *answers) Read(p []byte) (int, error) {
	if a.i >= len(a.lines) {
		return 0, io.EOF
	}
	if f := a.before[a.i]; f != nil {
		f()
	}
	n := copy(p, a.lines[a.i]+"\n")
	a.i++
	return n, nil
}

// runGuided runs setup with --guided (no --yes, stdin no terminal) and returns stdout, stderr,
// the refusal code and the error.
func (f *fixture) runGuided(stdin io.Reader, mod ...func(*setup.Options)) (string, string, string, error) {
	f.t.Helper()
	var out, errOut syncBuffer
	env := f.env(stdin, &out)
	env.Stderr = &errOut
	o := f.opts(append([]func(*setup.Options){func(o *setup.Options) { o.Yes, o.Guided = false, true }}, mod...)...)
	err := setup.Run(context.Background(), o, env)
	return out.String(), errOut.String(), code(err), err
}

// pickWorld is an application with names whose bot is in no server; it joins, on the poll after
// the invite, a server that has channels (a category with #general, #news whose @everyone
// overwrite denies Send Messages, a session's own channel; a second category; a voice channel)
// and the roles @everyone, the bot's own and Members. The bot has no Manage Roles.
func pickWorld() discord.FakeScript {
	g := discord.FakeGuild{ID: guildID, Name: "Test", OwnerID: owner,
		Roles: []discord.FakeRole{{ID: guildID, Name: "@everyone"},
			{ID: botRole, Name: "Broodforge", Position: 2, Permissions: discord.PermissionBits, Bot: true},
			{ID: "704", Name: "Members", Position: 1}},
		BotRoles: []string{botRole},
		Channels: []discord.FakeChannel{{ID: "700", Name: "Text Channels", Category: true}, {ID: "701", Name: "general", Parent: "700"},
			{ID: "702", Name: "news", Parent: "700", Deny: sendMessages}, {ID: "706", Name: "s0001", Parent: "700", Topic: "main:s0001"},
			{ID: "703", Name: "Archive", Category: true}, {ID: "705", Name: "Lounge", Voice: true}}}
	return discord.FakeScript{Token: tokA, Application: discord.FakeApp{ID: app, BotID: bot, OwnerID: owner, Name: "Forge", BotName: "Forgebot"},
		Invite: &g, JoinAfter: 1}
}

// fixed is pickWorld after the owner allowed the bot in #news.
func fixed(s *discord.FakeScript) {
	for _, g := range []*discord.FakeGuild{s.Invite} {
		if g == nil {
			continue
		}
		for i := range g.Channels {
			g.Channels[i].Deny = 0
		}
	}
	for gi := range s.Guilds {
		for i := range s.Guilds[gi].Channels {
			s.Guilds[gi].Channels[i].Deny = 0
		}
	}
}

// normal is a run's stdout with what differs between two fixtures replaced: the directory, the
// instance name, the key and the credential ids.
func normal(f *fixture, out string) string {
	out = strings.ReplaceAll(out, f.dir, "DIR")
	out = strings.ReplaceAll(out, filepath.ToSlash(f.dir), "DIR")
	out = strings.ReplaceAll(out, f.instance, "INST")
	out = regexp.MustCompile(`ok  key  [0-9a-f]{64}  `).ReplaceAllString(out, "ok  key  KEY  ")
	return regexp.MustCompile(`cred-[a-z0-9]+`).ReplaceAllString(out, "cred-X")
}

func has(t *testing.T, where, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q", where, w)
		}
	}
}

// TestGuided: a guided run on an empty root with scripted answers: Enter for the practice
// repository; the S2 walk; a malformed, a refused and an accepted token, stored once; no guild,
// then one on the poll; a guild with channels, no, a channel the bot cannot use, r after the
// owner changes its permissions, the four picks written; no at the role question, the pick,
// S5.hold. Its texts are 04's; its records equal a --yes run's with the picks' flags; no secret
// is on stderr past its print or in a file under the root; the rerun prints records alone and
// changes no file.
func TestGuided(t *testing.T) {
	isolateGit(t)
	f := withFake(newFixture(t), pickWorld())
	f.repo = ""
	in := &answers{lines: []string{
		"",          // 0: the repository, Enter: the practice repository
		"",          // 1: the key's pause
		"maybe",     // 2: S2.ask, not an answer: S0.yesno and the question again
		"n",         // 3: S2.ask, no
		"",          // 4: S2.create's Enter
		"not-token", // 5: S3.shape
		tokB,        // 6: S3.refused
		tokA,        // 7: accepted
		"n",         // 8: the role question: no
		"n",         // 9: the channels question: no, so the picks
		"2",         // 10: #news, which the bot cannot use: S5.perms, the list again
		"r",         // 11: read again after the owner's fix
		"2",         // 12: #news, the project channel
		"9",         // 13: no such entry: S0.number with r
		"2",         // 14: #news again, the project channel already: refused, the list again
		"1",         // 15: #general, the notice channel
		"1",         // 16: Text Channels, the sessions category
		"1",         // 17: the same for the ended sessions: refused, the list again
		"2",         // 18: Archive
		"1",         // 19: Members
	}}
	in.before = map[int]func(){11: func() {
		if err := f.fake.Edit(fixed); err != nil {
			t.Error(err)
		}
	}}
	out, stderr, c, err := f.runGuided(in)
	if c != "" {
		t.Fatalf("guided run refused %s (%v):\nstdout:\n%s\nstderr:\n%s", c, err, out, stderr)
	}
	if in.i != len(in.lines) {
		t.Errorf("the run read %d of %d answers:\n%s", in.i, len(in.lines), stderr)
	}
	T := setup.Texts
	w := setup.Wrap
	has(t, "stderr", stderr,
		T["S0.intro"], "\nStep 2 of 12. The repository\n", T["S1.repo"], "Repository [practice]: ",
		"\nStep 3 of 12. The key\n", T["S1.key"],
		"\nStep 5 of 12. The Discord application and its bot token\n", T["S2.ask"], T["S2.question"], T["S0.yesno"], T["S2.create"],
		T["S3.about"]+T["S3.where"], T["S3.again"], w(T["S3.shape"]), w(T["S3.refused"]),
		w(fmt.Sprintf(T["S3.ok"], "Forgebot", "Forge")),
		"\nStep 6 of 12. The server\n", T["5d"], fmt.Sprintf(T["S4.none"], "Forgebot"), w(T["S4.none-perms"]),
		"\nStep 7 of 12. The channels\n", T["S5.what"], T["S5.picks"], T["S5.lobby"], T["S5.notice"], T["S5.sessions"], T["S5.ended"],
		fmt.Sprintf(T["S5.head-channels"], "Test"), "  1. #general (in Text Channels)\n",
		"  2. #news (in Text Channels)  "+fmt.Sprintf(T["S5.cannot"], "Send Messages")+"\n",
		w(fmt.Sprintf(T["S5.perms"], "#news", "Send Messages", "Broodforge", "Send Messages")),
		fmt.Sprintf(T["S0.number-r"], 2), w(T["S5.notice-same"]), w(T["S5.ended-same"]),
		"  1. Text Channels\n  2. Archive\n", "  r. Read the list again\n",
		"\nStep 8 of 12. The role\n", fmt.Sprintf(T["S5.head-roles"], "Test"), "  1. Members\n", w(T["S5.hold"]),
		"\nStep 9 of 12. The token for pushes, and the repository\n", w(fmt.Sprintf(T["S1.repo-ok-p"], f.root+"/projects/practice.git")),
		"\nStep 10 of 12. Check\n", T["S8.ok"])
	for _, not := range []string{"#s0001", "Lounge", "@everyone", "  2. Broodforge"} {
		if strings.Contains(stderr, not) {
			t.Errorf("stderr lists %q", not)
		}
	}
	// The engine step (P46) writes the engine on PATH: its title, S6.what, S6.found, S6.version
	// and S6.login, the title once and no S6.missing.
	has(t, "stderr", stderr, "\nStep 4 of 12. The engine\n", T["S6.what"], w(fmt.Sprintf(T["S6.found"], "2.1.296", f.engine)),
		w(fmt.Sprintf(T["S6.version"], "2.1.296", setup.HostCommand(f.root))), w(T["S6.login"]))
	if strings.Count(stderr, "Step 4 of") != 1 || strings.Contains(stderr, "Claude Code was not found") {
		t.Errorf("the engine step's texts:\n%s", stderr)
	}
	if strings.Count(stderr, T["S0.intro"]) != 1 || !strings.HasPrefix(stderr, T["S0.intro"]) {
		t.Errorf("the intro is not printed once, first")
	}
	want := "ok  channels  Sessions 700, #practice 702, #practice-notices 701, Ended sessions 703\n"
	has(t, "stdout", out, want, "ok  role  Members  704; discord.mode live\n", "skip  git-credential  practice\n",
		"fix  guild  Open this link, pick the server, Authorize: https://discord.com/oauth2/authorize?client_id=4000&scope=bot+applications.commands&permissions=2251799813811280\n")
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !regexp.MustCompile(`^(ok|skip|fix)  `).MatchString(l) {
			t.Errorf("stdout holds %q, not a record", l)
		}
	}
	if n, err := credentials.Entries(credentials.StorePath(f.root)); err != nil || n != 1 {
		t.Errorf("store entries %d (%v), want 1: the token stored once", n, err)
	}
	if calls(f, "Create") != 0 || calls(f, "AddMemberRole") != 0 {
		t.Errorf("the picks wrote to Discord: %v", f.fake.Script().Calls)
	}
	key := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "ok  key  ") {
			key = strings.Fields(l)[2]
		}
	}
	for _, sec := range []string{tokA, tokB, "not-token", key} {
		if sec == "" || strings.Contains(stderr, sec) {
			t.Errorf("stderr holds a secret %q", sec)
		}
	}
	noSecret(t, f.root, tokA, tokB, key)
	cfg, err := config.Load(f.root, config.AnyCredential)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if p := cfg.Projects[0]; p.Venue.Category != "700" || p.Venue.EndedCategory != "703" || p.Channels["702"].Reach != config.ReachCode ||
		cfg.Instance.Discord.NoticeChannelID != "701" || strings.Join(cfg.Instance.RoleGroups["trusted"], ",") != "704" {
		t.Errorf("the picks written: %+v %+v %v", p, cfg.Instance.Discord, cfg.Instance.RoleGroups)
	}

	// The same run with --yes and the picks' flags, in the world after the owner's fix, prints
	// the same records.
	g := withFake(newFixture(t), pickWorld())
	g.repo = ""
	g.edit(fixed)
	yesOut, c := g.run(tokA+"\n", func(o *setup.Options) {
		o.CreateRole, o.Channels = "no", "no"
		o.ProjectChannel, o.NoticeChannel, o.Category, o.EndedCategory, o.RoleID = "702", "701", "700", "703", "704"
	})
	if c != "" {
		t.Fatalf("--yes with the flags refused %s:\n%s", c, yesOut)
	}
	if normal(f, out) != normal(g, yesOut) {
		t.Errorf("the records differ:\nguided:\n%s\n--yes:\n%s", normal(f, out), normal(g, yesOut))
	}

	// The rerun: records alone, every Discord step skip, no file changed.
	before := snapshot(t, f.root)
	out, stderr, c, _ = f.runGuided(&answers{})
	if c != "" || stderr != "" {
		t.Fatalf("rerun: code %q, stderr:\n%s\nstdout:\n%s", c, stderr, out)
	}
	for _, st := range []string{"root", "config", "key", "token", "application", "guild", "channels", "role", "project"} {
		if !strings.Contains(out, "skip  "+st+"  ") {
			t.Errorf("rerun: %s is not skip:\n%s", st, out)
		}
	}
	if snapshot(t, f.root) != before {
		t.Error("the rerun changed a file")
	}
}

// TestGuidedEnds: the end of stdin at a question is needs-input-<step> and no S0.failed; a
// refusal no text covers is followed by S0.failed naming the step and the log; a stopped run is
// stopped with S0.stopped; Discord not answering for a pasted token is S3.offline, held and
// stored once accepted.
func TestGuidedEnds(t *testing.T) {
	isolateGit(t)
	f := withFake(newFixture(t), fresh())
	f.repo = ""
	_, stderr, c, err := f.runGuided(&answers{})
	if c != "needs-input-repo" || setup.AfterError(err) != "" {
		t.Errorf("an empty stdin: code %q, after %q\n%s", c, setup.AfterError(err), stderr)
	}
	if n, err := credentials.Entries(credentials.StorePath(f.root)); err != nil || n != 0 {
		t.Errorf("the refused run left %d store entries (%v)", n, err)
	}

	// Discord does not answer, then does: S3.offline, Enter, stored once.
	f.edit(func(s *discord.FakeScript) { s.Fail = map[string][]int{"GetBotApplicationInfo": {502}} })
	in := &answers{lines: []string{"", "", "y", tokA, "", "n"}}
	out, stderr, c, err := f.runGuided(in, func(o *setup.Options) { o.Wait = 0 })
	if !strings.Contains(stderr, setup.Wrap(fmt.Sprintf(setup.Texts["S3.offline"], "Discord answered 502: Bad Gateway"))) {
		t.Errorf("no S3.offline:\n%s", stderr)
	}
	if !strings.Contains(out, "ok  token  cred-") || strings.Contains(out, "fix  token") {
		t.Errorf("token records:\n%s", out)
	}
	if n, _ := credentials.Entries(credentials.StorePath(f.root)); n != 1 {
		t.Errorf("store entries %d, want 1", n)
	}
	// The run goes on to the role pick, where stdin ends: needs-input-role, no S0.failed.
	if c != "needs-input-role" || setup.AfterError(err) != "" {
		t.Errorf("after S3.offline: code %q, after %q", c, setup.AfterError(err))
	}

	// A refusal no text covers: S0.failed after the error line.
	f.setKey("instance.json", `"9999"`, "discord", "noticeChannelId")
	_, _, c, err = f.runGuided(&answers{})
	after := setup.AfterError(err)
	if c != "mismatch-channels" || !strings.HasPrefix(after, "Step 7 failed: config has channel 9999") ||
		!strings.Contains(strings.ReplaceAll(after, "\n", " "), "the log is "+f.root+"/data/setup.log.") {
		t.Errorf("code %q, after %q", c, after)
	}

	// Ctrl-C at a question: stopped, S0.stopped, logged.
	g := withFake(newFixture(t), fresh())
	g.repo = ""
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var errOut syncBuffer
	env := g.env(r, io.Discard)
	env.Stderr = &errOut
	done := make(chan error, 1)
	go func() {
		done <- setup.Run(ctx, g.opts(func(o *setup.Options) { o.Yes, o.Guided = false, true }), env)
	}()
	for i := 0; i < 500 && !strings.Contains(errOut.String(), "Repository [practice]: "); i++ {
		sleepBriefly()
	}
	cancel()
	err = <-done
	if code(err) != setup.CodeStopped || setup.AfterError(err) != setup.Texts["S0.stopped"] {
		t.Errorf("Ctrl-C: code %q, after %q", code(err), setup.AfterError(err))
	}
	if b, err := os.ReadFile(filepath.Join(g.root, "data", "setup.log")); err != nil ||
		!strings.HasSuffix(timeRE.ReplaceAllString(lastLine(string(b)), ""), "error  stopped  Ctrl-C at the config step") {
		t.Errorf("the stop is not the log's last line: %v\n%s", err, b)
	}
}

// TestPickFlags: --yes --channels no with two of the picks' flags takes them and waits for the
// other two by name; a flag naming a voice channel, or a channel the bot cannot use, is
// refused-channels; --role-id naming the bot's own role is refused-role.
func TestPickFlags(t *testing.T) {
	isolateGit(t)
	world := func() discord.FakeScript {
		s := pickWorld()
		s.Guilds, s.Invite = []discord.FakeGuild{*s.Invite}, nil
		return s
	}
	f := withFake(newFixture(t), world())
	out, c := f.run(tokA+"\n", func(o *setup.Options) { o.Channels, o.NoticeChannel, o.Category = "no", "701", "700" })
	want := "fix  channels  create the text channel #demo and the category Ended sessions, or pass their flags; setup is waiting\n"
	if c != "timeout-channels" || !strings.Contains(out, want) {
		t.Errorf("two flags: code %q:\n%s", c, out)
	}
	for _, tc := range []struct{ flag, id, want string }{
		{"project", "705", "fix  channels  --project-channel 705 is not a text channel of Test\n"},
		{"project", "702", "fix  channels  #news: the bot has no Send Messages there\n"},
		{"category", "701", "fix  channels  --category 701 is not a category of Test\n"},
		{"project", "706", "fix  channels  --project-channel 706 is not a text channel of Test\n"},
	} {
		g := withFake(newFixture(t), world())
		out, c := g.run(tokA+"\n", func(o *setup.Options) {
			o.Channels = "no"
			if tc.flag == "project" {
				o.ProjectChannel = tc.id
			} else {
				o.Category = tc.id
			}
		})
		if c != "refused-channels" || !strings.Contains(out, tc.want) {
			t.Errorf("--%s %s: code %q:\n%s", tc.flag, tc.id, c, out)
		}
	}
	g := withFake(newFixture(t), world())
	g.edit(fixed)
	out, c = g.run(tokA+"\n", func(o *setup.Options) {
		o.ProjectChannel, o.NoticeChannel, o.Category, o.EndedCategory, o.RoleID = "702", "701", "700", "703", botRole
	})
	if c != "refused-role" || !strings.Contains(out, "fix  role  --role-id "+botRole+" is not a role of Test you can give to people\n") {
		t.Errorf("--role-id of the bot's role: code %q:\n%s", c, out)
	}
	if calls(g, "Create") != 0 {
		t.Errorf("the flags created: %v", g.fake.Script().Calls)
	}
}

// TestPickGuild: the bot in several servers, guided: a numbered list by name, then the pick.
func TestPickGuild(t *testing.T) {
	isolateGit(t)
	s := fresh()
	s.Invite = nil
	s.Guilds = []discord.FakeGuild{scriptedGuild("3100", "Zeta", false), scriptedGuild(guildID, "Alpha", false)}
	f := withFake(newFixture(t), s)
	f.repo = ""
	in := &answers{lines: []string{"", "", "y", tokA, "3", "1"}}
	out, stderr, _, _ := f.runGuided(in)
	has(t, "stderr", stderr, "  1. Alpha\n  2. Zeta\n", "Which server should Broodforge work in? ", fmt.Sprintf(setup.Texts["S0.number"], 2))
	has(t, "stdout", out, "ok  guild  "+guildID+"  Alpha\n")
}

// TestTilde: a leading ~ of --root, --repo and the root's answer is the home directory.
func TestTilde(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	home := filepath.Join(f.dir, "home")
	src := filepath.Join(home, "src")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "clone", "-q", "--bare", f.repo, filepath.Join(src, "demo.git")).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v %s", err, out)
	}
	var stdout syncBuffer
	env := f.env(strings.NewReader(""), &stdout)
	env.Home = func() (string, error) { return home, nil }
	o := f.opts(func(o *setup.Options) { o.Root, o.Repo = "~/bf/root", `~\src\demo.git` })
	if err := setup.Run(context.Background(), o, env); err != nil {
		t.Fatalf("setup: %v\n%s", err, stdout.String())
	}
	root := filepath.ToSlash(filepath.Join(home, "bf", "root"))
	if !strings.Contains(stdout.String(), "ok  root  "+root+"\n") {
		t.Errorf("the root is not under the home directory:\n%s", stdout.String())
	}
	if d, _, _ := config.ReadDoc(root + "/config/projects/demo.json"); d == nil || d.String("repo", config.SetupURLKey) != filepath.ToSlash(filepath.Join(src, "demo.git")) {
		t.Errorf("repo.//url is not the expanded path")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "~")); err == nil {
		t.Error("a folder named ~ was made")
	}
}

// TestGitTreeRoot: a root inside a git working tree is refused-root with nothing made, as is a
// root whose key file is configured inside one; guided, a folder asked for inside one is named
// (S1.gittree) and asked again.
func TestGitTreeRoot(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	tree := filepath.Join(f.dir, "checkout")
	if out, err := exec.Command("git", "init", "-q", tree).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	top := filepath.ToSlash(tree)
	f.root = top + "/bf/root"
	out, c := f.run("")
	if want := "fix  root  " + f.root + " is inside the git working tree " + top + "\n"; c != "refused-root" || out != want {
		t.Errorf("code %q:\n%s\nwant %q", c, out, want)
	}
	if _, err := os.Stat(filepath.Join(tree, "bf")); err == nil {
		t.Error("the refused run made the root")
	}

	g := newFixture(t)
	if out, c := g.run(""); c != "" {
		t.Fatalf("first run %q:\n%s", c, out)
	}
	g.setKey("instance.json", `"`+top+`/k/t.key"`, "credentials", "keyFile")
	out, c = g.run("")
	if want := "fix  root  the key file " + top + "/k/t.key is inside the git working tree " + top + "\n"; c != "refused-root" || out != want {
		t.Errorf("a key file in a tree: code %q:\n%s", c, out)
	}

	h := newFixture(t)
	h.root = ""
	good := filepath.ToSlash(filepath.Join(h.dir, "good"))
	in := &answers{lines: []string{h.instance, top + "/bf", good, "", ""}}
	_, stderr, c, _ := h.runGuided(in, func(o *setup.Options) { o.Instance, o.Root = "", "" })
	has(t, "stderr", stderr, "\nStep 1 of 12. Where the bot keeps its data\n", setup.Texts["S1.ask"], "Folder for the root [",
		setup.Wrap(fmt.Sprintf(setup.Texts["S1.gittree"], top+"/bf", top)), setup.Texts["S1.root"][:6]+good)
	if c != "" && !strings.HasPrefix(c, "needs-input-") {
		t.Errorf("guided root: code %q\n%s", c, stderr)
	}
	if _, err := os.Stat(filepath.Join(good, "config")); err != nil {
		t.Errorf("the second folder was not used: %v", err)
	}
}

// sleepBriefly waits a little for a run in another goroutine to reach its question.
func sleepBriefly() { time.Sleep(10 * time.Millisecond) }

// TestRoleIDInviteAsksNoManageRoles: --role-id answers the role question no, so the invite link
// asks for exactly the permissions Broodforge uses, Manage Roles left out.
func TestRoleIDInviteAsksNoManageRoles(t *testing.T) {
	isolateGit(t)
	f := withFake(newFixture(t), pickWorld())
	f.edit(fixed)
	out, c := f.run(tokA+"\n", func(o *setup.Options) {
		o.Channels = "no"
		o.ProjectChannel, o.NoticeChannel, o.Category, o.EndedCategory, o.RoleID = "702", "701", "700", "703", "704"
	})
	if c != "" {
		t.Fatalf("refused %s:\n%s", c, out)
	}
	if l := line(out, "fix  guild  "); !strings.HasSuffix(l, "&permissions="+strconv.FormatUint(discord.PermissionBits, 10)) {
		t.Errorf("the invite asks for more than Broodforge uses: %q", l)
	}
	if calls(f, "CreateRole") != 0 {
		t.Errorf("a role was created: %v", f.fake.Script().Calls)
	}
}

// TestGitTreeRootGuidedFlag: a guided run whose --root is inside a git working tree prints
// S1.gittree and is refused-root, with no S0.failed (no log was opened to name).
func TestGitTreeRootGuidedFlag(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	tree := filepath.Join(f.dir, "checkout")
	if out, err := exec.Command("git", "init", "-q", tree).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	top := filepath.ToSlash(tree)
	f.root = top + "/bf/root"
	_, stderr, c, err := f.runGuided(&answers{})
	if c != "refused-root" || setup.AfterError(err) != "" {
		t.Errorf("code %q, after %q", c, setup.AfterError(err))
	}
	has(t, "stderr", stderr, setup.Wrap(fmt.Sprintf(setup.Texts["S1.gittree"], f.root, top)))
}

// TestGuidedRoleEOFNamesRole: with the bot in the server already, the role question comes at
// step 8, without the invite link's sentence; stdin ending there is needs-input-role.
func TestGuidedRoleEOFNamesRole(t *testing.T) {
	isolateGit(t)
	s := pickWorld()
	s.Guilds, s.Invite = []discord.FakeGuild{*s.Invite}, nil
	f := withFake(newFixture(t), s)
	f.repo = ""
	_, stderr, c, _ := f.runGuided(&answers{lines: []string{"", "", "y", tokA}}, func(o *setup.Options) { o.Channels = "yes" })
	if c != "needs-input-role" {
		t.Errorf("code %q\n%s", c, stderr)
	}
	has(t, "stderr", stderr, "\nStep 8 of 12. The role\n", fmt.Sprintf(setup.Texts["role-later"], "Trusted"))
	if strings.Contains(stderr, "This adds Manage Roles to the invite link") {
		t.Error("the step-8 question speaks of the invite link")
	}
}

// TestRootTildeAndHome: --root ~ (the home folder itself) and --root ~bob/x (a ~ that names no
// home folder) are refused-root before anything is made; --repo ~bob/x is bad-args.
func TestRootTildeAndHome(t *testing.T) {
	isolateGit(t)
	f := newFixture(t)
	home := filepath.Join(f.dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(f.dir)
	run := func(mod func(*setup.Options)) (string, string) {
		var out syncBuffer
		env := f.env(strings.NewReader(""), &out)
		env.Home = func() (string, error) { return home, nil }
		err := setup.Run(context.Background(), f.opts(mod), env)
		return out.String(), code(err)
	}
	out, c := run(func(o *setup.Options) { o.Root = "~" })
	if want := "fix  root  " + filepath.ToSlash(home) + " is the home folder itself; name a folder inside it\n"; c != "refused-root" || out != want {
		t.Errorf("--root ~: code %q:\n%s", c, out)
	}
	if _, err := os.Stat(filepath.Join(home, "config")); err == nil {
		t.Error("the home folder was made a root")
	}
	out, c = run(func(o *setup.Options) { o.Root = "~bob/x" })
	if want := "fix  root  ~bob/x starts with a ~ that names no home folder; name the folder in full\n"; c != "refused-root" || out != want {
		t.Errorf("--root ~bob/x: code %q:\n%s", c, out)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "~bob")); err == nil {
		t.Error("a folder named ~bob was made")
	}
	if _, c := run(func(o *setup.Options) { o.Repo = "~bob/r.git" }); c != "bad-args" {
		t.Errorf("--repo ~bob/r.git: code %q", c)
	}
}

// TestSameChannelRefused: one channel for the project and the notice channel by flags (the flag
// check names it), and an --ended-category that is the Sessions category found by name (the check
// after the search by name), are refused-channels.
func TestSameChannelRefused(t *testing.T) {
	isolateGit(t)
	world := func() discord.FakeScript {
		s := pickWorld()
		s.Guilds, s.Invite = []discord.FakeGuild{*s.Invite}, nil
		s.Guilds[0].Channels = append(s.Guilds[0].Channels, discord.FakeChannel{ID: "707", Name: "Sessions", Category: true})
		return s
	}
	f := withFake(newFixture(t), world())
	out, c := f.run(tokA+"\n", func(o *setup.Options) { o.Channels, o.ProjectChannel, o.NoticeChannel = "no", "701", "701" })
	if c != "refused-channels" || !strings.Contains(out, "fix  channels  --notice-channel 701 is the project channel already; pick another\n") {
		t.Errorf("one channel for two: code %q:\n%s", c, out)
	}
	g := withFake(newFixture(t), world())
	out, c = g.run(tokA+"\n", func(o *setup.Options) { o.Channels, o.EndedCategory = "no", "707" })
	if c != "refused-channels" || !strings.Contains(out, "fix  channels  the sessions and the ended-sessions categories are both 707; they must differ\n") {
		t.Errorf("the ended category found as Sessions: code %q:\n%s", c, out)
	}
}
