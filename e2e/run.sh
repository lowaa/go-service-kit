#!/usr/bin/env bash
# The e2e suite: servicekit against a real systemd user manager, in a
# container that is removed afterwards. Arguments go to the test binary,
# e.g. -test.run TestCrash. It needs only Go and Docker.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

image=go-service-kit-e2e
bin="$(mktemp -d)"
container=""
cleanup() {
  [[ -z "${container}" ]] || docker rm --force --volumes "${container}" > /dev/null
  rm -rf "${bin}"
}
trap cleanup EXIT

docker build --quiet --tag "${image}" . > /dev/null &
build=$!
CGO_ENABLED=0 go build -o "${bin}/app" ./app
CGO_ENABLED=0 go test -c -o "${bin}/e2e.test" .
wait "${build}"
# mktemp's directory is the caller's alone, and the container's user isn't.
chmod 0755 "${bin}"

# systemd needs its own writable cgroup tree and mounts. That is less than
# --privileged, which would also hand it the host's devices.
container="$(docker run --detach --network none --cgroupns private \
  --cap-add SYS_ADMIN --security-opt writable-cgroups=true \
  --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
  --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  --volume "${bin}:/e2e:ro" "${image}")"

# Waits for the boot to end. "degraded" is fine: a unit the container can't
# run failed, and the tests need only the user manager.
state="$(timeout 60 docker exec "${container}" sh -c \
  'until [ -S /run/systemd/private ]; do sleep 0.1; done; systemctl is-system-running --wait' || true)"
if ! docker exec "${container}" systemctl is-active --quiet user@1000.service; then
  echo "e2e: the user manager didn't start (system ${state:-not up})" >&2
  docker exec "${container}" journalctl --no-pager -n 80 >&2 || docker logs "${container}" >&2
  exit 1
fi

docker exec --user ada --workdir /home/ada --env HOME=/home/ada \
  --env XDG_RUNTIME_DIR=/run/user/1000 --env SERVICEKIT_E2E=1 \
  "${container}" /e2e/e2e.test -test.v -test.timeout 2m "$@"
