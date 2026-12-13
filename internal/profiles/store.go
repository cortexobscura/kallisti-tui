package profiles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"

	"github.com/cortexobscura/kallisti-tui/internal/session"
	"github.com/gofrs/flock"
	"github.com/zalando/go-keyring"
)

const service = "kallisti-tui"
const filename = "profiles.json"

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
var validID = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)
var ErrKeyring = errors.New("OS keyring unavailable or locked, use chat with the HTTPS URL for a one-shot login")

type Profile struct {
	Origin string `json:"origin"`
	Key    string `json:"key,omitempty"`
}

type Store struct {
	root    *os.Root
	lock    *flock.Flock
	entries map[string]Profile
}

// hold the metadata lock only during profile operations, never while chatting.
func Open() (*Store, error) {
	s, err := lockedStore()
	if err != nil {
		return nil, err
	}
	if err = s.load(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func lockedStore() (*Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, service)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{root: root, lock: flock.New(filepath.Join(dir, "profiles.lock")), entries: make(map[string]Profile)}
	if ok, err := s.lock.TryLock(); err != nil || !ok {
		s.Close()
		return nil, errors.New("profile store locked or unavailable")
	}
	return s, nil
}
func (s *Store) Close() {
	_ = s.lock.Close()
	_ = s.root.Close()
}

func (s *Store) load() error {
	f, err := s.root.Open(filename)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	invalid := errors.New("invalid profile configuration")
	if err != nil || len(b) >= 1<<20 || json.Unmarshal(b, &s.entries) != nil || s.entries == nil {
		return invalid
	}
	for name, p := range s.entries {
		origin, err := session.Origin(p.Origin)
		if !validName.MatchString(name) || err != nil || origin != p.Origin || (p.Key != "" && !validID.MatchString(p.Key)) {
			return invalid
		}
	}
	return nil
}

func (s *Store) save() error {
	return s.write(filename, s.entries)
}

func (s *Store) write(filename string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(b) >= 1<<20 {
		return errors.New("cannot encode preferences")
	}
	tmp := ".profiles-" + rand.Text()
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = s.root.Remove(tmp) }()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("cannot write preferences")
	}
	return s.root.Rename(tmp, filename)
}

func (s *Store) Entries() map[string]Profile { return maps.Clone(s.entries) }

func (s *Store) Add(name, raw string) error {
	if !validName.MatchString(name) {
		return errors.New("use 1–48 letters, digits, underscores or hyphens, starting with a letter or digit")
	}
	if _, ok := s.entries[name]; ok {
		return errors.New("profile already exists")
	}
	origin, err := session.Origin(raw)
	if err != nil {
		return err
	}
	s.entries[name] = Profile{Origin: origin}
	return s.save()
}

func (s *Store) Remove(name string) error {
	if s.entries[name].Key != "" {
		return errors.New("log out before removing a saved profile")
	}
	delete(s.entries, name)
	return s.save()
}

// the keyring lookup includes the alias and server as well as a random id.
// editing a profile must never redirect its bearer credential.
func (p Profile) account(name string) string { return name + "@" + p.Origin + "/" + p.Key }

func (s *Store) Remember(name string, login *session.Session) error {
	p := s.entries[name]
	if p.Key != "" {
		return errors.New("log out before replacing a login")
	}
	p.Key = rand.Text()
	account := p.account(name)
	err := login.Remember(func(value string) error { return keyring.Set(service, account, value) })
	if err != nil {
		return ErrKeyring
	}
	s.entries[name] = p
	if err = s.save(); err != nil {
		_ = keyring.Delete(service, account)
		return err
	}
	return nil
}

func (p Profile) Restore(name string) (*session.Session, error) {
	value, err := keyring.Get(service, p.account(name))
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, errors.New("saved login missing, use profile forget and review active server sessions")
	}
	if err != nil {
		return nil, ErrKeyring
	}
	return session.Restore(p.Origin, value)
}

func (s *Store) Logout(ctx context.Context, name string, localOnly bool) error {
	p := s.entries[name]
	if p.Key == "" {
		return errors.New("profile has no saved login")
	}
	if !localOnly {
		login, err := p.Restore(name)
		if err != nil {
			return err
		}
		if err = login.Logout(ctx); err != nil {
			return errors.New("logout unconfirmed, saved login retained for retry")
		}
	}
	if err := keyring.Delete(service, p.account(name)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("cannot delete keyring entry, retry when unlocked")
	}
	p.Key = ""
	s.entries[name] = p
	return s.save()
}

// blocks reads or updates one name under the same short lock as profile edits.
func Blocks(origin, account, name string, hide bool) (map[string]bool, error) {
	s, err := lockedStore()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	path := fmt.Sprintf("blocks-%x.json", sha256.Sum256([]byte(origin+"\x00"+account)))
	list := map[string]bool{}
	f, err := s.root.Open(path)
	if err == nil {
		defer func() { _ = f.Close() }()
		data, err := io.ReadAll(io.LimitReader(f, 1<<20))
		if err != nil || len(data) >= 1<<20 || json.Unmarshal(data, &list) != nil || list == nil {
			return nil, errors.New("invalid local block list")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if name != "" {
		if hide {
			list[name] = true
		} else {
			delete(list, name)
		}
		return list, s.write(path, list)
	}
	return list, nil
}
