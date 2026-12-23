// Package servicekittest has a fake servicekit.Runner, so tests drive a
// Manager without touching the real systemd or launchd.
package servicekittest

import (
	"context"
	"fmt"
	"strings"
	"sync"

	servicekit "github.com/lowaa/go-service-kit"
)

// Runner records every command and answers with what the test set. A
// command with no answer is an error, so a command the test didn't expect
// fails the code that ran it, not only a later look at the call list.
type Runner struct {
	mu       sync.Mutex
	calls    []string
	answers  map[string]answer
	prefixes []string
}

type answer struct {
	res servicekit.Result
	err error
}

// NewRunner returns a fake with no answers.
func NewRunner() *Runner { return &Runner{answers: map[string]answer{}} }

// NewHealthyRunner is a fake whose service manager is up and does what it is
// asked: every command a Manager runs for svc on host succeeds with no
// output, until the test answers it otherwise.
func NewHealthyRunner(svc *servicekit.Service, host *servicekit.Host) *Runner {
	r := NewRunner()
	if host.OS == servicekit.Darwin {
		domain := fmt.Sprintf("gui/%d", host.UID)
		r.AnswerOK("launchctl print "+domain, "launchctl print-disabled "+domain)
		for _, c := range []string{"enable", "bootout", "kickstart", "kickstart -k", "print"} {
			r.AnswerOK("launchctl " + c + " " + domain + "/" + svc.Launchd.Label)
		}
		// Followed by the plist's path.
		r.prefixes = append(r.prefixes, "launchctl bootstrap "+domain+" ")
		return r
	}
	r.AnswerOK(fmt.Sprintf("loginctl show-user %d -p Linger", host.UID),
		"systemctl --user show-environment", "systemctl --user daemon-reload")
	for _, c := range []string{"enable", "restart", "start", "stop", "is-active", "is-enabled", "disable --now"} {
		r.AnswerOK("systemctl --user " + c + " " + svc.Name + ".service")
	}
	return r
}

// Answer sets what the command line (name and args, space-joined) returns.
func (r *Runner) Answer(cmdline string, res *servicekit.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmdline] = answer{res: *res}
}

// AnswerOK makes each command line succeed with no output.
func (r *Runner) AnswerOK(cmdlines ...string) {
	for _, c := range cmdlines {
		r.Answer(c, &servicekit.Result{})
	}
}

// Fail makes the command line fail to run at all.
func (r *Runner) Fail(cmdline string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmdline] = answer{err: err}
}

// Run implements servicekit.Runner.
func (r *Runner) Run(_ context.Context, name string, args ...string) (*servicekit.Result, error) {
	cmdline := strings.Join(append([]string{name}, args...), " ")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, cmdline)
	if a, ok := r.answers[cmdline]; ok {
		if a.err != nil {
			return nil, a.err
		}
		return &a.res, nil
	}
	for _, p := range r.prefixes {
		if strings.HasPrefix(cmdline, p) {
			return &servicekit.Result{}, nil
		}
	}
	return nil, fmt.Errorf("servicekittest: no answer for %q", cmdline)
}

// Calls returns the command lines run so far, in order.
func (r *Runner) Calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// Reset forgets the calls, keeping the answers.
func (r *Runner) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = nil
}
