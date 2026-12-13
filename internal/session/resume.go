package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// bind the token to its original server even if profile metadata changes.
type credential struct {
	Origin string
	Token  string
}

func (s *Session) Remember(put func(string) error) error {
	if s.token == "" {
		return ErrRevoked
	}
	data, err := json.Marshal(credential{s.origin, s.token})
	if err != nil {
		return errors.New("cannot encode login")
	}
	return put(string(data))
}

// restore prepares a client for logout or verification. verify before opening chat.
func Restore(origin, secret string) (*Session, error) {
	base, err := Origin(origin)
	var saved credential
	if err != nil || json.Unmarshal([]byte(secret), &saved) != nil || saved.Origin != base || saved.Token == "" {
		return nil, errors.New("saved login does not match this server or is invalid")
	}
	return &Session{origin: base, token: saved.Token, client: sessionClient(nil)}, nil
}

func (s *Session) Verify(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.origin+"/api/me", nil)
	if err != nil || s.token == "" {
		return errors.New("invalid session")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return ErrDisconnected
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrRevoked
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New("cannot verify saved login")
	}
	var account struct{ Name string }
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &account) != nil || account.Name == "" || len(account.Name) > 256 {
		return errors.New("invalid account response")
	}
	s.Name = account.Name
	return nil
}
