// Package servicekit installs and controls an application as a per-user
// service: a systemd user unit on Linux, a launchd agent on macOS.
//
// The application describes its service in a [Service] and gets a [Manager]
// from [New]. It keeps control of its own configuration, health checks and
// readiness: the kit reports whether the service is installed, enabled and
// running, never whether it is ready.
//
// A process under a service manager doesn't see the user's shell profile. An
// application that finds its files through environment variables should
// resolve them at install time and pass the result in [Service.Env], so that
// the service and the command line agree.
package servicekit
