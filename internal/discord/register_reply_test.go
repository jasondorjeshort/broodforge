// SPDX-License-Identifier: GPL-3.0-or-later

package discord

import (
	"strings"
	"testing"

	"github.com/jasondorjeshort/broodforge/internal/store"
)

// registerAs sends /register as user and returns the reply text; id is the interaction's, unique per call.
func registerAs(t *testing.T, h *liveHarness, id, user, name, email string) string {
	t.Helper()
	raw := slashJSON(id, testLobby,
		`{"id":"1","name":"register","type":1,"options":[{"name":"name","type":3,"value":"`+name+`"},{"name":"email","type":3,"value":"`+email+`"}]}`)
	h.g.onInteraction(interaction(t, strings.Replace(raw, `"user":{"id":"1001"`, `"user":{"id":"`+user+`"`, 1)))
	h.until("the reply to "+id, h.saw("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-"+id }))
	c, _ := h.rest.find("UpdateInteractionResponse", func(c restCall) bool { return c.args[1] == "tok-"+id })
	return content(c)
}

// registerVia is registerAs for user 1001.
func registerVia(t *testing.T, h *liveHarness, id, name, email string) string {
	t.Helper()
	return registerAs(t, h, id, "1001", name, email)
}

// registrationAudit counts the audit rows written for user 1001's registration, and reads the pair.
func registrationAudit(t *testing.T, h *liveHarness) (rows int, pair string) {
	t.Helper()
	if err := h.st.Query("SELECT COUNT(*) FROM audit_event WHERE registration_id = '1001'", nil,
		func(r *store.Row) error { rows = int(r.Int(0)); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := h.st.Query("SELECT git_name, git_email FROM registration WHERE user_id = '1001'", nil,
		func(r *store.Row) error { pair = r.Text(0) + " <" + r.Text(1) + ">"; return nil }); err != nil {
		t.Fatal(err)
	}
	return rows, pair
}

func TestRegisterTreatsAPaddedNameAsUnchanged(t *testing.T) {
	h := newLiveHarness(t)
	count := func() (n int) {
		if err := h.st.Query("SELECT COUNT(*) FROM audit_event WHERE registration_id IN ('32','33')", nil,
			func(r *store.Row) error { n = int(r.Int(0)); return nil }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	registerAs(t, h, "31", "32", "Ada Example", "ada@example.com")
	registerAs(t, h, "32", "33", "Ada Example", "ada@example.com")
	rows := count()
	got := registerAs(t, h, "33", "32", "  Ada Example ", "ada@example.com")
	if want := `Already registered as Ada Example \<ada@example.com\>; nothing changed.`; !strings.Contains(got, want) {
		t.Errorf("padded name reply: %s, want it to contain %s", got, want)
	}
	if n := count(); n != rows {
		t.Errorf("a padded name wrote audit rows: %d -> %d", rows, n)
	}
	got = registerAs(t, h, "34", "33", "Ada Example", "Ada@example.com")
	if want := `(was Ada Example \<ada@example.com\>)`; !strings.Contains(got, want) {
		t.Errorf("email case reply: %s, want it to contain %s", got, want)
	}
}

func TestRegisterRepliesEscapeBracketsAndSkipAnUnchangedPair(t *testing.T) {
	h := newLiveHarness(t)

	if got := registerVia(t, h, "21", "Ada Example", "ada@example.com"); !strings.Contains(got, `authored as Ada Example \<ada@example.com\>.`) {
		t.Errorf("first registration reply: %s", got)
	}
	rows, _ := registrationAudit(t, h)

	got := registerVia(t, h, "22", "Ada Example", "ada@example.com")
	if want := `Already registered as Ada Example \<ada@example.com\>; nothing changed.`; !strings.Contains(got, want) {
		t.Errorf("unchanged reply: %s, want it to contain %s", got, want)
	}
	if after, pair := registrationAudit(t, h); after != rows || pair != "Ada Example <ada@example.com>" {
		t.Errorf("unchanged pair changed the store: audit rows %d -> %d, pair %q", rows, after, pair)
	}

	got = registerVia(t, h, "23", "Ada Lovelace", "lovelace@example.com")
	want := `Updated. Commits you drive are now authored as Ada Lovelace \<lovelace@example.com\> (was Ada Example \<ada@example.com\>).`
	if !strings.Contains(got, want) {
		t.Errorf("changed reply: %s, want it to contain %s", got, want)
	}
	if after, pair := registrationAudit(t, h); after != rows+1 || pair != "Ada Lovelace <lovelace@example.com>" {
		t.Errorf("changed pair: audit rows %d -> %d, pair %q", rows, after, pair)
	}
}
