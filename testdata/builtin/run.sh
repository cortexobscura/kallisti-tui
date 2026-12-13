#!/bin/sh
set -eu
: "${KALLISTI_SRC:?set KALLISTI_SRC to a local clone of kallisti-chat/kallisti}"
rev=c52d1c80e15e38c6c28e8d96c4356aef4c663026
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git -C "$KALLISTI_SRC" archive "$rev" server > "$tmp/source.tar"
tar -xf "$tmp/source.tar" -C "$tmp"
mkdir "$tmp/server/probe"
cp internal/session/*.go "$tmp/server/probe/"
cp testdata/builtin/peer.go.in "$tmp/server/probe/peer.go"
cp testdata/builtin/builtin_test.go.in "$tmp/server/cmd/server/tui_test.go"
cd "$tmp/server"
unset MUMBLED_SUPERUSER_PASSWORD
export GOWORK=off
go test -race -count=1 -timeout=60s -v ./cmd/server ./internal/auth ./internal/mumbled ./internal/sidecar \
  -run '^(TestTUISession|TestResyncAfterOverflow|TestNonceRetryAfterPrivateAccessRevoked|TestPrivateTextChannelsAreOnlyForWhoSeesTheirMirror|TestChallenge|TestTextOnlySessionsNeitherHearNorSpeak|TestOnlineCountsTextOnlySessions|TestTheLobbyDoesNotRestoreTheLastChannel|TestWantsPush|TestPushes)$'
