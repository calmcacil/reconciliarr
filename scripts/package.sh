#!/usr/bin/env bash
set -euo pipefail

version=$(bin/reconciliarr --version)
tag=v${version#reconciliarr }
if [[ $tag != "${1:-$tag}" ]]; then
  echo "Tag $1 does not match $version" >&2
  exit 1
fi
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp README.md LICENSE reconciliarr.example.yml "$work/"
archives=()
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    name="reconciliarr_${tag}_${os}_${arch}"
    exe=reconciliarr
    if [[ $os == windows ]]; then exe+=.exe; fi
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$work/$exe" ./cmd/reconciliarr
    files=("$exe" README.md LICENSE reconciliarr.example.yml)
    if [[ $os == windows ]]; then
      name+=.zip
      (cd "$work" && zip -Xq "$name" "${files[@]}")
      mv "$work/$name" dist/
    else
      name+=.tar.gz
      tar --owner=0 --group=0 --numeric-owner -czf "dist/$name" -C "$work" "${files[@]}"
    fi
    archives+=("$name")
  done
done
cd dist
sha256sum "${archives[@]}" > SHA256SUMS
sha256sum -c SHA256SUMS
