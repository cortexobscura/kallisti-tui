# kallisti-tui

[![Build on main](https://img.shields.io/github/check-runs/cortexobscura/kallisti-tui/main?nameFilter=build&label=build)][main-ci]
[![Race and CGO-disabled tests on main](https://img.shields.io/github/check-runs/cortexobscura/kallisti-tui/main?nameFilter=test&label=tests)][main-ci]
[![gosec security scan on main](https://img.shields.io/github/check-runs/cortexobscura/kallisti-tui/main?nameFilter=gosec&label=gosec)][main-ci]
[![Formatting, vet and lint on main](https://img.shields.io/github/check-runs/cortexobscura/kallisti-tui/main?nameFilter=lint&label=lint)][main-ci]
[![Pinned Kallisti integration tests on main](https://img.shields.io/github/check-runs/cortexobscura/kallisti-tui/main?nameFilter=integration&label=integration)][main-ci]

[main-ci]: https://github.com/cortexobscura/kallisti-tui/actions/workflows/check.yml?query=branch%3Amain

**Text and voice chat for [Kallisti](https://kallisti.chat/), right in your terminal.** Sign in with your own account, catch up on mentions, reply in a thread and keep typing while you listen to a voice room.

[Install](#install) · [Quick start](#quick-start) · [Profiles](#server-profiles-and-persistent-login) · [Keys](#keyboard-inbox) · [Media](#files-and-media) · [Voice](#voice) · [Reconnect](#interrupted-chats) · [Development](#development)

## What works today

- **Catch up.** Jump between channels, DMs and followed threads. [Search messages](#message-search) across conversations and open a result without marking it read.
- **Respond.** [Quote a message or start a thread](#replies-and-threads), [react, edit or delete](#message-actions), and keep a separate draft in each conversation while the client is running.
- **Share files.** Find local files by typing part of a name. Read text in the terminal, open pictures, audio and video in the default program of your system, or save the original.
- **Talk and listen.** Join muted, choose audio devices, adjust individual speaker volume and optionally filter microphone noise. Voice starts only after you confirm a join.
- **Return to a conversation.** Save a login in the OS keyring or use a one-shot session. After a disconnect, review unconfirmed messages before retrying.

The client is in active development for [Kallisti servers](https://github.com/kallisti-chat/kallisti). It uses Kallisti’s web protocol for chat and voice and cannot connect directly to a standalone Mumble server.

## Install

Published versions are on the [releases page](https://github.com/cortexobscura/kallisti-tui/releases). Each archive holds one program with voice support, so you need no Go toolchain.

| Your system | Archive ends in |
| --- | --- |
| Debian 12 or newer, Arch Linux and similar, x86-64 | `linux-x86_64-glibc.tar.gz` |
| Alpine Linux, x86-64 | `linux-x86_64-musl.tar.gz` |
| macOS 13 or newer, Apple Silicon | `macos-arm64.tar.gz` |
| macOS 13 or newer, Intel | `macos-x86_64.tar.gz` |

Set the version and platform, then download the archive and its checksum:

```sh
version=v0.1.0-rc.1
platform=linux-x86_64-glibc
name=kallisti-tui-$version-$platform
curl -fLO "https://github.com/cortexobscura/kallisti-tui/releases/download/$version/$name.tar.gz"
curl -fLO "https://github.com/cortexobscura/kallisti-tui/releases/download/$version/SHA256SUMS"
grep "$name" SHA256SUMS | sha256sum -c -
```

On macOS, use `shasum -a 256 -c -` in place of `sha256sum -c -`. Continue only if the check prints `OK`:

```sh
tar -xzf "$name.tar.gz"
"./$name/kallisti-tui" --version
```

This prints the version and commit, and whether voice found Opus. Move `kallisti-tui` to a directory in your `PATH`, such as `~/.local/bin`. The commands below then work with `kallisti-tui` in place of `./bin/kallisti-tui`.

**For voice, install Opus.** The program looks for it when it runs. Everything else works without it.

| System | Command |
| --- | --- |
| Debian | `sudo apt install libopus0 libasound2` for ALSA, or `libpulse0` in place of `libasound2` for PulseAudio or PipeWire |
| Arch Linux | `sudo pacman -S opus alsa-lib`, or `libpulse` in place of `alsa-lib` |
| Alpine | `sudo apk add opus alsa-lib`, or `libpulse` in place of `alsa-lib` |
| macOS | `brew install opus` |

**macOS blocks the program if you download it with a browser.** The archives are not signed with an Apple developer certificate or notarized, so macOS says it cannot verify the developer. After the checksum matches, remove the quarantine mark with `xattr -d com.apple.quarantine "./$name/kallisti-tui"`. Downloads with `curl` normally have no mark, and `xattr` then reports that there is no such attribute.

## Quick start

These steps build from source. With an [installed release](#install), go straight to `kallisti-tui chat https://chat.example.org`.


You need Git, Make, Go 1.27.5 or newer, a trusted interactive terminal and an existing password account on a Kallisti server with built-in authentication. Use your server’s HTTPS origin in place of `https://chat.example.org`.

```sh
git clone https://github.com/cortexobscura/kallisti-tui.git
cd kallisti-tui
make build
./bin/kallisti-tui chat https://chat.example.org
```

Check the displayed server before entering your account name and password. The password prompt hides your input. This command opens the inbox for one session and attempts to sign out on exit.

If the server recognizes only a Mumble registration, sign in with the account name and password you use on the Kallisti website. If you need a web account, create one there or ask the server administrator. The client saves nothing and opens no voice connection for a Mumble-only login.

| If you want to… | What you need |
| --- | --- |
| Use chat without compiling voice support | Run `CGO_ENABLED=0 make build` instead of `make build`. File transfers and previews still work. |
| Join voice rooms | Build with cgo and a C compiler. Install the [Opus runtime](#voice) on the machine running the client. |
| Open pictures, audio or video in the default program | A local macOS desktop, or Linux or FreeBSD with `xdg-open` (package xdg-utils) and an X11 or Wayland display. |
| Connect over SSH | Allocate a terminal with `ssh -t`. File paths, the keyring and audio devices belong to the remote host. |

### Your first conversation

1. Use **↑/↓** and **Enter** to open a conversation, or **Ctrl+K** to find a person or channel by name.
2. Type a message and press **Enter** to send. To read first, press **Esc** and move through history with **j/k**. Typing or moving with the newest message in view [marks the chat as read](#keyboard-inbox).
3. Press **r** to quote the selected message or **i** to resume your draft. Press **?** in history or the inbox for help.
4. Press **Ctrl+C** to quit. Unsent drafts disappear when you exit.

**Choosing a login command.** `chat https://chat.example.org` opens the inbox. `login https://chat.example.org` lists channels and signs out. Both are one-shot commands. To pick a configured profile, run `./bin/kallisti-tui chat` without a URL.

**Presence and privacy.** Both commands request mute and deafen. Server policy can restore an old voice channel before mute takes effect. Opening text chat leaves voice on your other device, but joining voice here can take it over. While connected, this session may pause mobile push. Account and channel names can remain in terminal scrollback.

### Server profiles and persistent login

Create a profile once. A profile gives an HTTPS server a short name. You can use different names for separate accounts on the same server.

```sh
./bin/kallisti-tui profile add work https://chat.example.org
./bin/kallisti-tui login work
./bin/kallisti-tui chat work
```

**Only `login` with a profile name saves a session.** Check the server shown before entering your password. The OS keyring holds the session token. The client never saves your password. Quit with **q** or **Ctrl+C** and run `chat work` to return without typing credentials. Use `chat` alone to pick a profile by name. A saved login never restarts your audio devices.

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

Start with unread direct messages and mentions, followed by other unread conversations. `@N` shows the server’s mention count (every incoming DM counts), `•` marks unread activity and `~` means you have a draft. Marks sit beside the name and unread rows are highlighted, without opening anything first. `↑ N unread` and `↓ N unread` count unread conversations outside the visible part of the list. Below 82 columns an open conversation hides the list, so its header counts what is unread elsewhere: `3 unread · @1` means three other conversations with one mention or direct message among them. When that would cut the name, it shortens to `•3 @1`.

**Reading marks a conversation as read.** Opening one does not. Once the end of its newest message is on screen, the next key that types in the composer, or selects or scrolls in the history, marks everything as read across your devices. This includes unread messages further up. Sending an answer jumps to the end, and opening a [search result](#message-search) can land close to it. If that skips unread messages you have not seen, nothing is marked until you press **End** or move the selection to the newest message, and then press another such key. A long message counts as seen once all its lines were on screen. A chat left open stays unread until you press such a key. **Esc**, **Enter**, shortcuts that open a panel and keys pressed elsewhere do not count. If the server does not confirm the mark, the chat stays unread and a later key press tries again. To mark only part of a chat, select a message and press **m** while the newest message is out of view, or before any other key that counts. Once the newest message is in view, moving the selection already marks the whole chat. The `── Unread` line stays in place until you open the conversation again, reconnect or answer after reading everything.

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
| History | b | Block or unblock the selected author locally |
| History | v | Reveal or hide spoiler text and file details in the selected message |
| Search preview, attachment viewer or save prompt | Ctrl+Y | Reveal or hide spoilers in the selected result or file |
| History | o / s | Browse attachments / save directly |
| Composer | Enter / Ctrl+J | Send / insert a newline |
| Composer | @ and part of a name | [List matching names](#mentions). ↑ ↓ choose, Tab or Enter insert, Esc closes the list |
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

**Author labels.** Look for `[webhook]`, `[bot]` and `[unverified]` before the name. A webhook can use the same display name as a person. A quote marked `[unknown]` lacks enough information to identify the original author. Open the original message to check it.

Opening a channel or DM focuses the composer. You can type while history loads. If history is still loading, press Enter again once it arrives to send. After sending, wait for confirmation before typing the next message. Esc switches to history and a second Esc returns to the inbox. Reconnected conversations open in history mode for review.

Use a terminal with bracketed paste for multiline input. The composer shows line breaks as `↵` and waits for Enter to send. The server limit is 2,000 characters. A send stays pending until acknowledged. A refused send keeps the text, attachments and reply in that room. Known restrictions explain why posting failed. If slow mode applies, wait for the countdown to disappear, then press Enter to retry. Nothing sends automatically. Other rooms and threads have independent waits. Drafts stay in memory until you exit or lose access to their conversation.

The sidebar appears at 82 columns. In narrower panes use Esc for the inbox and Ctrl+K to switch. Set `NO_COLOR=1` for plain text.

Spoilers marked with `||` on both sides stay hidden in history, quotes and search. Select the original message and press **v** to read it or edit your own hidden text. Moving away hides it again. For a file marked with the `SPOILER_` prefix, press **Ctrl+Y** in the viewer or save prompt to inspect its details. Only **Enter** opens, plays or saves it. Switching files hides the next spoiler.

### Mentions

Type **@** at the start of a word in a message, reply, thread or direct message. A list of up to eight names opens above the input, and each letter narrows it. Names that start with the typed text come first, then names that contain it. Upper and lower case do not matter. It also opens in the middle of a text, but not inside a word, an email address or a link.

Use **↑/↓** to choose and **Tab** or **Enter** to insert the exact name and a space. While the list is open, **Enter** does not send. **Esc** closes the list for this word and keeps the draft. A second **Esc** leaves the composer as usual. Without a match there is no list, and all keys work as before.

The list has the server members, the authors of the loaded messages and the people online. It leaves out your own name, [blocked](#local-blocks) names and names with control characters. `@everyone` and `@here` appear only if the server lets you manage its text channels, and never in a direct message. If a highlighted person leaves, nothing is highlighted and **Enter** only selects the next name. After you reopen a draft, the list returns with the next key that types or moves the cursor.

### Local blocks

Press **b** in history to hide an author’s messages, files and quoted text. Select a collapsed message and press **b** again to unblock. Search can still return a match with the author and date. Names match without regard to case, so a rename can bypass a block and a reused name inherits it.

The TUI saves blocked names in a private file under its configuration directory per server origin and signed-in account name, including one-shot sessions. Logout leaves preferences in place. Blocks do not sync with the web client, mute voice or change server delivery, push or read marks. Unread dots still reflect activity. Local mentions exclude blocked names. An **@N?** count may include blocked messages until the unread history is loaded.

### Files and media

1. Press **Ctrl+A** in the composer. Type a directory and part of a filename. For example, `~/dow` lists `~/Downloads/`, and `~/Downloads/fun` lists `~/Downloads/Fun day.jpg`. Use **↑/↓** to highlight a match and **Tab** to fill in its path. **Tab** on a directory lists what is inside it, one level deeper. Press **Enter** on the completed path to upload to the server. You can also paste an exact path and press **Enter**. If a search is still running, **Enter** waits for it and then acts as usual. A row you moved to is filled in first, even when a file has exactly the typed path. If the results no longer contain that row, the waiting **Enter** does nothing and you choose again. Editing the path, moving in the list or pressing **Esc** cancels the waiting **Enter**.
2. Repeat to attach more files up to the server limit. **Ctrl+X** removes the most recent attachment from the draft. Removing it does not retract the uploaded bytes. The server manages unused uploads.
3. Add optional text and press **Enter** to send. Documents, pictures, video and audio use the same uploader in channels, DMs and threads.
4. Press **Esc** to browse history, select a message and press **o**. Use the arrow keys to choose an attachment. Only **Enter** fetches and opens a file. **Esc** cancels the fetch and returns to history with your draft intact.
5. Press **s** in the viewer or history to save, including when a file cannot be opened. Use **↑/↓** to choose a file, type a new destination path and press **Enter**. **Esc** cancels.

| Attachment | What opens on Enter |
| --- | --- |
| UTF-8 text up to 256 KiB | Scroll with **j/k**, **PgUp/PgDn** or **Home/End**. |
| JPEG, PNG or GIF up to 16 MiB | The default program of your system. Without a desktop or without `xdg-open`, a terminal preview using color blocks or plain shading. The preview shows the first frame of a GIF and needs an image within 16 million pixels and 16,384 pixels per side. |
| MP3, M4A, Ogg audio, WAV, FLAC, MP4 video or WebM video up to 256 MiB | The default program of your system. Without a desktop, save the file with **s**. |

**On a desktop**, the client fetches the file into a private temporary folder and starts `open` (macOS) or `xdg-open` (Linux, FreeBSD) with its path. You can keep chatting while the program is open. The client opens only the types in this table and only when the start of the file fits the type. This check does not prove that a file is harmless. It deletes the files when it ends, even if your program still shows one, so press **s** for a copy to keep. Some programs keep a copy of their own: Music on macOS can add the file to its library. After a crash, the next start deletes what was left. Each **Enter** makes a new copy, and all copies of one run can hold up to 1 GiB. After that, use **s** or restart the client. Open only media you trust, because the default program decodes it with your rights.

**Over SSH**, text and pictures appear in your terminal. Audio and video need a desktop, so press **s** to save them on the remote host and copy them to your device. A Linux or FreeBSD host with a forwarded display uses `xdg-open` there. A Mac never opens a window for an SSH session, because it would appear on the screen of that Mac.

**Before sending**, Ctrl+X detaches the last file and keeps the text. **After sending**, selecting your message in history and pressing **x** then **y** deletes the whole message and its attachments.

The picker lists only the directory named by the typed path, or the current directory when the path has no `/`. It never searches subdirectories. A filename fragment narrows the list to names with those letters in order, ignoring case. Hidden entries and symlinks are not listed, but you can type the path of a hidden file or directory.

Paths are on the machine running the TUI, including over SSH. Use a relative path, an absolute path or `~/`. Enter spaces literally, without shell quotes. Uploads require a nonempty regular file within the server’s size limit. The final path component cannot be a symlink. Transfers have a two-minute timeout. Choose an existing directory for downloads. The client saves the verified file using a hard link. On Linux and macOS it can also use an exclusive rename if the volume supports it. If neither operation works, choose another destination. Existing files and symlinks are never overwritten.

#### Try all four attachment types

From the repository root, start the client and choose a conversation where test messages are welcome. Press **Ctrl+A** for each path below, paste it and press **Enter** to attach it. Each upload goes to the server immediately.

```text
README.md
testdata/builtin/media/blue.png
testdata/builtin/media/tone.wav
testdata/builtin/media/pattern.webm
```

If the server allows four attachments, send them together. Otherwise send smaller batches. Press **Esc**, select the sent message and press **o**. Switch files with **←/→** and press **Enter** to open each one. On a desktop the picture, tone and video open in your default programs. The tone and video are deliberately short. Try **s** to save a copy under a new name.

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

While joined, press **Ctrl+V** then **c** to read the current room’s stored chat on supported servers. The highlighted room does not affect this shortcut. Use **r** to reply or **i** to write. Return to the previous conversation with **Ctrl+K** to resume its draft. Reading never joins voice or turns on your mic. The server keeps the chat. Leaving, moving, disconnecting or receiving a private membership update or access denial clears its local history and any unsent room draft.

Audio runs on the machine running the TUI. **Over SSH, the input and output belong to the remote host.** Check the devices before unmuting. A headset helps prevent echo. Voice requires a cgo build with a C compiler and the Opus runtime (Debian/Ubuntu `libopus0`, macOS Homebrew `opus`, FreeBSD `opus`). Linux uses PulseAudio or ALSA, macOS uses Core Audio and FreeBSD uses PulseAudio or OSS. For a text-only binary, run `CGO_ENABLED=0 make build`.

**REC** marks rooms the server reports as being recorded. Check the **RECORDING** warning before confirming a join. If recording starts later, **REC** appears beside your microphone status, including outside the voice panel. This indicator cannot detect someone recording locally.

1. Press **Ctrl+V**. Before joining, cycle through inputs with **i** and outputs with **o**, or leave both at the system default.
2. Select a room with **j/k** or the arrows and press **Enter**. Read the prompt and press **y** to join muted or **n** to cancel. Taking voice here can disconnect voice on another device.
3. Press **m** to unmute. **MIC LIVE** means the microphone is capturing, even with the panel closed. **listening** means voice detection is waiting and **sending** means the microphone is producing outgoing audio. Press **Ctrl+G** to mute immediately. **d** deafens and mutes. Press **d** again to listen with the mic still muted.
4. A dot marks incoming audio. Select a person and use **+** or **-** to adjust local volume from 0 to 200%. **Esc** returns to chat while voice continues.
5. Press **l** in the panel to stop audio. Leave before switching rooms or devices. On servers with a lobby, leaving moves you there. When root permits voice, you remain visible in the room with mute and deafen requested. Quit to disconnect.

**If a device stops working**, check the voice bar for **Input lost** or **Output lost**. The client stops local audio and requests mute and deafen when the backend reports a stop or callbacks stall for two seconds. Reconnecting a headset does not resume capture. Press **Ctrl+V**, check **i** and **o**, then rejoin muted and press **m** when ready. If the system default is unavailable or ambiguous, select the device explicitly. Use **Ctrl+G** before unplugging a headset. An OS audio route change that keeps callbacks flowing may be invisible to the client.

If playback cannot open, the client stays in text chat without requesting a transfer. If the microphone fails to open, you can keep listening. Rapid control changes can hit the server’s rate limit. After a five-second confirmation timeout, local audio shuts down. Open the panel to join again. Reconnecting never restarts audio.

#### Voice detection and noise suppression

**Your microphone sends to the room.** The voice bar shows **WHISPER** for audio directed to a user, **SHOUT** for audio directed to a channel and **Room** for ordinary speech. Hearing a whisper never makes your reply private. Check the sender beside each label. On small screens, **→room** shows where your voice will go. Open **Ctrl+V** for individual speaker labels.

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

Channel edits and membership changes update the inbox while you stay connected. If you lose access, the channel and its threads disappear along with their drafts, and the client stops transfers in that conversation. Other conversations and voice stay open. A read-only channel keeps your draft until you can post again or discard it.

A rate limit can delay one request while others finish. If history, a DM lookup or a search times out after 15 seconds, reopen the conversation or repeat the search. If a send goes unconfirmed, check the conversation before retrying. The client never resends automatically.

When the connection drops or the server requests a refresh, the inbox hides previous content and reconnects using the existing login. The client waits 1, 2, 4, 8 and 16 seconds between attempts. After five failures press **R** to try again or **q** to quit. A revoked session ends the client. Sign in again to continue.

The inbox reloads channels, DMs, unread counts and the active conversation from the server. Scroll position resets. Press **i** to resume a draft in a conversation you can still access. If the original reply target is outside the loaded page, load older history or use Ctrl+R in the composer to detach it.

**Unconfirmed sends never retry automatically.** Check the refreshed history first. If the message arrived, press **D** to discard the local draft. This leaves the server copy alone. If it did not arrive, press **R** in that conversation to retry with the same message identifier. Retry requires a loaded reply target and expires after 23 hours. A deleted message can be posted again if retried.

[Protocol findings and acceptance plan](DESIGN.md) covers session behavior and its effect on voice and push.

## Development

Use Go 1.27.5, Git and Make. Install the same tools as CI and put the Go binary directory on your PATH.

```sh
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
make check
```

GitHub Actions runs five independent jobs on pushes and pull requests. The four local checks are `make build`, `make test` (race detector), `make lint` (formatting, vet and golangci-lint) and `make gosec`. Race tests require a supported platform and a C compiler. Tests use disposable local TLS servers and need no Kallisti credentials.

### Built-in server integration

The fifth job tests the client against [Kallisti c52d1c8](https://github.com/kallisti-chat/kallisti/commit/c52d1c80e15e38c6c28e8d96c4356aef4c663026). To repeat it locally, use a clone containing that commit.

```sh
KALLISTI_SRC=/path/to/kallisti make integration
```

The script extracts the selected server tree into a temporary directory, copies the client package and test helpers into the server module, and runs the tests with the race detector. This lets the fixture use upstream internal packages. The server module requires Go 1.27.5 and may download its toolchain and dependencies. Both checkouts stay untouched. The fixture uses loopback TLS, an in-memory database, synthetic voice packets and a local push callback. It also sends text, PNG, WAV and WebM attachments in one message and checks that a second account downloads identical bytes.

The tests replace `open` and `xdg-open` with a script and never open a window. Use the [attachment walkthrough](#try-all-four-attachment-types) to check your default programs.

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

### Releases

The [Release workflow](.github/workflows/release.yml) builds the archives, runs the tests on each build system, writes `SHA256SUMS`, then unpacks and starts every archive on Debian, Arch, Alpine and macOS, with and without Opus. No audio device is involved.

- **Rehearse:** choose **Run workflow** in GitHub Actions, or open a pull request that changes the release workflow or its scripts. The run keeps the files in an artifact named `release`, tries the publish checks on the newest tag and publishes nothing.
- **Publish:** push a tag such as `v0.1.0-rc.1` or `v0.1.0` on a commit in `main`. The workflow refuses other tag formats and commits outside `main`. A tag with `-rc.` becomes a pre-release and is never marked latest.

## Interactive browser demo

The [Pages site](site/index.html) runs a local Go WebAssembly session in xterm.js. Pick Chat and type a message, try Search with `music`, or choose Media to see the terminal picture viewer. Voice simulates joining and muting without accessing audio devices. Reset discards the session. The demo uses fictional data and never signs in to a server.

With Go, Make, Node.js 24 and npm installed, run `make site` to build the static files in `dist/site`. Serve that directory over HTTP to try the site locally. Opening the HTML directly from disk blocks the module fetch. Run `make site-test` with `CHROMIUM` set to a Chrome or Chromium executable (default `/usr/bin/chromium`) for WASM tests and desktop and narrow-screen browser checks.

Pull requests build and test the site. For publication, select **GitHub Actions** in the repository’s **Settings → Pages**, then run the **Pages** workflow manually on `main`. Only that run can deploy the static artifact.

## Kallisti repository notifications

Maintainers can post repository updates to a Kallisti channel. Create a webhook in that channel, then store its full HTTPS URL as the repository Actions secret `KALLISTI_WEBHOOK_URL`. Treat the URL as a password. No separate token is needed. A direct GitHub repository webhook sends a different payload format.

Once the workflow is on `main`, open **Actions → Kallisti notifications → Run workflow**, select `main` and run it once. Check for the test message in the intended channel before retiring any old GitHub webhook. Remove the Actions secret to stop automatic delivery.

The workflow posts short summaries and GitHub links for issue and PR activity, comments and reviews, pushes to `main`, new branches and tags, forks, published releases and failed CI, Pages or upstream compatibility runs. It omits comment bodies, diffs, raw security alerts, individual job updates and comments directly on commits. Automatic runs skip delivery when the secret is unavailable, including restricted fork review events.

PR lifecycle notifications cover same-repository PRs targeting `main`. Opening a fork PR does not send a notification. When a PR from either source merges, the push to `main` sends one message linking to the PR if GitHub can match the new tip to the merge. Otherwise it links to the commit. No additional secret or repository policy change is needed.

## License

kallisti-tui is released under the [MIT License](LICENSE).
