# go-service-kit

Package `servicekit` installs and controls a Go application as a per-user service: a systemd user unit on Linux, a launchd agent on macOS. It needs only the standard library.

```sh
go get github.com/lowaa/go-service-kit
```

```go
import servicekit "github.com/lowaa/go-service-kit"

binary, err := servicekit.NewBinaryFinder("acme-notes").Find()
// ...
path, dropped := servicekit.CleanPATH(os.Getenv("PATH")) // tell the user about dropped entries

m, err := servicekit.New(&servicekit.Service{
	Name:        "acme-notes",
	Description: "Acme Notes: sync daemon",
	Binary:      binary,
	Args:        []string{"serve", "--config", configFile},
	Env:         []servicekit.EnvVar{{Name: "PATH", Value: path}},
	StopTimeout: 20 * time.Second,
	Restart:     servicekit.RestartPolicy{NoStartLimit: true},
	Systemd: servicekit.Systemd{
		Settings: []servicekit.Setting{{Name: "NoNewPrivileges", Value: "yes"}, {Name: "UMask", Value: "0077"}},
	},
	Launchd: servicekit.Launchd{Label: "com.example.acme-notes", LogFile: logFile},
}, nil)
// ...
installed, err := m.Install(ctx) // also Uninstall, Start, Stop, Restart, Status, Preflight
```

The [package documentation](https://pkg.go.dev/github.com/lowaa/go-service-kit) covers every setting and its default.

## What the application keeps

The kit manages the service's lifecycle and reports whether it is installed, enabled and running. Configuration, health checks and readiness stay with the application: `Install` and `Restart` return once the process has started, not once it is ready.

## What to know

- **The service doesn't see the user's shell profile.** Resolve paths when you install, and pass them in `Env`. `InstalledEnv` and `InstalledBinary` read them back, to spot a shell that has since come to differ.
- **XDG base directories:** `NewXDGDirs` resolves `Config`, `Data`, `State` and `Cache`; `ResolveXDG` resolves one variable (such as `XDG_RUNTIME_DIR` with your own fallback) and reports whether the environment supplied it and any relative value it ignored. Unset, empty and relative values use the fallback, as the specification requires.
- **No secrets in `Env`, `Args` or `Settings`.** They are written to a file in the user's home (mode 0600), and any process of the user's can ask systemd for them.
- **Installing again is how a service is updated.** It rewrites the file and restarts the service. A changed `Name` or `Label` is another service: uninstall the old one first.
- **Values are escaped, or refused.** What a unit or plist can't carry as given, such as a newline, is an error from `New`. Only `Systemd.Settings` values are written in systemd's own syntax.
- **A service that must wait for something at boot,** such as a network address, needs `Restart.NoStartLimit`. A user unit can't depend on the system's network units.
- **Linger is reported, never switched on.** Without it, a systemd user service stops when the user's last session ends, and doesn't start at boot. `loginctl enable-linger` turns it on, for the whole account.
- **On macOS** an agent runs while the user is logged in at the Mac, and can't be installed over ssh alone.
- **On macOS, a reinstall or stop waits for the old process to go,** up to the stop timeout plus a margin: launchd takes no new plist for a job that is still stopping. An install, start or restart that fails with the service left off says so, and gives the `launchctl` command that starts it.

`servicekittest` has a fake command runner for an application's own tests.

## Tested on

The suite installs, restarts, crashes and uninstalls a real service under systemd in a container. launchd is covered by the rendered plists and the commands issued, and by `e2e/macos/reinstall.sh`, which a person runs on a Mac: it reinstalls a throwaway agent over its running self, or with `-mode stop-start` stops and starts it, 20 times by default and fails if any round left it off.

`CONTRIBUTING.md` covers the tests and checks.

## Licence

[MIT](LICENSE)
