package inbox

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// a request type alone cannot distinguish concurrent rooms or an old attempt
// from its retry. only release matching requests, otherwise let them time out.
func (m *model) refused(e session.Event) tea.Cmd {
	notice := e.Refusal.Reason
	if notice == "" {
		notice = "Request refused"
	}
	if e.Nonce == "" {
		if f := &m.find; (f.pending && e.Refusal.Request == "search") || (f.jump != 0 && e.Refusal.Request == "history") {
			f.status = notice
		}
		if p := m.file; p != nil && p.waiting && e.Refusal.Request == "upload-token" {
			p.status = notice
		}
		if a := m.action; a != nil && a.pending && actionRequest(a.key) == e.Refusal.Request && e.Refusal.RequestID == "" {
			a.status = notice
		}
		m.notice = notice
		return nil
	}
	for _, r := range m.rooms {
		if r.pending == e.Nonce && (e.Channel == 0 || e.Channel == r.id) {
			r.pending = ""
			r.uncertain = false
			if m.active == r && m.action == nil && m.file == nil {
				m.notice = ""
			}
			r.sendNotice = notice + " · draft kept"
			if e.Refusal.About == "slow-mode" {
				r.retryAt = r.slowDeadline(e.Refusal.Until, time.Now())
				if !r.retryAt.IsZero() {
					r.sendNotice = ""
					return slowTick{r.id, r.retryAt}.next()
				}
			}
			return nil
		}
	}
	return nil
}

type historyTimeout struct{ channel int64 }
type dmTimeout struct{ peer *uint32 }
type searchTimeout struct{ query string }
type sendTimeout struct {
	channel int64
	nonce   string
}

func deadline(msg tea.Msg) tea.Cmd {
	return tea.Tick(15*time.Second, func(time.Time) tea.Msg { return msg })
}

func (m *model) loadHistory(r *room, before int64) tea.Cmd {
	r.loading = true
	r.historyAttempt = &historyTimeout{r.id}
	return tea.Batch(m.write(func(c *session.Chat, ctx context.Context) error {
		if before != 0 {
			return c.Older(ctx, r.id, before)
		}
		return c.History(ctx, r.id)
	}), deadline(r.historyAttempt))
}

func (m *model) historyExpired(v *historyTimeout) {
	r := m.rooms[v.channel]
	if r == nil || !r.loading || r.historyAttempt != v {
		return
	}
	r.loading = false
	if f := &m.find; f.jump != 0 && f.results[f.index].Channel == r.id {
		f.jump = 0
		f.status = "History timed out · Enter retries"
	}
	if r == m.active {
		m.notice = "History timed out · reopen to retry"
	}
}

func actionRequest(key string) string {
	switch key {
	case "x":
		return "delete-message"
	case "+":
		return "react"
	case "e":
		return "edit-message"
	case "t":
		return "create-thread"
	}
	return ""
}
