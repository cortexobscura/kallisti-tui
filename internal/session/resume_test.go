package session

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRestoreRefusesRedirectAndChangedServer(t *testing.T) {
	dest := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer dest.Close()
	src := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, http.StatusFound) }))
	defer src.Close()
	original := &Session{origin: src.URL, token: "saved-token"}
	var secret string
	if err := original.Remember(func(value string) error { secret = value; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(dest.URL, secret); err == nil {
		t.Fatal("allowed changed origin")
	}
	s, err := Restore(src.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	s.client = sessionClient(src.Client().Transport)
	if err = s.Verify(t.Context()); err == nil || errors.Is(err, ErrRevoked) || s.Name != "" {
		t.Fatal("misclassified redirect")
	}
}
