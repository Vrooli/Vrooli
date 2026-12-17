#!/usr/bin/env bash
# Package the single-purpose Linux checkout worker from provisioned inputs.
set -euo pipefail
umask 077
out="${1:-}"
[[ "$out" == /* && ! -e "$out" && ! -L "$out" && "$(uname -sm)" == "Linux x86_64" ]] || {
  echo 'Use an unused absolute OUT on a provisioned Linux amd64 host.' >&2
  exit 2
}
mkdir -m 700 -- "$out"
out="$(realpath -- "$out")"
(
  cd api
  CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$out/verification-worker" ./cmd/verification-worker
)
(
  cd ../..
  go run ./scenarios/device-control/verification/assets/stage --variant dedicated --out "$out"
)
