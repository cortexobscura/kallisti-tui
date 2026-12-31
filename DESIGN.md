# Design notes

Source review against [Kallisti c52d1c8](https://github.com/kallisti-chat/kallisti/tree/c52d1c80e15e38c6c28e8d96c4356aef4c663026). The session experiment below exercises this revision locally. The inbox and voice controls use the same pinned protocol.

## CI status in the README

Each badge uses the Shields check-runs endpoint for `main`. Its `nameFilter` must match the job name from the [CI matrix](.github/workflows/check.yml). If a target changes, update the filter and confirm the result against the corresponding job in GitHub Actions. All five badges link to the same workflow because the jobs run together. The integration badge covers the pinned server revision. Nightly compatibility has its own schedule and run history.

## Tracking upstream compatibility

The push and pull request workflow uses the pinned revision above. A separate scheduled workflow checks out `kallisti-chat/kallisti` at `main`, verifies the resolved commit against the checkout and passes that SHA to the same `make integration` fixture. An empty or invalid override fails. The fixture checks that all selected top-level tests passed because Go can return success when a test name no longer matches.

The scheduled job uses a disposable GitHub-hosted runner with read-only repository access, no persisted checkout credentials and no Go cache shared with PR builds. It records both revisions before toolchain setup. A failing run signals a change to investigate. Compare it with the pinned baseline and distinguish build or fixture drift from protocol changes before updating the pin in a reviewed PR.

## Product scope

Terminal users should be able to sign in, catch up, reply and join voice without keeping a browser open. An existing password account can sign in without another active device. QR pairing is a future convenience.

Target Kallisti servers. Implement the Mumble protocol features Kallisti needs. Standalone Mumble server compatibility is out of scope.

## Voice behavior

Only offer stored room chat after a confirmed join and a ready event advertising `voiceChats`. Resolve the joined Mumble ID through `voice-chat`, including root zero outside lobby mode. Accept a matching response only while the panel is waiting. Use the returned hidden text channel for ordinary history, replies and read marks. It is absent from text channel lists. Discard the mapping and cached room on voice shutdown, loss of visibility, private membership updates or access denial. A lookup never calls voice controls.

The ready recording list and each live recording event supply a complete set of voice room IDs. An empty list clears every marker. The join prompt checks its target on each render. The status bar tracks the local audio room or, when audio is off, the current server presence. A new connection starts with its own snapshot.

The server chooses the initial room. The voice panel distinguishes server presence from local audio. A second session can be text-only. Opening a conversation never moves voice. The terminal asks for confirmation before every join, including a possible handoff. It opens playback first so a missing output cannot displace another session.

The single WebSocket reader applies Mumble roster deltas and separates binary Opus packets from JSON chat. Each join requests self-mute and clears self-deafen. A pending join completes when both the room and flags match. Only a separate unmute followed by server confirmation opens capture. A mute, deafen, leave, moderation restriction, room move, takeover or disconnect stops capture. A stale acknowledgement cannot reopen a closed device. Audio writes check the original room, ownership and mute state. The server has no atomic ownership check for simultaneous moves from different devices.

A voice-enabled root has no guaranteed silent destination. Leave closes devices and requests mute and deafen in place there. With a lobby, leave also requests a move to root. Server rate limits can drop control messages. After five seconds without confirmation, the client closes local audio and requests silence. Reconnecting discards voice state and starts with devices closed.

Native audio uses miniaudio through malgo and loads libopus on demand. Capture sends 20 ms mono frames at 48 kHz. Playback mixes up to 32 independent sender streams. Each has a fixed ring buffer holding up to 300 ms including startup delay. Volume adjustments apply to subsequent packets. The activity dot tracks incoming packets, including silence. Echo cancellation and push-to-talk remain outside this version. Terminal key release is unreliable over SSH.

### Outgoing speech

The default level gate follows the [upstream activity detector](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/apps/web/src/lib/voice/vad.ts). Compare 20 ms frame energy against a −45 dBFS threshold, adjustable from −70 to −20 dBFS. Hold for 300 ms after the last active frame. Keep up to two preceding frames in memory and encode them on onset. Mark the final Opus packet with Mumble field 16. Sequence numbers advance by two 10 ms units per frame, including buffered frames delivered together.

Optional RNNoise processes two 480-sample blocks before detection and encoding. With suppression enabled, detection requires both sufficient filtered energy and a speech probability of at least 0.5 in either block. Continuous mode bypasses detection while retaining the selected filter. If a requested filter cannot initialize, capture fails and the client returns to muted playback. Each unmute creates a new encoder, filter and gate. No buffered onset survives mute.

### Incoming audio timing

The pinned [desktop configuration](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/apps/desktop/src-tauri/tauri.conf.json) builds the web frontend. Its [low buffer preset](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/apps/web/src/lib/voice/buffer.ts) starts with 60 ms and allows 240 ms of extra headroom. The TUI starts at the same 60 ms. At a restart it adds four times the smoothed variation between packet arrival intervals and sender timestamps, up to 140 ms total startup delay. Playback runs at normal speed throughout a continuous stream.

Mumble sequence numbers count 10 ms units. A short gap of up to 60 ms can use Opus loss concealment while the buffer still has audio. An explicit terminator preserves the queued tail and resets sequence tracking. Long pauses start a new stream. Concealment needs a subsequent packet and cannot repair an arbitrary network stall.

### Device loss and recovery

Resolve device names and current defaults to explicit backend IDs at join. An unavailable input permits listening only. Capture opens on explicit unmute using that join's input ID. Each stream latches a stop notification or a gap of more than two seconds between callbacks. Capture also checks playback health before encoding. The 250 ms voice timer checks the current engine, cancels transmission and closes both routes on loss, then requests server mute and deafen. A stale timer cannot shut down a new join.

A private Linux PipeWire session with a PulseAudio bridge, two virtual devices and a spare reproduced a stale started state after either device disappeared. Removing the input stopped packets. Removing the output left the microphone sending. Native teardown stalled in both baseline runs. The client now disables and drains callbacks before freeing codec state and runs native teardown asynchronously. The context stays allocated until both native devices finish closing. A stuck backend can retain a worker and native resources until process exit.

With the change, separate virtual input and output removal runs detected the missing side. Recreating the devices and explicitly reopening audio allowed capture again after a fresh unmute. These tests exercised the engine with synthetic audio. The inbox tests use fake devices for loss, delayed acknowledgements, stale timers and rejoin.

Physical qualification for #41 remains open on Linux and macOS. With a second listener, repeat input and output removal separately for default and named devices. Check the displayed status against what the listener hears, watch for fallback to another microphone, replug and verify silence until explicit rejoin and unmute. Record OS, backend, device, detection delay and any automatic rerouting. A virtual or aggregate device can keep delivering samples when its underlying hardware changes.

### Incoming speech

Incoming Mumble audio carries delivery context in protobuf field 2. Track it per sender under the playback lock. A terminator, 400 ms of inactivity, removal from the roster or a stopped playback route clears the indicator. Show whispers first, then shouts, then ordinary speech. Unknown contexts stay distinct. Outgoing packets always use target zero in field 1. The server fixture sends a whisper and a shout from a synthetic peer and checks the next room exchange.

One reader feeds the mixer directly and queues up to 32 non-audio events while the terminal is busy. A full queue applies backpressure. Voice state changes wait for the UI to apply ownership and deafen changes before reading further. The device callback reads bounded PCM queues independently of Opus decoding. The voice panel refreshes diagnostics every 250 ms.

### Voice acceptance

- `go test -race ./internal/audio` exercises a synthetic 440 Hz tone, Opus encoding, decoding, mixing and a virtual device lifecycle. A virtual clock delivers one second of tone in bursts with a missing packet and checks every 10 ms of decoded output. Capture tests cover onset, hold, thresholds, speech probability and bounded queues. A synthetic noise attenuation test runs when RNNoise is available. Codec tests skip when libopus is unavailable locally. CI installs it on Linux.
- `go test -race ./internal/inbox` exercises confirmation, mute, deafen, timeouts, loss of ownership, disconnect and device failure using a test audio backend. A stalled terminal test routes 100 packets while a chat event waits for display.
- `make integration` relays synthetic Opus packets both ways using two accounts on the pinned server. A third session takes voice, and the old session loses transmit permission. The fixture covers both root configurations.
- For physical acceptance, use two accounts with headsets. Confirm each hears only the other, check mute and deafen independently, transfer one account to another device, then disconnect while transmitting. Verify the old microphone closes and stays closed after reconnect. Physical listening quality and OS device permissions require this separate check.

## Choose the identity first

The [Agent API](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/docs/agent-api.md) offers scoped tokens, paged history, replies, reactions and live SSE. It requires built-in Mumble, marks posts as Bot and has no documented DM or read-marker endpoints. The existing kallisti-go client would fit a read-only channel monitor. Starting there would leave the main human workflow untested.

Use the same session path as the app. Start with the built-in server. An external Murmur deployment has different session replacement behavior and needs separate qualification.

1. For future pairing, test [QR login](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/auth/qr.go) on a trusted terminal. Display a short-lived request for approval on an already signed-in device. Keep the owner secret separate from the QR payload. Test refusal, expiry and session revocation.
2. Follow the [desktop account flow](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/apps/web/src/lib/accounts.ts) and [session subprotocol](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/auth/auth.go). Use verified HTTPS and WSS to the same origin. Keep credentials in memory and out of arguments, URLs, logs and error dumps. Treat WebSocket negotiation headers as sensitive.
3. Mirror the [web connection](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/apps/web/src/lib/connection.svelte.ts) on /ws. Binary Mumble handshake, state and pings share the socket with JSON [chat events](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/sidecar/hub.go). Wait for chat ready before requesting history. A plain Mumble text client would miss the persistent chat protocol.

## Two ways a quiet client could surprise people

**Voice ownership.** [Session admission](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/mumbled/session.go) gives a second web session text-only status alongside an existing voice session. A first session may enter a remembered channel. A [channel move](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/mumbled/textonly.go) can take voice from another device. Never translate selecting a chat into a voice move. Disable audio, request self-mute and self-deafen, and show actual presence. Test both lobby and voice-enabled roots. If silent admission is impossible, propose an upstream explicit text-only connection option before promising it.

**Push delivery.** [Online membership](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/mumbled/members.go) includes text-only sessions. [Web Push](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/sidecar/push.go) excludes online recipients. A detached tmux session could silence a phone. Make disconnect obvious, offer opt-in idle disconnect and test push before, during and after connection with no other live sessions. Terminal focus alone is unreliable.

## Go implementation sketch

- Keep one Bubble Tea update loop responsible for the screen. Use a single socket reader and serialized writer under a cancellable session. Bound frame sizes and queues. Keep protocol pings independent of terminal rendering.
- Separate wire decoding from conversation state. Key messages by server, conversation and ID. Reconcile history with live events, retaining edits and deletion tombstones during overlaps. On resync or reconnect, rebuild permissions and summaries, then refresh visible history. Drop stale events from prior connections and purge inaccessible conversations.
- Use [server read summaries](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/sidecar/reads.go). Opening the inbox never marks a channel read. Advance only when actively reading: a key that types, selects or scrolls in the open conversation while the end of its newest message is visible. Keep **m** as the explicit action for a partial mark, which works only while the newest message is out of view or before another counting key. Respect changes from other devices.
- Give each send a nonce. If the socket drops after writing, reconcile history and reuse that nonce for an explicit retry. Never silently resend under a new ID.
- Render all remote strings as untrusted text, including names, topics and filenames. Strip terminal controls before styling, measure grapheme display width, and require explicit action to open a link. Avoid persistent transcripts by default.

## What to prove before building the full UI

Use a disposable server, two test accounts and a web client. Pair the terminal, load a private channel, receive a mention, reply once under the correct human identity and verify the read position in the browser. Repeat with the browser already in voice. Check presence from the second account. Stop if the TUI steals voice or appears as a bot.

Then disconnect mid-send, edit and delete messages from the browser, reconnect and verify one copy and correct history. Revoke channel access during a disconnect and ensure cached text disappears. Replay sanitized fixtures through Go tests, including malformed frames, escape sequences, wide characters and narrow screens. Run lint, vet and race tests before live acceptance.

## Session experiment results

The issue #2 fixture runs the real built-in server, account service, WebSocket bridge and chat hub on loopback. Alice and Bob have independent account certificates. Alice signs in twice to simulate a voice client and a terminal on the same account.

| Check | Observed behavior |
| --- | --- |
| Human identity | Alice reads Bob’s message from history and replies. Bob sees the correct reply target, verified author and no bot flag. |
| Simultaneous voice | The second session has no voice channel. Bob receives synthetic Opus packets with the original sender and sequence before, during and after the terminal session, including after reconnect. |
| Reconnect and logout | Reopening the socket with the same login returns both messages in history. Revoking the terminal login closes its socket with code 1008. The separate voice login continues working. |
| Last channel | After Alice leaves General, the default lobby admits her next sole session to root. A voice-enabled root restores General. Both configurations acknowledge self-mute and self-deafen. |
| Push | A mention produces no push while the terminal alone is connected. A later mention reaches the test callback once after logout. |

The server chooses channel membership before the client receives ServerSync. Self-mute and self-deafen cannot prevent membership or guarantee invisible admission. A guaranteed text-only first login needs upstream support. Treat voice-enabled roots as an explicit presence decision during onboarding. Offer disconnect to restore offline push eligibility when this is the last session.

The server fixture opens no audio devices and tests packet delivery only. It does not test a phone, a push provider, an external Murmur server or long-running operation. The keyboard inbox now sends keepalives, synchronizes read marks and signs out one-shot sessions on quit. See the interrupted session handling below for reconnect behavior.

## Standalone authentication

The terminal uses `POST /api/login` and requests a native session token. Password entry and recovery use hidden terminal prompts. The client validates the HTTPS origin before prompting, refuses redirects and discards server error bodies. For one-shot commands it attempts logout with a separate timeout even when opening chat fails. A killed process or failed logout may leave a server session alive.

Only `/api/login` can report a Mumble-only registration. HTTP 200 with a name, `mumble: true` and no token ends the attempt before profile storage or connection setup. Show fixed web account guidance. A conflicting token or missing name is a malformed response. HTTP 401 remains a credential refusal.

[Upstream challenges](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/auth/challenge.go) apply to new accounts and guests. The integration fixture enables the hard signup challenge and exercises existing accounts. A rate limit ends the attempt without automatic retries.

A recovery link must match the selected origin and `/recover#` followed by a 32-character URL-safe token. Only the token and new password enter the JSON body sent to `/api/recover`. The fixture checks that an open socket is revoked, the link cannot be reused, the old password fails and the replacement password opens a fresh chat session. No recovery request is retried automatically.

### Saved sessions and server profiles

A profile maps a short name to a validated HTTPS origin. A saved profile also carries a random keyring identifier. The local JSON file contains no account name, password or bearer token. A file lock serializes profile changes. Writes use a private temporary file and rename it into place. Chat releases the lock before opening a network session.

Only an explicit `login NAME` saves a credential. The keyring lookup includes the profile name, origin and random identifier. The credential repeats its issuing origin so changing the destination cannot forward a bearer token. If saving fails, the client attempts to revoke the new session. No file-based secret fallback is available.

On resume, `GET /api/me` checks the token and supplies the current account name before the WebSocket handshake. The pinned [authentication service](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/auth/auth.go) uses a 30-day session lifetime. A 401 allows an explicit login to replace the stale credential. Network failures, redirects and malformed responses retain it. Quitting closes the socket and local devices. Explicit logout revokes the server session before deleting the credential. Local forget skips revocation.

The integration fixture restores a serialized session into a fresh client, verifies the account, opens chat and confirms rejection after logout. CLI tests isolate profile storage and use a mock keyring. They cover credential isolation, failed writes, expiry, retrying logout and local forget.

## Keyboard inbox

The global `/quit` command recognizes individual keystrokes and requires Enter. It shares the inbox search prefix. In the composer only an empty draft starts a command. Bracketed paste stays literal. Quitting closes voice immediately and follows the same session cleanup policy as Ctrl+C.

Explicitly opening a room focuses its composer. The draft accepts input while history loads, but sending needs a fresh page and a visible reply target. A pending send locks the draft until acknowledgement. Automatic recovery returns to browsing so the user can inspect history before deciding whether to retry.

One-shot `chat` shares the login and logout lifecycle of the one-shot account check. Bubble Tea runs a single update loop with one outstanding socket read. A ten-second timer sends Mumble pings. During startup the session buffers up to 64 events while waiting for chat readiness and mute confirmation.

Room state is keyed by channel ID, including DMs and threads. Each thread has its own history, draft, reply target and read marker. Index threads by starting message for quick navigation. Keep the parent selection intact. A deleted starter leaves its discussion accessible. A thread deletion closes that room and returns an active reader to the parent.

The ready snapshot provides active threads and followed IDs. Live follows events carry IDs in the threads field, while history and search carry thread metadata. Keep unfollowed threads discoverable through conversation search without filling the inbox. Open a newly created thread only on a matching parent and starter broadcast while the request is pending. The server allows one thread per starter. Quoted replies use the existing send nonce and reply ID in any room. Jumping to a quote requests one earlier page per keystroke.

The initial inbox uses server read marks, mention counts and DM peers. Live replies and mentions update badges. A DM announcement can precede every incoming message, so only a matching user-initiated request changes focus. Marking read needs a key press and waits for the server echo. Partial read changes can leave the mention count approximate when older history is unloaded. A message that reopens an archived thread precedes the thread event, so hold it for followed threads until their metadata arrives. Such a thread starts from the read mark and summary the server sent at login. While the list is hidden, the header counts unread conversations from the same entries and room state as the list marks, without the open one. An unread direct chat counts as at least one mention there because its name is not visible. Channel mutes live in the web client's browser storage. The server does not share them.

The view records the newest message when a frame draws its last row, after wrapping, scrolling and layout. Frames that replace the timeline clear the record. The next key that types, selects or scrolls in that conversation marks through the recorded message, provided it is still the newest and the history is loaded. An own send or a jump from search can move the view past unread messages. So the view also records how far they were on screen without a gap, and nothing is marked while the newest message lies beyond a gap. For a message that does not fit, it counts the rows drawn so far from the first one. Another width, another length or an edit starts that count again. A mark moved back on another device takes the record back with it. **End**, or a history key that selects the newest message or brings it into view, moves the record past the gap, and the next counting key marks. **m** marks through its selection and ends the hold once no unread message before the newest is left unseen. The key that opens a chat follows a frame without it, so it cannot count. Esc and Enter do not count because they often come first or repeat the opening key. An open chat must not clear itself because the mark is shared with other devices. A chat marked unread elsewhere follows the same rules here.

Remember the last mark sent for each conversation and send only newer ones. The local mark still waits for the echo. A failed write replaces the connection and its rooms, so a later key can try again. A refusal carries no conversation ID and the server ignores some requests silently, so an unconfirmed mark expires after 15 seconds. The first history page corrects a summary whose newest message was deleted in the meantime. A page from an expired request can be older than a message that already arrived. Keep that message unread and request the page once more.

The unread line is separate from the mark. It is set when a conversation opens and stays there while the user reads, also when more messages arrive. Opening the conversation again or reconnecting places it afresh. An answer sent from here after reading everything removes it. Marking a message unread on another device can move it up. Messages from the user never start the unread part.

Message ownership requires a verified human author. Compare registered account IDs, including zero. Only older posts without an author ID fall back to an exact verified name. Apply this to editing, deletion, read advancement and mention suppression. Preserve the numeric webhook ID on posts and the boolean webhook flag on quotes. Resolve other quotes from the original in the same room when loaded. Otherwise label them unknown and use the exact name only for ordinary reply notifications. Quoted webhooks never trigger a reply notification by name.

History pages merge by message ID and preserve the selected message. Drafts stay attached to their room until a matching send nonce returns. The client never retries an uncertain send automatically. Session exit discards the in-memory cache, including drafts. Loaded history is cleared on reconnect. Continuous sessions still need bounded history eviction.

The view removes terminal and bidirectional controls, wraps by display width and uses grapheme boundaries for cursor movement. Bracketed paste is a single input event. The composer displays newlines inline so pasted content cannot act as navigation or send commands. Inputs mark the cursor by reversing the character under it, so moving it never shifts the text.

### Names while typing a mention

Follow the web client's [suggestions](https://github.com/kallisti-chat/kallisti/blob/e595247b93f01c012dbb31bcb0b56d2e96256906/apps/web/src/lib/suggest.ts) and [mentions](https://github.com/kallisti-chat/kallisti/blob/e595247b93f01c012dbb31bcb0b56d2e96256906/apps/web/src/lib/mentions.ts): the characters that may precede `@`, the sources, the order, the limit of eight and the kept space after the name. The typed part ends at a space or another `@`, but the inserted name can hold both. One rule is stricter: a word that contains `://` never opens the list, because the web client's opening marks also occur in links. Sort by lower-case code points instead of the browser's locale.

Build the list from data that is already loaded, without a request. Only a key that types or moves the cursor opens it, so a reopened or restored draft starts without one. Remember the highlighted name and not its row. A membership change can then reorder the list but never put another name under a waiting Enter. If the highlighted name is gone, Enter highlights the first row. If no name is left, that Enter only shows a notice and the next one sends.

A mention needs the exact name. Leave out names that the draft cannot hold unchanged, such as those with control characters, in place of offering a cleaned form that mentions nobody.

The server accepts `@everyone` and `@here` from sessions with the MakeChannel permission in the root channel. It sends these permissions at login and after every change, in the same field that tells whether root allows speech. Offer both only with that permission, on a built-in server and outside direct chats. An author who uses one of these names is never offered.

The list takes at most half of the timeline rows. Lay the timeline out in the remaining rows, so messages behind the list do not count as read.

### Local blocks

Match lower-case names because unloaded quotes lack account IDs. Keep original messages for paging, read marks and reversible filtering. Check blocks before spoiler disclosure, file actions, search previews and quote rendering. Recount only with complete unread coverage and flag partial totals. Keep the list across socket replacement. Hash the origin and account name into the filename and lock each read-modify-write alongside profile updates. A failed save leaves the previous filter active.

### Message actions and search

Mask multiline spoiler spans before wrapping or truncating text. Conceal the remaining suffix of an open span in a clipped quote. Keep quotes masked even when the containing message is revealed. A live edit revokes the reveal. File selectors track disclosure separately for one attachment. Treat the server’s `SPOILER_` prefix or a spoiler flag as hidden. Hiding a preview cancels its fetch and replaces the viewer so late results cannot restore it.

Actions capture a message ID and channel. For edit and delete, the TUI compares the verified author ID with the registered account ID from Mumble user state. Zero is a valid account ID. Only legacy messages without an author ID use verified name matching. The UI limits these actions to the user’s own human messages. The server enforces permissions. Edits use a separate text buffer and never supply an attachment removal list. A concurrent text change invalidates an open edit or deletion prompt.

Reactions carry the complete list for one message. The event uses a numeric message ID where the edit event uses an object. Apply live counts to loaded messages and retain updates racing a history request. The client waits up to eight seconds for a matching broadcast and never retries a mutation automatically.

Message search sends an explicit query over the authenticated chat socket. Correlate replies by echoed query and discard stale results. The finder reconciles live changes and clears on disconnect. Search hits can omit reactions. Jumping uses actual history pages to keep the timeline contiguous and preserve the read position. Search results can introduce archived threads when their parent channel remains accessible. Other unavailable rooms remain preview-only.

## Interrupted sessions

The server sends each reader a filtered `channels` snapshot, including active threads. Update visible rooms in place and retain archived threads while their parent remains visible. Removing a parent invalidates its threads, draft state, search hits and active file prompt. Filter delayed search replies against the remaining rooms. The separate `private` event describes visible mirror memberships and grants no access by itself. Match `read-only` rules by Mumble mirror, including for threads, and apply staff and explicit poster exceptions using the registered account ID. The server checks every write.

Each asynchronous read and write captures its originating socket. The update loop ignores results from replaced sockets. Network interruptions, 45 seconds without incoming frames, resync requests and incomplete access snapshots invalidate the current view. The client closes the old socket, clears cached conversations and opens a new connection using the same login. The first five reconnect attempts use exponential delays capped at 16 seconds. A policy close or revoked login stops recovery.

Only draft text, cursor, reply ID, completed upload receipts and pending send metadata survive the interruption. Restore them by channel ID and conversation kind, also checking peer ID for DMs. A fresh ready snapshot supplies the allowed conversations and read markers. Missing rooms lose their drafts. Fetch the active room again and load other rooms on demand. During an outstanding history request, retain intervening edits and deletion markers so an older page cannot resurrect content or quoted text.

Match send refusals by nonce and any supplied channel. Edits use a fresh request ID and the target message ID. The server may identify only the request type on a rate limit. That cannot distinguish two rooms or an old attempt from a retry. Show a fixed local explanation and leave each operation on its own deadline. History, search, DM lookup and send attempts have 15 seconds. Message actions and upload tokens retain their 8 and 10 second deadlines. Timers check attempt identity so a stale timeout cannot cancel a retry. For unknown refusals, show only a printable, single-line server `message`. Never render the error object or its echoed draft field.

Keep the rejection with the affected draft, including attachments and reply. Map known posting restrictions to fixed local messages. Only a matching slow-mode refusal starts a countdown. Convert its Unix millisecond deadline to a monotonic wait capped at the configured interval or one hour if unknown. Threads inherit the parent interval and track separate waits. Changing the interval clears the wait. Timer ticks only redraw the screen. Retry requires an explicit send.

A dropped acknowledgement leaves delivery uncertain. The user reviews refreshed history before choosing retry or discard. The original nonce, target and text remain frozen until confirmation or discard. [Upstream nonce lookup](https://github.com/kallisti-chat/kallisti/blob/c52d1c80e15e38c6c28e8d96c4356aef4c663026/server/internal/store/store.go#L123-L139) only finds an existing row for the same author and channel within a day. The client allows retry for 23 hours from the first attempt to leave a margin. There is no durable exactly-once guarantee for deleted messages.

The disposable fixture drops the sender before reading its acknowledgement, changes history, repeats the original nonce and checks that the reply ID and count stay unchanged. It also restricts a channel while the client is away and verifies that neither the refreshed channel list nor a direct history request exposes it.

## Attachment transfers

The upload picker splits the typed path into a directory and a filename fragment. It lists matching entries of that directory only, never of its subdirectories, so a buried file cannot be found by name alone. It searches locally after a short typing pause. A new edit cancels the previous search and late results cannot replace newer matches. Keep the previous rows on screen until new results arrive, but never accept one. A row the user moved to stays selected while it still matches. Otherwise select the first. The scan reads directory entries in batches so an edit can stop it. Ranking favors exact paths, then prefixes, substrings and ordered letter matches. Selecting a suggestion fills the path without requesting a token. Selecting a directory then lists it. Enter during a search waits for the results and then acts exactly as if pressed after them. The exception is a row the user moved to that is gone from the results: drop the waiting Enter and show the new rows, because it was meant for that row. A row the user moved to wins over the typed text. Without one, a file at exactly the typed path uploads, listed or not. Otherwise Enter fills in the first row. A name listed in another letter case is not exact. An edit, a move in the list or Esc drops the waiting Enter. Save destinations never trigger search.

An explicit path submission requests a one-use `upload-token` over the current socket. The client streams the selected regular file to `/api/upload` with the token and encoded basename. The server supplies per-file and per-message limits in `ready`. Keep receipts in the room draft and send only ordered keys alongside the normal text, reply and nonce. Retrying an uncertain send reuses those keys without reading local files again. An expired unused upload may need to be removed and attached again.

A transfer prompt owns its cancellation context. Dismissing it or losing the session invalidates late completions. Never derive a destination from a server filename. Accept only same-origin `/files/` paths, preserve signed query parameters and refuse redirects. Stream into a private temporary file in the chosen directory. Verify the byte count and EOF, close the file and publish it with a hard link. If linking fails, Linux and macOS can try an atomic exclusive rename relative to the same open directory. Never use an ordinary rename after checking for existence because another writer can claim the destination between those operations. Transport errors omit tokens and signed URLs.

History **o** selects a file without fetching it. **Enter** starts a cancellable read through the same authenticated, size-checked path as save. The viewer identity guards against late results. **Esc** closes the viewer and **s** switches to save with the selection intact. Neither changes the room draft.

Text previews accept up to 256 KiB of UTF-8 without NUL bytes and strip terminal controls before wrapping. Without a desktop, JPEG, PNG and first-frame GIF previews check dimensions before decoding (16 MiB, 16 million pixels, 16,384 per axis). Sampled half-block rows fit the terminal, with luminance shading in plain mode.

On a desktop, JPEG, PNG, GIF (16 MiB), MP3, M4A, Ogg, WAV, FLAC, MP4 and WebM (256 MiB) open in the default program through `open` on macOS or `xdg-open` on Linux and FreeBSD. Linux and FreeBSD need a display environment variable. macOS needs a session without SSH variables, even with a forwarded X11 display, because `open` always uses the screen of that Mac. Without a desktop or without the opener on PATH, pictures use the terminal preview, and audio and video refuse before the fetch and point to **s**. Every other image, audio or video type can only be saved.

A fixed MIME table selects the extension and a content check. Some desktops choose the program with `file(1)`, which looks past a short signature and reports the HTML page or PDF behind it. The check therefore asks for more than the signature where `file(1)` needs more:

| Type | What the check reads |
| --- | --- |
| JPEG, GIF, Ogg, WAV, FLAC | The signature at the start. |
| PNG | The signature and the start of the header chunk. |
| MP3 | Up to three ID3 tags and zero padding, then two frames in a row with valid headers, the second at the length of the first and with the same version, layer and sample rate. Layer one and the free bitrate are refused. |
| MP4, M4A | The first box and a major brand from a fixed list per type. HEIC, AVIF and QuickTime are refused. |
| WebM | The container signature and the document type `webm` in the first 64 bytes. |
| Every type | No tar signature at byte 257 and no ISO 9660 signature at byte 32769. |

This proves only that these bytes are there. It does not prove that the rest of the file is valid or harmless, and a file can carry other data behind a valid start. A file that fails the check is deleted without opening. The opener gets one argument, an absolute path that the client chose. No attachment name, URL or bearer token reaches it and no shell is involved. All three streams are the null device, and the process runs in its own session, so it has no terminal to write to. The client waits for the process in the background to reap it. `xdg-open` can stay in the foreground until the user closes the program, so the viewer is usable at once and a later failure is shown only in the viewer that started it. Leaving the viewer or the client never stops the program. This still runs a native decoder with the user's privileges and settings.

The opener returns before the program has read the file, so fetched files stay until the client ends. They live in a folder with mode 0700 and a random name in the temporary directory, each file with mode 0600. A refused or cancelled fetch and an opener that fails delete the copy at once. All other copies of a run count toward a limit of 1 GiB. Beyond it, opening refuses before the fetch and points to **s**. Each Enter makes a new copy. Quit, a signal (SIGHUP from a closed terminal included), a revoked session and an error delete the folder. The client holds an advisory lock on the folder itself while it runs. The kernel drops that lock after a crash. The next start deletes only folders that match the exact name pattern, belong to the same user with mode 0700, are no symlinks and accept the lock. A new folder can lose a race against such a sweep before it is locked, so its owner checks after locking that the path still leads to the same folder and otherwise creates another.

A system cleaner can remove the folder during a long run, and in a shared temporary directory another user can then take its path. The client creates and deletes files only through its open handle on the locked folder. It compares the path with that handle before each new copy and again right before the opener starts. If they differ, it opens nothing from that path and deletes nothing there. A short gap remains between the last check and the moment the program opens the path.

The pinned and nightly fixtures send text, PNG, WAV and WebM together in a file-only message between two users, compare the saved bytes and check history. One variant requires signed links. The other verifies loss of access to unsigned media after channel permissions change.

For native acceptance, open each type from the [attachment walkthrough](README.md#try-all-four-attachment-types) on macOS and on Linux with a desktop. Confirm that a window opens only on Enter, chat stays usable while it is open, Esc during the fetch cancels it and the draft survives. Quit and check that no `kallisti-media-` folder is left in the temporary directory. Repeat without the opener on PATH and over SSH, and verify that saving still works.

The tests put a script in place of both openers and never open a real window. A second process holds and then abandons a folder to check the sweep, and another one runs the whole inbox against a local server to check the start and the exit.

## Browser demo

The demo shares the inbox model, editing, rendering and picture decoder with the native client. The JavaScript target substitutes offline session and attachment methods at compile time. A synchronous adapter feeds fictional history, acknowledges sends in memory and simulates voice state. It never runs returned Bubble Tea commands. This keeps file operations, session credentials, microphone access and external programs out of the interaction loop. Demo history is bounded per room and disappears on reset or reload.

The page loads the Go runtime from the same toolchain as the module. xterm.js translates focused input and renders ANSI frames. Resize events update terminal geometry. Static sample text and setup instructions remain available when WebAssembly fails. Relative assets support a project Pages path. Browser tests intercept requests at that path and check both interactive and failed-load behavior without contacting a Kallisti server.

The build copies an explicit list of assets into the Pages artifact. Only the manual deployment job on main receives Pages and OIDC write permissions. PR jobs have read-only repository access.

## Repository notifications

The Actions workflow converts GitHub event metadata to a Kallisti JSON message with a single `content` field. It reads the runner event file as data. It constructs GitHub links from the repository and event identifiers and limits free-form labels to a single shortened line. It never copies issue bodies, comments or logs into the channel.

The notification job has read-only repository and pull request access. Ordinary `pull_request` events cover same-repository opens, reopens, ready-for-review transitions and unmerged closes targeting main. Fork lifecycle events are skipped. GitHub's default public-repository restrictions stay in place.

The push to main owns the merge notification for all PRs. A separate step uses the read-only GitHub token to match the pushed SHA against merged PRs targeting main. Only a numeric PR identifier reaches the sender. A failed or empty lookup falls back to the ordinary push message. Only the tip of a multi-commit push is checked.

Every notification checks out the scripts from `refs/heads/main` with credential persistence disabled. The job runs the Python standard library in isolated mode, consumes no PR artifacts and passes the webhook secret only to the delivery step. The regular PR test job runs offline fixtures without the webhook secret.

The sender requires HTTPS, refuses redirects and omits response bodies and exception details from errors. Only explicit rate limits are retried, twice. A timeout may follow a successful post, so check the channel before rerunning a failed delivery. Push and PR CI runs can each report a failure for the same commit.
