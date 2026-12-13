#!/bin/sh
set -eu
: "${KALLISTI_SRC:?set KALLISTI_SRC to a local clone of kallisti-chat/kallisti}"
rev=${KALLISTI_REV-c52d1c80e15e38c6c28e8d96c4356aef4c663026}
case "$rev" in
  *[!0-9a-f]*|'') echo "KALLISTI_REV must be a full lowercase commit SHA" >&2; exit 1 ;;
esac
if [ "${#rev}" -ne 40 ] || [ "$(git -C "$KALLISTI_SRC" rev-parse --verify "$rev^{commit}")" != "$rev" ]; then
  echo "expected a full commit SHA available in KALLISTI_SRC" >&2
  exit 1
fi
echo "Testing Kallisti $rev"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git -C "$KALLISTI_SRC" archive "$rev" server > "$tmp/source.tar"
tar -xf "$tmp/source.tar" -C "$tmp"
mkdir "$tmp/server/probe"
cp internal/session/*.go "$tmp/server/probe/"
cp testdata/builtin/peer.go.in "$tmp/server/probe/peer.go"
cp testdata/builtin/builtin_test.go.in "$tmp/server/cmd/server/tui_test.go"
mkdir -p "$tmp/server/cmd/server/testdata/tui-media"
cp testdata/builtin/media/* "$tmp/server/cmd/server/testdata/tui-media/"
cd "$tmp/server"
unset MUMBLED_SUPERUSER_PASSWORD
export GOWORK=off
tests='TestTUISession|TestWebhookPosts|TestRecordingIndicatorReachesThoseWhoSeeTheChannel|TestResyncAfterOverflow|TestNonceRetryAfterPrivateAccessRevoked|TestPrivateTextChannelsAreOnlyForWhoSeesTheirMirror|TestChallenge|TestTextOnlySessionsNeitherHearNorSpeak|TestOnlineCountsTextOnlySessions|TestTheLobbyDoesNotRestoreTheLastChannel|TestWantsPush|TestPushes|TestEditAndDeleteOwnMessages|TestSearch|TestSearchTextHasALimit|TestReactionsGoToEveryone|TestOnlyEmojiAreReactions|TestThreadsAreChatsOfTheirOwn|TestThreadRightsAreTheParentChannels|TestFollowingThreads|TestArchivingThreads|TestUploadTokens|TestSendWithSeveralUploads|TestUploadAccessIsTheChatsReaders|TestUploadBodyBoundaries|TestMediaAuthorizationCoversEveryRepresentation'
log="$tmp/integration.log"
if ! go test -race -count=1 -timeout=60s -v ./cmd/server ./internal/auth ./internal/mumbled ./internal/sidecar ./internal/files \
  -run "^($tests)\$" > "$log" 2>&1; then
  cat "$log"
  exit 1
fi
cat "$log"

# go test succeeds when a renamed or removed test no longer matches -run.
for name in $(printf '%s' "$tests" | tr '|' ' '); do
  if ! grep -q "^--- PASS: $name " "$log"; then
    echo "Missing or skipped integration test: $name" >&2
    exit 1
  fi
done
