package inbox

import (
	"cmp"
	"slices"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

// the server accepts a verified name for messages predating account ids.
// never fall back to the display name when the server supplies an id.
func authoredBy(msg session.Message, name string, id *uint32) bool {
	if msg.Webhook != 0 || msg.Bot || !msg.Verified {
		return false
	}
	if msg.AuthorID != nil {
		return id != nil && *id == *msg.AuthorID
	}
	return name != "" && msg.Author == name
}

func (m *model) owns(msg session.Message) bool {
	return authoredBy(msg, m.me, m.chat.AccountID())
}

func authorTag(msg session.Message) string {
	switch {
	case msg.Webhook != 0:
		return "[webhook] "
	case msg.Bot:
		return "[bot] "
	case !msg.Verified:
		return "[unverified] "
	default:
		return ""
	}
}

// quotes only carry a name and webhook flag. use the original for richer
// attribution when it is present in the same conversation.
func (r *room) original(id int64) *session.Message {
	if r == nil || id <= 0 {
		return nil
	}
	i, ok := slices.BinarySearchFunc(r.messages, id, func(m session.Message, id int64) int { return cmp.Compare(m.ID, id) })
	if !ok {
		return nil
	}
	return &r.messages[i]
}

func (r *room) quoteLabel(q *session.Quote) string {
	if q.Webhook {
		return "[webhook] " + oneLine(q.Author)
	}
	if source := r.original(q.ID); source != nil {
		return authorTag(*source) + oneLine(source.Author)
	}
	return "[unknown] " + oneLine(q.Author)
}

func (m *model) answersMe(r *room, msg session.Message) bool {
	q := msg.Reply
	if msg.NoPing || q == nil || q.Webhook || q.Author == "" {
		return false
	}
	if source := r.original(q.ID); source != nil {
		return m.owns(*source)
	}
	// match the server's reply notification fallback for unloaded history.
	return q.Author == m.me
}
