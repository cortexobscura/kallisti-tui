#!/bin/sh
set -eu
out=dist/site
mkdir -p "$out"
GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o "$out/demo.wasm" ./cmd/demo
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"
cp site/index.html site/style.css site/demo.js site/sky.svg site/icon.svg "$out/"
modules=site/node_modules
cp "$modules/@xterm/xterm/lib/xterm.js" "$modules/@xterm/xterm/css/xterm.css" "$modules/@xterm/addon-fit/lib/addon-fit.js" "$out/"
cp "$modules/@fontsource-variable/manrope/files/manrope-latin-wght-normal.woff2" "$out/manrope.woff2"
for package in @xterm/xterm @xterm/addon-fit @fontsource-variable/manrope; do
    cp "$modules/$package/LICENSE" "$out/${package##*/}-license.txt"
done
license="$(go env GOROOT)/LICENSE"
if [ ! -f "$license" ]; then license=/usr/share/licenses/go/LICENSE; fi
cp "$license" "$out/go-license.txt"
