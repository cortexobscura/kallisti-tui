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
