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
	"time"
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
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("expected an HTTPS server origin")
	}
	base := "https://" + u.Host
	body, err := json.Marshal(map[string]string{"name": name, "password": password})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/login", bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid login request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kallisti-Session", "token")
	client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("login transport failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("login failed (HTTP %d)", resp.StatusCode)
	}
	var result struct{ Name, Token string }
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &result) != nil || result.Name == "" || result.Token == "" {
		return nil, errors.New("invalid login response")
	}
	return &Session{Name: result.Name, token: result.Token, origin: base, client: &client}, nil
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
