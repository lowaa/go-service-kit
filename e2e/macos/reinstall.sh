#!/usr/bin/env bash
# Reinstalls a throwaway launchd agent (com.example.servicekit-soak) over its
# running self, or with -mode stop-start stops and starts it, 20 times by
# default, on a real Mac, and fails if any round left it not running. It
# touches no other agent, and removes its own at the end. Arguments go to the
# soak, e.g. -mode stop-start -n 50, -stop-delay 5s, -v.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

if [[ "$(uname -s)" != Darwin ]]; then
  echo "reinstall.sh: this drives the real launchd: run it on a Mac" >&2
  exit 2
fi
bin="$(mktemp -d)"
trap 'rm -rf "${bin}"' EXIT
go build -o "${bin}/soak" ./soak
"${bin}/soak" "$@"
