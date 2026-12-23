# go-service-kit

Package `servicekit` at the module root, its fake command runner in `servicekittest/`, and the systemd suite in `e2e/`. See `README.md`.

- **Before pushing:** run `./test.sh`, `./quality.sh` and `./scan.sh` (`CONTRIBUTING.md`). They run go-quality's scripts, at the version `tools/go.mod` pins.
- **Lint:** any finding fails. Fix it, or suppress that one place with the reason, in the tool's own syntax (go-quality's README).
- **Coverage and mutation:** don't rebaseline to get past a regression. Rebaseline only deliberately, alone in its commit, saying why. After a coverage improvement, run `./quality.sh --prune`. `./mutation.sh` is slow and runs weekly, never before a push.
- **Public repo:** no personal information, hostnames, IP addresses or secrets in code, tests, docs or commit messages.
- **Dependencies:** none at run time beyond the standard library.
- **Scope:** the service's lifecycle only. An application's configuration, health checks and readiness stay with it.
- **Never touch the machine's own service manager in a test:** Go tests use `servicekittest`, and the real systemd runs only in `e2e/run.sh`'s container.
- **A setting an application supplies** reaches the unit and the plist escaped, or `New` refuses it. Cover a new one in the golden files, and in the e2e suite when systemd's reading of it matters.
- **Changing go-quality too:** `GOQUALITY_DIR=../go-quality ./test.sh` runs a local checkout instead of the pin.
