package session

import (
	"fmt"
	"strings"
	"testing"
)

func TestDecodeRefusal(t *testing.T) {
	e, err := decodeEvent([]byte(`{"type":"error","about":"rate","request":"edit-message","requestId":"one","editMessage":73,"message":"secret","text":"secret"}`))
	if err != nil || e.Refusal.About != "rate" || e.Refusal.Request != "edit-message" || e.Refusal.RequestID != "one" || e.Refusal.EditMessage != 73 || !strings.Contains(e.Refusal.Reason, "Rate limit") || strings.Contains(fmt.Sprint(e), "secret") {
		t.Fatal(e, err)
	}
	e, err = decodeEvent([]byte(`{"type":"error","nonce":"send","channel":17,"about":"slow-mode","until":12345,"text":"private"}`))
	if err != nil || e.Channel != 17 || e.Nonce != "send" || e.Refusal.Until != 12345 || e.Text != "" {
		t.Fatal(e, err)
	}
	e, err = decodeEvent([]byte(`{"type":"error","message":"text channels are not available on this connection"}`))
	if err != nil || !strings.Contains(e.Refusal.Reason, "unavailable") {
		t.Fatal(e, err)
	}
	e, err = decodeEvent([]byte(`{"type":"error","message":"\u001b[2Jsecret"}`))
	if err != nil || e.Refusal.Reason != "" || strings.Contains(fmt.Sprint(e), "secret") {
		t.Fatal(e, err)
	}
}

func TestUnknownRefusal(t *testing.T) {
	e, err := decodeEvent([]byte(`{"type":"error","request":"search","message":"Index rebuilding","text":"secret"}`))
	if err != nil || e.Refusal.Reason != "Index rebuilding" || strings.Contains(fmt.Sprint(e), "secret") {
		t.Fatal(e, err)
	}
	for _, message := range []string{`   `, `first\nsecond`, `foo\u202ebar`, `foo\u2028bar`} {
		e, err := decodeEvent([]byte(`{"type":"error","message":"` + message + `"}`))
		if err != nil || e.Refusal.Reason != "" {
			t.Fatal(e, err)
		}
	}
}

func TestPostingRefusals(t *testing.T) {
	for message, want := range map[string]string{
		"you may not use this channel's chat":                           "Chat access denied",
		"guests may only read here: log in or make an account to write": "Guests can only read",
		"you are timed out in this channel until secret":                "in this channel",
		"you are timed out until secret":                                "Account temporarily",
		"This message links to a blocked site":                          "server rules",
		"too many requests, slow down":                                  "Rate limit",
		"text channels are not available":                               "check server",
	} {
		e, err := decodeEvent(fmt.Appendf(nil, `{"type":"error","about":"refused","channel":7,"nonce":"send","message":%q,"text":"secret"}`, message))
		if err != nil || e.Nonce != "send" || e.Channel != 7 || !strings.Contains(e.Refusal.Reason, want) || strings.Contains(fmt.Sprint(e), "secret") {
			t.Fatal(e, err)
		}
	}
}
