package inbox

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func TestSlowModeScopedRetry(t *testing.T) {
	m := fixture(t)
	history(m)
	r, b := m.rooms[1], m.rooms[2]
	m.open(r, compose)
	r.setSlowMode(30)
	r.reply, r.draft, r.cursor = 11, "keep", 4
	r.files = []session.Upload{{Key: "receipt"}}
	m.send(r)
	nonce := r.pending
	b.loaded, b.draft = true, "another"
	m.open(b, compose)
	m.send(b)
	other := b.pending
	e := session.Event{Type: "error", Channel: 1, Nonce: nonce, Refusal: session.Refusal{About: "slow-mode", Until: time.Now().Add(time.Minute).UnixMilli()}}
	if m.receive(e) == nil || r.pending != "" || b.pending != other || !b.retryAt.IsZero() || strings.Contains(m.render(), "Slow mode") {
		t.Fatal("refusal crossed rooms")
	}
	m.open(r, compose)
	if !strings.Contains(m.render(), "Slow mode 30s") || m.send(r) != nil || r.pending != "" {
		t.Fatal(m.render())
	}
	if r.reply != 11 || r.draft != "keep" || r.cursor != 4 || len(r.files) != 1 || r.files[0].Key != "receipt" {
		t.Fatal("draft changed")
	}
	old := slowTick{r.id, r.retryAt}
	r.retryAt = time.Now().Add(-time.Second)
	if _, cmd := m.Update(slowTick{r.id, r.retryAt}); cmd != nil || r.pending != "" || strings.Contains(m.render(), "Slow mode") {
		t.Fatal("expiry resent draft or kept countdown")
	}
	if key(m, "enter") == nil || r.pending == "" || r.pending == nonce {
		t.Fatal("missing explicit retry")
	}
	retry := r.pending
	m.receive(e)
	if _, cmd := m.Update(old); cmd != nil || r.pending != retry {
		t.Fatal("stale event affected retry")
	}
}

func TestSlowDeadlineBounds(t *testing.T) {
	now := time.Unix(100, 0)
	r := &room{}
	if got := r.slowDeadline(math.MaxInt64, now).Sub(now); got != time.Hour {
		t.Fatal(got)
	}
	for _, until := range []int64{0, -1, now.UnixMilli()} {
		if !r.slowDeadline(until, now).IsZero() {
			t.Fatal("expired timestamp caused wait")
		}
	}
	r.retryAt = now.Add(time.Second + time.Millisecond)
	if !strings.Contains(r.sendFeedback(now), "2s") {
		t.Fatal("rounded down")
	}
}

func TestThreadSlowMode(t *testing.T) {
	m := fixture(t)
	m.setChannel(session.Channel{ID: 1, Name: "chat", SlowMode: 5})
	r := m.addThread(session.Thread{ID: 40, Channel: 1, Start: 10})
	r.pending = "post"
	m.receive(session.Event{Type: "error", Channel: 40, Nonce: "post", Refusal: session.Refusal{About: "slow-mode", Until: math.MaxInt64}})
	if !strings.Contains(r.sendFeedback(time.Now()), "5s") || !m.rooms[1].retryAt.IsZero() {
		t.Fatal("thread turn shared with parent")
	}
	m.receive(session.Event{Type: "channels", Channels: []session.Channel{{ID: 1, Name: "chat"}}})
	if !r.retryAt.IsZero() {
		t.Fatal("disabled slow mode still blocking")
	}
}

func TestRefusalStaysWithDraft(t *testing.T) {
	m := fixture(t)
	r, b := m.rooms[1], m.rooms[2]
	r.pending, r.draft = "post", "keep"
	m.open(b, compose)
	m.receive(session.Event{Type: "error", Nonce: "post", Channel: 1, Refusal: session.Refusal{About: "refused", Reason: "Rate limit reached", Until: math.MaxInt64}})
	if !r.retryAt.IsZero() || strings.Contains(m.render(), "Rate limit") {
		t.Fatal("general rate limit escaped room")
	}
	m.open(r, compose)
	if !strings.Contains(m.render(), "Rate limit reached · draft kept") {
		t.Fatal(m.render())
	}
	r.pending = "new"
	m.receive(session.Event{Type: "error", Nonce: "new"})
	if !strings.Contains(m.render(), "Request refused · draft kept") {
		t.Fatal(m.render())
	}
}
