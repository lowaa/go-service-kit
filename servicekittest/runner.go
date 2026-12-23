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
	answers  map[string]*answers
	prefixes []string
	job      *launchdJob
}

type answer struct {
	res servicekit.Result
	err error
}

// answers are a command's answers in turn, the last for every call after.
type answers struct {
	list []answer
	next int
}

func (a *answers) take() answer {
	got := a.list[a.next]
	if a.next < len(a.list)-1 {
		a.next++
	}
	return got
}

// launchdJob is the healthy runner's launchd job: loaded until booted out,
// and again once bootstrapped, as `launchctl print` then reports. Without
// it a reinstall, which waits for the old job to go, would wait for ever.
type launchdJob struct {
	print, bootout, bootstrap string
	loaded                    bool
}

// notLoaded is `launchctl print` of a job launchd doesn't have.
var notLoaded = servicekit.Result{ExitCode: 113, Stderr: "Could not find service"}

// NewRunner returns a fake with no answers.
func NewRunner() *Runner { return &Runner{answers: map[string]*answers{}} }

// NewHealthyRunner is a fake whose service manager is up and does what it is
// asked: every command a Manager runs for svc on host succeeds with no
// output, until the test answers it otherwise. On macOS the job starts
// loaded; `launchctl print` of it then fails as for a job that isn't, from a
// successful bootout until a successful bootstrap.
func NewHealthyRunner(svc *servicekit.Service, host *servicekit.Host) *Runner {
	r := NewRunner()
	if host.OS == servicekit.Darwin {
		domain := fmt.Sprintf("gui/%d", host.UID)
		target := domain + "/" + svc.Launchd.Label
		r.AnswerOK("launchctl print "+domain, "launchctl print-disabled "+domain)
		for _, c := range []string{"enable", "bootout", "kickstart", "kickstart -k"} {
			r.AnswerOK("launchctl " + c + " " + target)
		}
		// Followed by the plist's path.
		bootstrap := "launchctl bootstrap " + domain + " "
		r.prefixes = append(r.prefixes, bootstrap)
		r.job = &launchdJob{print: "launchctl print " + target, bootout: "launchctl bootout " + target, bootstrap: bootstrap, loaded: true}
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
func (r *Runner) Answer(cmdline string, res *servicekit.Result) { r.AnswerSequence(cmdline, res) }

// AnswerSequence sets what the command line returns at each call in turn:
// the last result answers every call after it, e.g. a job still loaded at
// the first two looks and gone at the third. A launchd Manager looks at
// `launchctl print` of its job after a bootout until the job has gone, so a
// test that answers it as loaded should answer it so only until then: an
// answer that never changes has the Manager wait out the stop timeout.
func (r *Runner) AnswerSequence(cmdline string, results ...*servicekit.Result) {
	if len(results) == 0 {
		panic("servicekittest: AnswerSequence needs a result")
	}
	list := make([]answer, len(results))
	for i, res := range results {
		list[i] = answer{res: *res}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmdline] = &answers{list: list}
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
	r.answers[cmdline] = &answers{list: []answer{{err: err}}}
}

// Run implements servicekit.Runner.
func (r *Runner) Run(_ context.Context, name string, args ...string) (*servicekit.Result, error) {
	cmdline := strings.Join(append([]string{name}, args...), " ")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, cmdline)
	res, err := r.answer(cmdline)
	if err == nil && res.ExitCode == 0 && r.job != nil {
		r.job.ran(cmdline)
	}
	return res, err
}

func (r *Runner) answer(cmdline string) (*servicekit.Result, error) {
	if a, ok := r.answers[cmdline]; ok {
		got := a.take()
		if got.err != nil {
			return nil, got.err
		}
		return &got.res, nil
	}
	if r.job != nil && cmdline == r.job.print {
		if r.job.loaded {
			return &servicekit.Result{}, nil
		}
		res := notLoaded
		return &res, nil
	}
	for _, p := range r.prefixes {
		if strings.HasPrefix(cmdline, p) {
			return &servicekit.Result{}, nil
		}
	}
	return nil, fmt.Errorf("servicekittest: no answer for %q", cmdline)
}

func (j *launchdJob) ran(cmdline string) {
	switch {
	case cmdline == j.bootout:
		j.loaded = false
	case strings.HasPrefix(cmdline, j.bootstrap):
		j.loaded = true
	}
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
