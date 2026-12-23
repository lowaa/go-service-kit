package servicekit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

// Result is what a command printed and how it exited.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Runner runs the service manager's commands. Tests substitute
// servicekittest's, so nothing touches a real one.
type Runner interface {
	// Run runs name, looked up on PATH, until ctx ends. A non-zero exit is
	// a Result, as `systemctl is-active` answers through it. The error is
	// for a command that couldn't run or that ctx ended.
	Run(ctx context.Context, name string, args ...string) (*Result, error)
}

// Exec runs commands for real.
type Exec struct{}

// outputDelay is how long a child that outlives a command may hold its
// output open.
const outputDelay = 2 * time.Second

// Run implements Runner.
func (Exec) Run(ctx context.Context, name string, args ...string) (*Result, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- the kit's own systemctl, loginctl and launchctl calls
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = outputDelay
	err := cmd.Run()
	// A killed command exits -1, which mustn't read as an answer.
	if ctxErr := ctx.Err(); err != nil && ctxErr != nil {
		return nil, fmt.Errorf("servicekit: %s %s: %w", name, strings.Join(args, " "), ctxErr)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
		return nil, fmt.Errorf("servicekit: running %s: %w", name, err)
	}
	return &Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: cmd.ProcessState.ExitCode()}, nil
}

// commandMargin is how much longer than the service's stop timeout a command
// may take: a stop or restart rightly waits for the service to stop.
const commandMargin = 30 * time.Second

// commander runs each command within a time limit, for a service manager
// that hangs (a stuck user bus, a launchd waiting on a prompt).
type commander struct {
	runner  Runner
	logger  *slog.Logger
	timeout time.Duration
}

func (c *commander) run(ctx context.Context, name string, args ...string) (*Result, error) {
	c.logger.Debug("service command", "command", name, "args", args)
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	return c.runner.Run(ctx, name, args...)
}

// must is run for a command whose failed exit is a failure.
func (c *commander) must(ctx context.Context, name string, args ...string) (*Result, error) {
	res, err := c.run(ctx, name, args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, exitError(res, name, args...)
	}
	return res, nil
}

func exitError(res *Result, name string, args ...string) error {
	return fmt.Errorf("servicekit: %s %s exited %d: %s", name, strings.Join(args, " "),
		res.ExitCode, strings.TrimSpace(res.Stderr))
}
