package inbox

import (
	"strings"
	"testing"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestStableMessageIdentity(t *testing.T) {
	me, other := uint32(0), uint32(1)
	msg := session.Message{Author: "previous", AuthorID: &me, Verified: true}
	if !authoredBy(msg, "alice", &me) {
		t.Fatal("renamed account lost ownership")
	}
	msg.Author = "alice"
	if authoredBy(msg, "alice", &other) || authoredBy(msg, "alice", nil) {
		t.Fatal("display name overrode id")
	}
	msg.AuthorID = nil
	if !authoredBy(msg, "alice", &me) || authoredBy(msg, "ALICE", &me) {
		t.Fatal("legacy fallback must match verified name exactly")
	}
}

func TestImpersonationDoesNotClaimOwnership(t *testing.T) {
	for _, msg := range []session.Message{{Webhook: 42, Verified: true}, {Bot: true, Verified: true}, {}} {
		m := fixture(t)
		r := m.rooms[1]
		r.loaded, r.read, r.mentions = true, r.latest, 0
		m.open(r, browse)
		msg.ID, msg.Channel, msg.Author, msg.Text = 13, 1, "alice", "@alice"
		m.receive(session.Event{Type: "message", Message: msg})
		if r.read != 12 || r.mentions != 1 {
			t.Fatalf("read=%d mentions=%d", r.read, r.mentions)
		}
		for _, k := range []string{"e", "x"} {
			key(m, k)
			if m.action != nil {
				t.Fatal("offered edit or delete for impersonator")
			}
		}
	}
}

func TestQuotedWebhookAttribution(t *testing.T) {
	m := fixture(t)
	r := m.rooms[1]
	reply := session.Message{Author: "bob", Channel: 1, Reply: &session.Quote{ID: 9, Author: "alice", Webhook: true}}
	if m.pinged(r, reply) || !strings.Contains(m.messageLines(reply, 16)[1], "[webhook]") {
		t.Fatal("quoted webhook treated as account")
	}
	reply.Reply.Webhook = false
	if !m.pinged(r, reply) {
		t.Fatal("missing ordinary reply ping")
	}
	r.messages = []session.Message{{ID: 9, Channel: 1, Author: "alice", Verified: true, Bot: true}}
	if m.pinged(r, reply) || !strings.Contains(m.messageLines(reply, 16)[1], "[bot]") {
		t.Fatal("lost original bot identity")
	}
	r.messages[0].Bot = false
	reply.NoPing = true
	if m.pinged(r, reply) {
		t.Fatal("ignored noPing")
	}
}

func TestAttributionPrecedesLongNames(t *testing.T) {
	for tag, msg := range map[string]session.Message{"[webhook]": {Webhook: 42}, "[bot]": {Bot: true, Verified: true}, "[unverified]": {}} {
		m := fixture(t)
		m.width = 16
		msg.Channel, msg.ID, msg.Author = 1, 11, strings.Repeat("界", 100)
		if !strings.HasPrefix(m.messageLines(msg, 13)[0], tag) {
			t.Fatal(tag)
		}
		findResults(t, m, msg)
		if !strings.Contains(strings.Split(m.render(), "\n")[2], tag) {
			t.Fatal(m.render())
		}
		m.find = messageFinder{}
		r := m.rooms[1]
		r.messages, r.reply, r.loaded = []session.Message{msg}, 11, true
		m.open(r, compose)
		if !strings.Contains(strings.Split(m.render(), "\n")[0], tag) {
			t.Fatal(m.render())
		}
	}
}
