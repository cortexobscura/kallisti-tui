package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Session struct {
	Name   string
	token  string
	origin string
	client *http.Client
}

func (s Session) String() string   { return "session (redacted)" }
func (s Session) GoString() string { return s.String() }

// login requests a native client session without storing cookies.
func Login(ctx context.Context, origin, name, password string) (*Session, error) {
	return login(ctx, nil, origin, name, password)
}

func login(ctx context.Context, transport http.RoundTripper, origin, name, password string) (*Session, error) {
	return requestSession(ctx, transport, origin, "/api/login", map[string]string{"name": name, "password": password})
}

var recoveryToken = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return "", errors.New("expected an HTTPS server origin")
	}
	return "https://" + u.Host, nil
}

// recover consumes an admin link and replaces all prior logins.
func Recover(ctx context.Context, origin, link, password string) (*Session, error) {
	return recoverAccount(ctx, nil, origin, link, password)
}

func recoverAccount(ctx context.Context, tr http.RoundTripper, origin, link, password string) (*Session, error) {
	base, err := Origin(origin)
	if err != nil {
		return nil, err
	}
	token, ok := strings.CutPrefix(link, base+"/recover#")
	if !ok || !recoveryToken.MatchString(token) {
		return nil, errors.New("expected a recovery link for this server")
	}
	if n := utf8.RuneCountInString(password); !utf8.ValidString(password) || n < 8 || n > 256 {
		return nil, errors.New("new password must contain 8 to 256 characters")
	}
	return requestSession(ctx, tr, base, "/api/recover", map[string]string{"token": token, "new": password})
}

func requestSession(ctx context.Context, transport http.RoundTripper, origin, path string, fields map[string]string) (*Session, error) {
	base, err := Origin(origin)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid login request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kallisti-Session", "token")
	client := sessionClient(transport)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("authentication request failed, outcome unknown")
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errors.New("sign-in refused, check your account and password")
	case http.StatusTooManyRequests:
		return nil, errors.New("too many attempts, try again later")
	case http.StatusNotFound:
		if path == "/api/recover" {
			return nil, errors.New("recovery link unavailable, request a fresh link from an admin")
		}
		return nil, errors.New("login endpoint unavailable")
	default:
		return nil, fmt.Errorf("authentication failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Name, Token string
		Mumble      bool
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &result) != nil || strings.TrimSpace(result.Name) == "" {
		return nil, errors.New("invalid login response")
	}
	if path == "/api/login" && result.Mumble && result.Token == "" {
		return nil, errors.New("this login matched only a Mumble registration. Sign in with a Kallisti web account that has a password")
	}
	if result.Mumble || strings.TrimSpace(result.Token) == "" {
		return nil, errors.New("invalid login response")
	}
	return &Session{Name: result.Name, token: result.Token, origin: base, client: client}, nil
}

// logout revokes this login on the server, including its open sockets.
func (s *Session) Logout(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.origin+"/api/logout", bytes.NewBufferString("{}"))
	if err != nil || s.token == "" {
		return errors.New("invalid session")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("logout transport failed")
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("logout failed (HTTP %d)", resp.StatusCode)
	}
	s.token = ""
	return nil
}

func sessionClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
