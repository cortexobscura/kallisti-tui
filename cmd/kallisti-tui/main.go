package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cortexobscura/kallisti-tui/internal/audio"
	"github.com/cortexobscura/kallisti-tui/internal/inbox"
	"github.com/cortexobscura/kallisti-tui/internal/session"
	"golang.org/x/term"
)

const usage = `usage: kallisti-tui chat|login|recover https://chat.example.org
       kallisti-tui profile add NAME https://chat.example.org
       kallisti-tui profile list
       kallisti-tui profile remove|forget NAME
       kallisti-tui login|logout NAME
       kallisti-tui chat [NAME]
       kallisti-tui --version

login NAME saves a session in the OS keyring. URL commands are one-shot.
logout revokes a saved session. forget only deletes it locally`

// closing the terminal must still delete opened files and sign out.
func interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGHUP)
}

func main() {
	ctx, stop := interruptible()
	err := run(ctx, os.Args[1:], os.Stdout, prompt)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// restore normal terminal processing before any network operation.
func prompt(label string, hidden bool) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stderr.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return "", errors.New("interactive terminal required")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	tty := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stderr}, label)
	var value string
	if hidden {
		value, err = tty.ReadPassword(label)
	} else {
		value, err = tty.ReadLine()
	}
	if restore := term.Restore(fd, state); restore != nil {
		return "", restore
	}
	if err != nil || value == "" {
		return "", errors.New("input canceled")
	}
	return value, nil
}

// the go toolchain stamps the version tag and commit of the checkout.
func version(info *debug.BuildInfo) string {
	number, commit := info.Main.Version, "unknown"
	if number == "" {
		number = "(devel)"
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			commit = setting.Value
		}
	}
	return fmt.Sprintf("kallisti-tui %s commit %s %s %s/%s", number, commit, info.GoVersion, runtime.GOOS, runtime.GOARCH)
}

type ask func(string, bool) (string, error)

func run(ctx context.Context, args []string, out io.Writer, input ask) (err error) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err = fmt.Fprintln(out, usage)
		return err
	}
	if len(args) == 1 && args[0] == "--version" {
		info, ok := debug.ReadBuildInfo()
		if !ok {
			return errors.New("build information unavailable")
		}
		voice := "voice codec loaded (libopus)"
		if e := audio.Available(); e != nil {
			voice = e.Error()
		}
		_, err = fmt.Fprintf(out, "%s\n%s\n", version(info), voice)
		return err
	}
	if len(args) > 0 && (args[0] == "profile" || args[0] == "logout" || (args[0] == "chat" && len(args) == 1) || (len(args) == 2 && (args[0] == "chat" || args[0] == "login") && !strings.Contains(args[1], ":"))) {
		return profileCommand(ctx, args, out, input)
	}
	if len(args) != 2 || (args[0] != "chat" && args[0] != "login" && args[0] != "recover") {
		return errors.New(usage)
	}
	origin, err := session.Origin(args[1])
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "Server", strconv.QuoteToASCII(origin))
	var s *session.Session
	if args[0] == "recover" {
		_, _ = fmt.Fprintln(out, "Recovery replaces your password and signs out all devices.")
		link, e := input("Recovery link (hidden): ", true)
		if e != nil {
			return e
		}
		pw, e := input("New password: ", true)
		if e != nil {
			return e
		}
		again, e := input("Confirm new password: ", true)
		if e != nil {
			return e
		}
		if pw != again {
			return errors.New("passwords do not match")
		}
		s, err = session.Recover(ctx, origin, link, pw)
	} else {
		_, _ = fmt.Fprintln(out, "Connecting can restore a voice channel and pause push notifications.")
		s, err = credentials(ctx, origin, input)
	}
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := s.Logout(cleanup); e != nil {
			err = errors.Join(err, errors.New("logout unconfirmed, review active sessions on the server"))
			return
		}
		_, _ = fmt.Fprintln(out, "Signed out.")
	}()
	if args[0] == "recover" {
		_, _ = fmt.Fprintln(out, "Password reset. Sign in with the new password.")
		return nil
	}
	chat, err := s.Open(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = chat.Close() }()
	if args[0] == "chat" {
		return inbox.Run(ctx, chat, origin, s)
	}
	_, _ = fmt.Fprintf(out, "Signed in as %s. Available channels: %d\n", strconv.QuoteToASCII(s.Name), len(chat.Channels))
	for _, ch := range chat.Channels {
		_, _ = fmt.Fprintln(out, strconv.QuoteToASCII(ch.Name))
	}
	return nil
}
