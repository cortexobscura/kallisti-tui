package session

import "encoding/json"

// refusal retains correlation data without keeping echoed drafts or server text.
type Refusal struct {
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
		e.Refusal.Reason = "Text channels unavailable on this connection"
	case wire.About == "slow-mode":
		e.Refusal.Reason = "Slow mode · wait before sending"
	case wire.Message == "you may not use this channel's chat":
		e.Refusal.Reason = "Chat access denied"
	}
	return e
}
