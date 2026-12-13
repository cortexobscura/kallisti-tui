package session

import (
	"encoding/json"
	"strings"
	"unicode"
)

// refusal retains correlation data and a display reason without keeping the draft field.
type Refusal struct {
	AccessDenied              bool `json:"-"`
	About, Request, RequestID string
	EditMessage, Until        int64
	Reason                    string `json:"-"`
}

func decodeRefusal(data []byte, nonce string) Event {
	var wire struct {
		Refusal
		Message string
		Channel int64
	}
	e := Event{Type: "error", Nonce: nonce}
	if json.Unmarshal(data, &wire) != nil {
		return e
	}
	e.Channel, e.Refusal = wire.Channel, wire.Refusal
	switch {
	case wire.About == "rate" || wire.Message == "too many requests, slow down":
		e.Refusal.Reason = "Rate limit reached · wait before retrying"
	case wire.Message == "text channels are not available on this connection" || wire.Message == "text channels are not available":
		e.Refusal.Reason = "Text chat unavailable · check server and login"
	case wire.About == "slow-mode":
		e.Refusal.Reason = "Slow mode · wait before sending"
	case wire.Message == "you may not use this channel's chat":
		e.Refusal.AccessDenied = true
		e.Refusal.Reason = "Chat access denied · check posting permissions"
	case wire.Message == "guests may only read here: log in or make an account to write":
		e.Refusal.Reason = "Guests can only read · sign in to post"
	case strings.HasPrefix(wire.Message, "you are timed out in this channel until "):
		e.Refusal.Reason = "Posting temporarily disabled in this channel"
	case strings.HasPrefix(wire.Message, "you are timed out until "):
		e.Refusal.Reason = "Account temporarily restricted from posting"
	case wire.Message == "This message contains a blocked word" || wire.Message == "This message links to a blocked site":
		e.Refusal.Reason = "Message blocked by server rules · review text and links"
	case wire.Message == "the message to answer is not in this channel":
		e.Refusal.Reason = "Reply unavailable · Ctrl+R to detach"
	case wire.Message == "unknown upload":
		e.Refusal.Reason = "Attachment unavailable · remove and reattach"
	default:
		if strings.IndexFunc(wire.Message, func(r rune) bool {
			return !unicode.IsGraphic(r)
		}) == -1 {
			e.Refusal.Reason = strings.TrimSpace(wire.Message)
		}
	}
	return e
}
