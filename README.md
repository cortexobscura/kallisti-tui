# kallisti-tui

A Go terminal client in early development for [Kallisti](https://github.com/kallisti-chat/kallisti). The first executable signs in, lists accessible text channels and signs out. It can also reset a password using a one-time administrator link. The interactive inbox is still planned.

**Open a terminal, find who needs an answer, reply as yourself, and get back to work.** The goal is for people who live in a shell to use the TUI as their primary Kallisti client for everyday text and voice conversations.

Voice is a core feature. The first release focuses on text while preserving voice sessions on other devices. General-purpose Mumble client support is out of scope.

## Try the terminal client

Use a trusted interactive terminal, Go 1.27.4 or newer and an existing password account on a built-in Kallisti server. Replace the example origin with your server. Over SSH, allocate a terminal with `ssh -t`.

```sh
make build
./bin/kallisti-tui login https://chat.example.org
```

Check the displayed server before entering your account name and hidden password. The client connects briefly with mute and deafen enabled, prints the available channels and revokes this login on exit. Server policy can restore an old voice channel before mute takes effect. While connected, this session may pause mobile push. Account and channel names can remain in terminal scrollback.

### Recover an existing account

**Recovery changes the password and ends all existing sessions.** Request a fresh recovery link from your server administrator. Run the command with the server origin alone.

```sh
./bin/kallisti-tui recover https://chat.example.org
```

Paste the full link into the hidden prompt, then enter the new password twice (8–256 characters). The link must match the exact server origin. Successful recovery logs out the replacement session without opening chat. Use `login` to reconnect. If a request times out, try signing in with the new password before asking for another link. If logout is unconfirmed, review active sessions on the server.

The client keeps credentials in memory. Never pass a password or recovery link on the command line. Press Ctrl+C at a prompt to cancel. Signup, guest accounts, federated sign-in and QR pairing are outside this version.

## What a session should feel like

You return to 180 messages across twelve channels. Two people need you. Open the inbox, jump to the first mention with a few lines of context, answer it, then move to the next conversation. The remaining channels stay unread.

```text
work / #builds                                    online   2 new below
 Inbox          | 09:41  sam   the linux build passed
  1  @mia       | ---------- first unread ----------------------------
  1  #builds    | 09:43  sam   @alex can you check freebsd?
                | 09:44  mia   logs are on the runner
 Channels       |
    #general    | Reply to sam in #builds · 09:43
  > #builds     | > checking now_
    #ops        |
                | Enter send   Esc keep draft   Ctrl+K switch
```

- **Start in the inbox.** Group unread DMs and mentions by conversation. Keep ordinary unread channels one key away. Use server counts and show a jump to the first unread message when the exact mention is unknown.
- **Keep your place.** In browse mode use arrows or j/k, r to reply, i to compose, and End to catch up. Incoming messages never pull you out of scrollback. Preserve a draft, reply target and scroll position per conversation in memory.
- **Make sending deliberate.** Show the server, destination and quoted author while composing. Treat pasted text as a draft, including newlines. Escape returns to browsing. Keep an uncertain send visible until confirmed.
- **Fit a split pane.** At narrow widths hide the sidebar and use Ctrl+K for channels, people and actions. Show one conversation at a time. Support plain text, no color, readable timestamps and keyboard help. Never rely on color alone.
- **Leave cleanly.** Provide a disconnect action that retains drafts in memory and stops reconnecting. Explain why staying online can silence push notifications on other devices.

## First release proposal

One built-in Kallisti server, one registered account, channel and DM history, mention counts, replies, synced read positions and recovery from a dropped connection. Render files as labelled references. Add search, reactions and threads after the core session works. Leave voice capture, streaming, moderation and rich previews to existing clients for now.

[Protocol findings and acceptance plan](DESIGN.md) covers the first experiment, including how to avoid disrupting someone already in voice.

## Development

Use Go 1.27.4, Git and Make. Install the same tools as CI and put the Go binary directory on your PATH.

```sh
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
make check
```

GitHub Actions runs five independent jobs on pushes and pull requests. The four local checks are `make build`, `make test` (race detector), `make lint` (formatting, vet and golangci-lint) and `make gosec`. Race tests require a supported platform and a C compiler. Tests use disposable local TLS servers and need no Kallisti credentials.

### Built-in server integration

The fifth job runs the session experiment against [Kallisti c52d1c8](https://github.com/kallisti-chat/kallisti/commit/c52d1c80e15e38c6c28e8d96c4356aef4c663026). To repeat it locally, use a clone containing that commit.

```sh
KALLISTI_SRC=/path/to/kallisti make integration
```

The script extracts the pinned server tree into a temporary directory, copies the client package and test helpers into the server module, and runs the tests with the race detector. This lets the fixture use upstream internal packages. The server module requires Go 1.27.5 and may download its toolchain and dependencies. Both checkouts stay untouched. The fixture uses loopback TLS, an in-memory database, synthetic voice packets and a local push callback.

**Presence matters.** A terminal session can suppress push on other devices. On a server where the root channel permits voice, a sole login can also restore the last voice channel before mute and deafen take effect. See the [session findings](DESIGN.md#session-experiment-results) before using the protocol outside the fixture.
