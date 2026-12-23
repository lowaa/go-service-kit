# go-service-kit

A planned Go library for managing per-user services through systemd on Linux
and launchd on macOS. The package name will be `servicekit`.

The first consumers will be Slop-bot and Slop Tickets. Each application will
supply its foreground command and keep control of its configuration, health
checks and application-specific status. The library will manage the service
lifecycle and report whether the service is installed, enabled and running.

No Go API has been released yet.
