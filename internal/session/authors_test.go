package session

import (
	"fmt"
	"testing"
)

func TestAuthorProvenance(t *testing.T) {
	const msg = `{"id":11,"channel":1,"author":"alice","webhook":77,"reply":{"id":9,"author":"bob","webhook":true}}`
	for _, kind := range []string{"message", "message-edited", "history", "search-results"} {
		payload := `"message":` + msg
		batch := kind == "history" || kind == "search-results"
		if batch {
			payload = `"messages":[` + msg + "]"
		}
		e, err := decodeEvent(fmt.Appendf(nil, `{"type":%q,%s}`, kind, payload))
		if err != nil {
			t.Fatal(err)
		}
		got := e.Message
		if batch {
			if len(e.Messages) != 1 {
				t.Fatal(kind)
			}
			got = e.Messages[0]
		}
		if got.Webhook != 77 || got.Reply == nil || !got.Reply.Webhook {
			t.Fatalf("%s lost webhook attribution", kind)
		}
	}
}
