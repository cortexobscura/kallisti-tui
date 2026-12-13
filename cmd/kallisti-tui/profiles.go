package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/cortexobscura/kallisti-tui/internal/inbox"
	"github.com/cortexobscura/kallisti-tui/internal/profiles"
	"github.com/cortexobscura/kallisti-tui/internal/session"
	"golang.org/x/term"
)

func credentials(ctx context.Context, origin string, input ask) (*session.Session, error) {
	name, err := input("Account: ", false)
	if err != nil {
		return nil, err
	}
	pw, err := input("Password: ", true)
	if err != nil {
		return nil, err
	}
	return session.Login(ctx, origin, name, pw)
}

func showProfiles(out io.Writer, entries map[string]profiles.Profile) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(out, "No profiles. Use profile add NAME HTTPS_URL.")
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		p := entries[name]
		status := "one-shot"
		if p.Key != "" {
			status = "saved login"
		}
		_, _ = fmt.Fprintf(out, "%s  %s  %s\n", name, strconv.QuoteToASCII(p.Origin), status)
	}
}

func profileCommand(ctx context.Context, args []string, out io.Writer, input ask) error {
	store, err := profiles.Open()
	if err != nil {
		return err
	}
	defer func() {
		if store != nil {
			store.Close()
		}
	}()
	entries := store.Entries()
	action := args[0]
	var name string
	switch {
	case action == "profile" && len(args) == 4 && args[1] == "add":
		if err = store.Add(args[2], args[3]); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Added %s. Use login %s to remember a session.\n", args[2], args[2])
		return nil
	case action == "profile" && len(args) == 2 && args[1] == "list":
		showProfiles(out, entries)
		return nil
	case action == "profile" && len(args) == 3 && (args[1] == "remove" || args[1] == "forget"):
		action, name = args[1], args[2]
	case action == "chat" && len(args) == 1:
		showProfiles(out, entries)
		if len(entries) == 0 {
			return nil
		}
		name, err = input("Profile: ", false)
		if err != nil {
			return err
		}
	case (action == "login" || action == "logout" || action == "chat") && len(args) == 2:
		name = args[1]
	default:
		return errors.New(usage)
	}
	p, ok := entries[name]
	if !ok {
		return errors.New("unknown profile, use profile list")
	}
	_, _ = fmt.Fprintf(out, "Profile %s · server %s\n", name, strconv.QuoteToASCII(p.Origin))
	switch action {
	case "remove":
		return store.Remove(name)
	case "forget", "logout":
		if err = store.Logout(ctx, name, action == "forget"); err != nil {
			return err
		}
		if action == "forget" {
			_, _ = fmt.Fprintln(out, "Forgot local login. Review active sessions on the server.")
		} else {
			_, _ = fmt.Fprintln(out, "Signed out. Profile kept.")
		}
		return nil
	case "login":
		if p.Key != "" {
			current, err := p.Restore(name)
			if err != nil {
				return err
			}
			err = current.Verify(ctx)
			if err == nil {
				_, _ = fmt.Fprintf(out, "Already signed in as %s. Use chat %s.\n", strconv.QuoteToASCII(current.Name), name)
				return nil
			}
			if !errors.Is(err, session.ErrRevoked) {
				return err
			}
			if err = store.Logout(ctx, name, true); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "Saved session expired or revoked. Sign in again.")
		}
		_, _ = fmt.Fprintln(out, "Saving this session in the OS keyring. Quit keeps you signed in.")
		login, err := credentials(ctx, p.Origin, input)
		if err != nil {
			return err
		}
		if err = store.Remember(name, login); err != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if login.Logout(cleanup) != nil {
				return errors.Join(err, errors.New("logout unconfirmed, review active server sessions"))
			}
			return err
		}
		_, _ = fmt.Fprintf(out, "Saved login for %s. Use chat %s.\n", strconv.QuoteToASCII(login.Name), name)
		return nil
	}
	store.Close()
	store = nil
	if p.Key == "" {
		_, _ = fmt.Fprintln(out, "One-shot chat. Quit signs out.")
		return run(ctx, []string{"chat", p.Origin}, out, input)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return errors.New("interactive terminal required")
	}
	login, err := p.Restore(name)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Quit keeps this login. Use logout %s to revoke it. Connecting can restore voice presence and pause push.\n", name)
	err = resumeChat(ctx, p.Origin, login)
	if errors.Is(err, session.ErrRevoked) {
		return fmt.Errorf("session expired or revoked, run login %s", name)
	}
	return err
}

func resumeChat(ctx context.Context, origin string, login *session.Session) error {
	if err := login.Verify(ctx); err != nil {
		return err
	}
	chat, err := login.Open(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = chat.Close() }()
	return inbox.Run(ctx, chat, origin, login)
}
