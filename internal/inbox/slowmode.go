package inbox

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func (m *model) setChannel(ch session.Channel) {
	r := m.add(ch.ID, "#"+ch.Name, false)
	r.mirror = ch.Mumble
	r.setSlowMode(ch.SlowMode)
}

func (r *room) setSlowMode(seconds int64) {
	if r.slowMode != seconds {
		r.slowMode = seconds
		r.retryAt = time.Time{}
	}
}

// threads share the parent interval, but consume independent posting turns.
// convert the server's unix milliseconds to a bounded monotonic deadline.
func (r *room) slowDeadline(until int64, now time.Time) time.Time {
	if r.direct || until <= now.UnixMilli() {
		return time.Time{}
	}
	seconds := r.slowMode
	if seconds <= 0 || seconds > 3600 {
		seconds = 3600
	}
	wait := min(time.UnixMilli(until).Sub(now), time.Duration(seconds)*time.Second)
	return now.Add(wait)
}

func (r *room) sendFeedback(now time.Time) string {
	if left := r.retryAt.Sub(now); left > 0 {
		return fmt.Sprintf("Slow mode %ds · draft kept", (left+time.Second-1)/time.Second)
	}
	return r.sendNotice
}

type slowTick struct {
	channel int64
	until   time.Time
}

// timers only redraw. a user must explicitly retry after the wait.
func (t slowTick) next() tea.Cmd {
	left := time.Until(t.until)
	if left <= 0 {
		return nil
	}
	return tea.Tick(min(left, time.Second), func(time.Time) tea.Msg { return t })
}
