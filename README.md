# kallisti-tui

A Go terminal client in early development for [Kallisti](https://github.com/kallisti-chat/kallisti). Use the keyboard to catch up on mentions, browse text channels and direct messages, and reply as yourself. The client also supports standalone password recovery.

**Open a terminal, find who needs an answer, reply as yourself, and get back to work.** The goal is for people who live in a shell to use the TUI as their primary Kallisti client for everyday text and voice conversations.

Press **Ctrl+V** to join voice. You start muted and can keep typing while you listen. Opening text conversations leaves voice on your other device. General-purpose Mumble client support is out of scope.

The client uses Kallisti’s web protocol. HTTPS handles accounts. The authenticated `/ws` connection carries JSON chat events and binary Mumble frames. User messages appear under your own account. Pull requests test a pinned server revision. A [nightly compatibility run](https://github.com/cortexobscura/kallisti-tui/actions/workflows/upstream.yml) checks the same fixture against Kallisti’s latest `main`.

## Try the terminal client

Use a trusted interactive terminal, Go 1.27.4 or newer and an existing password account on a built-in Kallisti server. Replace the example origin with your server. Over SSH, allocate a terminal with `ssh -t`.

```sh
make build
./bin/kallisti-tui chat https://chat.example.org
```

Check the displayed server before entering your account name and hidden password. Use `chat` for the interactive inbox. For a quick connection check, `./bin/kallisti-tui login https://chat.example.org` lists channels and signs out. Both commands request mute and deafen and attempt to revoke their login on exit. Server policy can restore an old voice channel before mute takes effect. While connected, this session may pause mobile push. Account and channel names can remain in terminal scrollback.

### Server profiles and persistent login

Create a profile once. A profile gives an HTTPS server a short name. You can use different names for separate accounts on the same server.

```sh
./bin/kallisti-tui profile add work https://chat.example.org
./bin/kallisti-tui login work
./bin/kallisti-tui chat work
```

**Only `login work` saves a session.** Check the server shown before entering your password. The OS keyring holds the session token. The client never saves your password. Quit with **q** or **Ctrl+C** and run `chat work` to return without typing credentials. Use `chat` alone to pick a profile by name. A saved login never restarts your audio devices.

| Command | Result |
| --- | --- |
| `profile list` | Show names, origins and whether a login is saved locally |
| `chat work` without a saved login | Prompt for a one-shot login and sign out on exit |
| `login work` | Check an existing login or prompt if it expired or was revoked |
| `logout work` | Revoke the session, remove its keyring entry and keep the profile |
| `profile forget work` | Delete only the local credential. The server session may remain valid |
| `profile remove work` | Delete a signed-out profile |

The pinned server issues 30-day sessions. Run `login work` again when one expires. If logout fails to reach the server, retry it later. Use `profile forget` only if you accept losing local access to that session, then review active sessions on the server.

Profile metadata lives in `kallisti-tui/profiles.json` under your user configuration directory (normally `~/.config` on Linux). The keyring is on the machine running the client. On Linux, saving a login requires an unlocked Secret Service keyring. On shared machines or over SSH, skip the login step and use a signed-out profile or `chat https://chat.example.org` for a one-shot session. There is no plaintext token fallback.

### Recover an existing account

**Recovery changes the password and ends all existing sessions.** Request a fresh recovery link from your server administrator. Run the command with the server origin alone.

```sh
./bin/kallisti-tui recover https://chat.example.org
```

Paste the full link into the hidden prompt, then enter the new password twice (8–256 characters). The link must match the exact server origin. Successful recovery logs out the replacement session without opening chat. Use `login` to reconnect. If a request times out, try signing in with the new password before asking for another link. If logout is unconfirmed, review active sessions on the server.

Recovery never saves its replacement session. Never pass a password or recovery link on the command line. Press Ctrl+C at a prompt to cancel. Signup, guest accounts, federated sign-in and QR pairing are outside this version.

## Keyboard inbox

Start with unread direct messages and mentions, followed by other unread conversations. `@N` shows the server’s mention count (every incoming DM counts), `•` marks unread activity and `~` means you have a draft. Opening a conversation leaves the server read mark alone.

| Where | Key | Action |
| --- | --- | --- |
| Inbox or history | ↑ ↓ or k j | Select a conversation or message |
| Inbox | / | Search conversations and registered people |
| Inbox | Enter | Open the conversation and start typing immediately |
| Inbox, history or composer | Ctrl+K | Filter conversations and registered people by name, then Enter to open a chat or start a DM |
| Inbox, history or composer | Ctrl+F | Search message text across accessible chats and DMs |
| History | t | Open or start a thread on the selected channel message |
| History | g | Go to the quoted message in a reply |
| History | + | Choose a reaction or type an emoji |
| History | e | Edit your own message |
| History | x | Review your own message before deleting it |
| History | ↑ at the top | Fetch older messages while keeping the selection in place |
| History | Home / End | Jump to the first or last loaded message |
| History | PgUp / PgDn | Scroll within a long message |
| History | m | Mark through the selected message as read across devices |
| History | i or r | Resume a draft or reply to the selected message |
| Composer | Ctrl+A / Ctrl+X | Upload a file / remove the last attachment from this draft |
| History | o / s | Browse attachments / save directly |
| Composer | Enter / Ctrl+J | Send / insert a newline |
| Composer | ← → or Home / End | Move within the draft |
| Composer | Ctrl+R / Ctrl+U | Remove the reply target / clear the text and reply, keeping attachments |
| Composer | Esc | Keep the draft and switch to history for j/k navigation |
| History or search | Esc | Go back |
| Inbox or history | ? / q | Help / quit |
| Chat | Ctrl+V | Open the voice panel without losing the draft |
| Anywhere | Ctrl+G | Mute a live microphone or cancel a pending unmute |
| Chat views | /quit then Enter | Quit the client. Esc cancels the command |
| Anywhere | Ctrl+C | Quit (saved logins remain active) |

Type **`/quit`** and press **Enter** to exit from the inbox, history, composer, search, help, voice panel or reconnect screen. Start at an empty prompt. If you already have a draft, use **Ctrl+K** first to avoid appending to it. Quitting discards in-memory drafts and stops audio. Saved logins remain active. Ordinary `/` searches still work. Type `//quit` in an empty composer to write the literal message `/quit`. Bracketed paste never runs a command.

Opening a channel or DM focuses the composer. You can type while history loads. If history is still loading, press Enter again once it arrives to send. After sending, wait for confirmation before typing the next message. Esc switches to history and a second Esc returns to the inbox. Reconnected conversations open in history mode for review.

Use a terminal with bracketed paste for multiline input. The composer shows line breaks as `↵` and waits for Enter to send. The server limit is 2,000 characters. A send stays pending until acknowledged. A refused send keeps its draft. Drafts stay in memory until you exit or lose access to their conversation.

The sidebar appears at 82 columns. In narrower panes use Esc for the inbox and Ctrl+K to switch. Set `NO_COLOR=1` for plain text.

### Files and media

1. Press **Ctrl+A** in the composer. Type a directory and part of a filename. For example, `~/Downloads/fun` can find `~/Downloads/trips/Fun day.jpg`. Use **↑/↓** to highlight a match and **Tab** to fill in its path or enter a directory. Press **Enter** on the completed path to upload to the server. You can also paste an exact path and press **Enter**.
2. Repeat to attach more files up to the server limit. **Ctrl+X** removes the most recent attachment from the draft. Removing it does not retract the uploaded bytes. The server manages unused uploads.
3. Add optional text and press **Enter** to send. Documents, pictures, video and audio use the same uploader in channels, DMs and threads.
4. Press **Esc** to browse history, select a message and press **o**. Use the arrow keys to choose an attachment. Only **Enter** starts a preview or playback. **Esc** stops it and returns to history with your draft intact.
5. Press **s** in the viewer or history to save, including when preview fails. Use **↑/↓** to choose a file, type a new destination path and press **Enter**. **Esc** cancels.

| Attachment | What opens on Enter |
| --- | --- |
| UTF-8 text up to 256 KiB | Scroll with **j/k**, **PgUp/PgDn** or **Home/End**. |
| JPEG, PNG or GIF up to 16 MiB | A terminal preview using color blocks or plain shading. GIF shows the first frame. Images must fit 16 million pixels and 16,384 pixels per side. |
| MP3, M4A, Ogg audio, WAV, FLAC, MP4 video or WebM video up to 256 MiB | The optional **mpv** player handles supported codecs. Playback starts after download. |

**Over SSH**, previews appear in your terminal. Uploads, saves and mpv run on the machine running the TUI. Audio needs an output there and video needs an X11 or Wayland display. For local playback, save on the remote host and copy the file to your device. Open only media you trust.

**Before sending**, Ctrl+X detaches the last file and keeps the text. **After sending**, selecting your message in history and pressing **x** then **y** deletes the whole message and its attachments.

The picker lists the current directory until you type a filename fragment. It then searches subdirectories for those letters in order, ignoring case. It skips hidden entries and symlinks, limits each search to 20,000 entries and lists only the top level at `/`. Narrow the directory if you reach the limit.

Paths are on the machine running the TUI, including over SSH. Use a relative path, an absolute path or `~/`. Enter spaces literally, without shell quotes. Uploads require a nonempty regular file within the server’s size limit. The final path component cannot be a symlink. Transfers have a two-minute timeout. Downloads require an existing directory on a filesystem with hard links. Existing files are never overwritten.

### Replies and threads

Press **Esc** to browse and **j/k** to select a message. Press **r** to quote it in the same conversation. **Ctrl+R** removes the quote and keeps your text. On a reply, **g** selects the original without moving the read marker. For older quotes, repeat **g** to load one earlier page at a time.

Press **t** on a channel message to open its thread. If there is none, enter a name (1–100 characters) and press **Enter**. The original stays above the discussion. Type immediately, or use **Esc** to browse and **r** to quote a thread message. **Esc** from thread history returns to the parent channel. Each conversation keeps its own draft.

Kallisti follows threads you start, write in or are mentioned in. Followed threads appear in the inbox. Use **Ctrl+K** to find other active threads by name. Archived threads can also be opened from their original messages or message search. Sending a message reopens an archived thread. DMs and threads support replies only. Thread administration and a dedicated archive browser are outside this release.

### Message actions

Press **Esc** from the composer to browse history, then use **j/k** to select a message. Your unsent draft stays in its conversation.

- Press **+** and use the arrows to cycle through existing reactions and common emoji. You can also paste an emoji or type a server emoji such as `:party:`. The prompt shows **Add** or **Remove**. Press **Enter** to apply it. Counts update as people react.
- Press **e** to edit your own text. **Ctrl+U** clears the edit, **Ctrl+J** adds a line, **Enter** submits and **Esc** cancels. Editing keeps existing attachments. Polls and stickers cannot be edited.
- Press **x** to review a deletion. Only **y** confirms. **n** or **Esc** cancels. Deleting a message also removes its attachments.

The timeline waits for the server to confirm each change. Dismissing a pending action does not undo the request. If confirmation times out, check the message before trying again.

### Message search

Press **Ctrl+F**, type up to 200 characters and press **Enter**. The server returns up to 25 matches. Use **↑/↓** to select a result and **PgUp/PgDn** to read its preview. **Enter** opens the selected message in history without marking it read. For older matches, each Enter loads one more history page until the message is reached. Thread hits open in their own history, including archived threads when the server supplies their details. Unavailable conversations are preview-only.

**Ctrl+U** clears the search. **Esc** returns to your previous view. Use **/** in the inbox to find conversations and people by name.

### Voice

Audio runs on the machine running the TUI. **Over SSH, the input and output belong to the remote host.** Check the devices before unmuting. A headset helps prevent echo. Voice requires a cgo build with a C compiler and the Opus runtime (Debian/Ubuntu `libopus0`, macOS Homebrew `opus`, FreeBSD `opus`). Linux uses PulseAudio or ALSA, macOS uses Core Audio and FreeBSD uses PulseAudio or OSS. For a text-only binary, run `CGO_ENABLED=0 make build`.

1. Press **Ctrl+V**. Before joining, cycle through inputs with **i** and outputs with **o**, or leave both at the system default.
2. Select a room with **j/k** or the arrows and press **Enter**. Read the prompt and press **y** to join muted or **n** to cancel. Taking voice here can disconnect voice on another device.
3. Press **m** to unmute. **MIC LIVE** means the microphone is capturing, even with the panel closed. **listening** means voice detection is waiting and **sending** means the microphone is producing outgoing audio. Press **Ctrl+G** to mute immediately. **d** deafens and mutes. Press **d** again to listen with the mic still muted.
4. A dot marks incoming audio. Select a person and use **+** or **-** to adjust local volume from 0 to 200%. **Esc** returns to chat while voice continues.
5. Press **l** in the panel to stop audio. Leave before switching rooms or devices. On servers with a lobby, leaving moves you there. When root permits voice, you remain visible in the room with mute and deafen requested. Quit to disconnect.

If playback cannot open, the client stays in text chat without requesting a transfer. If the microphone fails to open, you can keep listening. Rapid control changes can hit the server’s rate limit. After a five-second confirmation timeout, local audio shuts down. Open the panel to join again. Reconnecting never restarts audio.

#### Voice detection and noise suppression

**Voice detection is on by default.** The microphone opens only after you unmute. While unmuted, sound above −45 dBFS can trigger transmission. The client includes up to 40 ms of preceding audio to preserve word beginnings and keeps sending for 300 ms through quiet pauses. This can pick up background sounds. Use **Ctrl+G** for privacy.

Open **Ctrl+V** and change these settings before joining or while muted. Settings last for the current connection.

| Key | Effect |
| --- | --- |
| `a` | Switch between voice detection and continuous transmission while unmuted |
| `[` / `]` | Lower the threshold to catch quiet speech or raise it to reject more background sounds, in 5 dB steps |
| `n` | Toggle local RNNoise filtering. In detection mode the filter also checks for speech |

Noise suppression starts off and requires the optional RNNoise shared library on the machine running the client. If it is unavailable, the panel reports that and leaves it off. If words are clipped, try **[** while muted, then unmute and try again. Compare with continuous mode and RNNoise off to isolate the cause. A headset still helps with echo.

#### Checking choppy playback

Open **Ctrl+V** while listening. Playback starts with a 60 ms cushion and can increase it to 140 ms when restarting after uneven arrivals. The panel shows four measurements.

| Reading | Meaning |
| --- | --- |
| Jitter | Smoothed variation in packet timing, in milliseconds |
| Queue | Milliseconds waiting to play, including any startup delay |
| Underruns | Times a continuing stream resumed after running out of audio |
| Drops | Packets the mixer rejected, including duplicates and buffer overflow |

Jitter and queue show the highest current values across active speakers. Counters reset when you rejoin. If you hear gaps, note which counters rose, whether you were scrolling or typing, and how the same speaker sounds on desktop. A quiet room can show zero queue without a playback problem.

### Interrupted chats

When the connection drops or the server requests a refresh, the inbox hides previous content and reconnects using the existing login. The client waits 1, 2, 4, 8 and 16 seconds between attempts. After five failures press **R** to try again or **q** to quit. A revoked session ends the client. Sign in again to continue.

The inbox reloads channels, DMs, unread counts and the active conversation from the server. Scroll position resets. Press **i** to resume a draft in a conversation you can still access. If the original reply target is outside the loaded page, load older history or use Ctrl+R in the composer to detach it.

**Unconfirmed sends never retry automatically.** Check the refreshed history first. If the message arrived, press **D** to discard the local draft. This leaves the server copy alone. If it did not arrive, press **R** in that conversation to retry with the same message identifier. Retry requires a loaded reply target and expires after 23 hours. A deleted message can be posted again if retried.

[Protocol findings and acceptance plan](DESIGN.md) covers session behavior and its effect on voice and push.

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

The script extracts the selected server tree into a temporary directory, copies the client package and test helpers into the server module, and runs the tests with the race detector. This lets the fixture use upstream internal packages. The server module requires Go 1.27.5 and may download its toolchain and dependencies. Both checkouts stay untouched. The fixture uses loopback TLS, an in-memory database, synthetic voice packets and a local push callback.

**Presence matters.** A terminal session can suppress push on other devices. On a server where the root channel permits voice, a sole login can also restore the last voice channel before mute and deafen take effect. See the [session findings](DESIGN.md#session-experiment-results) before using the protocol outside the fixture.

### Nightly upstream compatibility

The [Upstream compatibility workflow](.github/workflows/upstream.yml) runs daily at **06:17 UTC** and supports **Run workflow** in GitHub Actions. Its summary links the exact TUI and Kallisti commits. A failure leaves the PR checks and server pin unchanged.

To test upstream locally, use a trusted checkout. The fixture executes code from the selected server revision. Fetching the branch leaves the working tree alone.

```sh
export KALLISTI_SRC=/path/to/kallisti
git -C "$KALLISTI_SRC" fetch https://github.com/kallisti-chat/kallisti.git main
KALLISTI_REV="$(git -C "$KALLISTI_SRC" rev-parse FETCH_HEAD)" make integration
```

To reproduce a failure, check out the TUI revision in the summary and substitute the full upstream commit SHA for the value of `KALLISTI_REV`. Fetch that commit if the clone is shallow. Run `make integration` with `KALLISTI_REV` unset for the pinned baseline. Check the first failed step and test output. A missing test or a change to upstream test helpers can break the fixture even when clients still connect.
