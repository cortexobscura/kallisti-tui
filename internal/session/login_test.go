package session

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != "POST" || r.URL.Path != "/api/login" || r.Header.Get("X-Kallisti-Session") != "token" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] != "alex" || body["password"] != "example" {
			t.Error("wrong login request")
		}
		_, _ = fmt.Fprint(w, `{"name":"Alex","token":"private-value"}`)
	}))
	defer srv.Close()
	s, err := login(t.Context(), srv.Client().Transport, srv.URL+"/", "alex", "example")
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Alex" || s.token != "private-value" || s.origin != srv.URL || strings.Contains(fmt.Sprintf("%v %+v %#v", s, s, s), "private-value") {
		t.Fatal("incorrect or exposed session")
	}
}

func TestRejectOrigin(t *testing.T) {
	for _, origin := range []string{"http://example.org", "https://user:private@example.org", "https://example.org/path", "https://example.org?private", "https://example.org#private", "https://"} {
		if _, err := Login(t.Context(), origin, "alex", "example"); err == nil || err.Error() != "expected an HTTPS server origin" {
			t.Error("invalid origin accepted or exposed")
		}
	}
}

func TestLoginFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{307, "private"}, {401, "private"}, {200, `{"name":"Alex"}`}, {200, "private"}, {200, strings.Repeat(" ", 65536) + `{"name":"Alex","token":"private"}`},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/login" {
				t.Error("followed redirect")
			}
			w.Header().Set("Location", "/other")
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		}))
		_, err := login(t.Context(), srv.Client().Transport, srv.URL, "alex", "example")
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Error("failure accepted or exposed")
		}
	}
}

func TestRecoveryRejectsInvalidInputs(t *testing.T) {
	token := strings.Repeat("a", 32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected reset request") }))
	defer srv.Close()
	valid := srv.URL + "/recover#" + token
	for _, tc := range []struct{ link, password string }{
		{"https://other.invalid/recover#" + token, "long enough"},
		{srv.URL + "/recover?token=" + token, "long enough"},
		{valid + "x", "long enough"},
		{valid, "short"},
		{valid, strings.Repeat("界", 257)},
	} {
		_, err := recoverAccount(t.Context(), srv.Client().Transport, srv.URL, tc.link, tc.password)
		if err == nil || strings.Contains(err.Error(), token) {
			t.Fatal("invalid reset accepted or token exposed")
		}
	}
}

func TestRecoveryRefusal(t *testing.T) {
	for _, status := range []int{307, 404, 429} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RequestURI() != "/api/recover" {
				t.Error("unexpected request target")
			}
			w.Header().Set("Location", "/redirected")
			http.Error(w, "private", status)
		}))
		_, err := recoverAccount(t.Context(), srv.Client().Transport, srv.URL, srv.URL+"/recover#"+strings.Repeat("x", 32), "private pass")
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("reset refusal accepted or leaked")
		}
	}
}

func TestMumbleLoginClassification(t *testing.T) {
	const mumble = `{"name":"private","mumble":true}`
	for _, tc := range []struct {
		path       string
		status     int
		body, want string
	}{
		{"/api/login", 200, mumble, "Mumble registration"},
		{"/api/login", 401, mumble, "sign-in refused"},
		{"/api/recover", 200, mumble, "invalid login response"},
		{"/api/login", 200, `{"mumble":true}`, "invalid login response"},
		{"/api/login", 200, `{"name":"private","mumble":"true"}`, "invalid login response"},
		{"/api/login", 200, `{"name":"private","mumble":true,"token":"private"}`, "invalid login response"},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		}))
		s, err := requestSession(t.Context(), srv.Client().Transport, srv.URL, tc.path, nil)
		srv.Close()
		if s != nil || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
			t.Errorf("expected secret-safe %q and no session", tc.want)
		}
	}
}
