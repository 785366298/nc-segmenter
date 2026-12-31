#!/usr/bin/env bash
# Run on Linux from this source tree. No module downloads or global caches.
set -euo pipefail
cd -- "$(dirname -- "$0")"
root="$PWD"
mode="${1:-}"
if [[ "$mode" != "" && "$mode" != "--verify-clean" ]]; then
    printf 'Usage: ./build.sh [--verify-clean]\n' >&2
    exit 2
fi
if go=$(type -P go); then
    # Keep the selected tool available to the clean build after changing cwd.
    if [[ "$go" != /* ]]; then
        go="$root/$go"
    fi
elif [[ -x "$root/tools/go/bin/go" ]]; then
    export GOROOT="$root/tools/go"
    go="$GOROOT/bin/go"
else
    printf '找不到 Go。请安装 Go 1.25.5 或更高版本并将 go 加入 PATH，或提供可执行的 tools/go/bin/go。\n' >&2
    exit 1
fi
export PATH="${go%/*}:$PATH"
export GOPROXY=off GOSUMDB=off GOWORK=off GOENV=off GOTOOLCHAIN=local CGO_ENABLED=0
export HOME="$root/.cache/home" XDG_CONFIG_HOME="$root/.cache/home"
export GOPATH="$root/.cache/gopath" GOCACHE="$root/.cache/build" GOMODCACHE="$root/.cache/gopath/pkg/mod"
export TMPDIR="$root/.cache/tmp" GOTMPDIR="$root/.cache/tmp"
export GOFLAGS="-buildvcs=false -mod=readonly" GOMAXPROCS="${GOMAXPROCS:-4}"
export GOOS=linux GOARCH=amd64 GOAMD64=v1
mkdir -p "$HOME" "$GOTMPDIR" "$GOCACHE" "$GOMODCACHE"
printf 'Go toolchain: %s\n' "$go"
"$go" version
"$go" test -count=1 ./...
"$go" vet ./...
GOOS=windows GOARCH=amd64 "$go" vet ./...
release=release-v1.0.10
mkdir -p "$release/samples"
GOOS=windows GOARCH=amd64 "$go" build -trimpath -ldflags='-H=windowsgui -s -w -buildid=' \
    -o "$release/DaoXuTong.exe" ./cmd/daoxutong
"$go" run ./cmd/checkpe "$release/DaoXuTong.exe"
cp README.md nc/dialects.json "$release/"
samples=(fanuc_five.nc mitsubishi_five.nc fanuc_locked.nc mitsubishi_locked.nc choose_gbk.nc)
for file in "${samples[@]}"; do
    cp "samples/$file" "$release/samples/$file"
done
printf 'Release v1.0.10 complete\n'

if [[ "$mode" == "--verify-clean" ]]; then
    clean=$(mktemp -d "$root/.cache/rebuild.XXXXXXXX")
    trap 'rm -rf -- "$clean"' EXIT
    printf 'Clean source copy, empty caches, same local Go toolchain\n'
    mkdir -p "$clean/samples" "$clean/cmd/daoxutong" "$clean/cmd/checkpe" "$clean/nc"
    cp go.mod README.md build.sh "$clean/"
    cp nc/*.go nc/dialects.json "$clean/nc/"
    for pkg in daoxutong checkpe; do
        cp "cmd/$pkg/"*.go "$clean/cmd/$pkg/"
    done
    for file in "${samples[@]}"; do
        cp "samples/$file" "$clean/samples/"
    done
    (cd "$clean" && ./build.sh)
    for file in DaoXuTong.exe README.md dialects.json "${samples[@]/#/samples/}"; do
        cmp "$release/$file" "$clean/$release/$file"
    done
    printf 'Clean rebuild matches all 8 release files byte for byte.\n'
fi
