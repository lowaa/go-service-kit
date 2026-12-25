// Command soak reinstalls a throwaway launchd agent over its running self,
// or stops and starts it, again and again, on a real Mac, and says whether
// each round left it running. reinstall.sh builds and runs it. `soak serve`
// is the agent.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	servicekit "github.com/lowaa/go-service-kit"
)

const (
	label = "com.example.servicekit-soak"
	// settle is how long a reinstalled agent may take to be up again.
	settle = 20 * time.Second
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "soak serve:", err)
			os.Exit(1)
		}
		return
	}
	mode := flag.String("mode", "reinstall", "reinstall or stop-start")
	n := flag.Int("n", 20, "rounds")
	stopDelay := flag.Duration("stop-delay", 2*time.Second, "how long the agent takes to stop after SIGTERM")
	verbose := flag.Bool("v", false, "log every launchctl command")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *mode != "reinstall" && *mode != "stop-start" {
		fmt.Fprintln(os.Stderr, "soak: -mode must be reinstall or stop-start")
		os.Exit(2)
	}
	s, err := newSoak(*stopDelay, *verbose)
	if err == nil {
		err = s.run(ctx, *mode, *n)
		if cerr := s.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "soak:", err)
		os.Exit(1)
	}
}

// serve is the agent: it writes its pid where the soak looks, and takes a
// while to stop, as a real service flushing its state does. That is the
// window in which a reinstall used to find the old job still loaded.
func serve() error {
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	pidFile := os.Getenv("SOAK_PID")
	tmp := pidFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil { // #nosec G703 -- the soak's own file, named in the plist it wrote
		return err
	}
	if err := os.Rename(tmp, pidFile); err != nil { // #nosec G703 -- as above
		return err
	}
	<-term
	delay, err := time.ParseDuration(os.Getenv("SOAK_STOP_DELAY"))
	if err != nil {
		return err
	}
	time.Sleep(delay)
	return nil
}

// soak is the agent installed under the user's home, and what it takes to
// remove it.
type soak struct {
	dir string
	mgr servicekit.Manager
	out io.Writer
}

func newSoak(stopDelay time.Duration, verbose bool) (*soak, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("this drives the real launchd: run it on a Mac")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	s := &soak{dir: filepath.Join(home, ".servicekit-soak"), out: os.Stdout}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	logLevel := slog.LevelInfo
	if verbose {
		logLevel = slog.LevelDebug
	}
	s.mgr, err = servicekit.New(&servicekit.Service{
		Name:   "servicekit-soak",
		Binary: self,
		Args:   []string{"serve"},
		Env: []servicekit.EnvVar{
			{Name: "SOAK_PID", Value: s.pidFile()},
			{Name: "SOAK_STOP_DELAY", Value: stopDelay.String()},
		},
		WorkingDir:  s.dir,
		StopTimeout: stopDelay + 10*time.Second,
		Launchd:     servicekit.Launchd{Label: label, LogFile: filepath.Join(s.dir, "agent.log")},
	}, &servicekit.Options{Logger: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel}))})
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(s.dir))
	}
	return s, nil
}

func (s *soak) pidFile() string { return filepath.Join(s.dir, "pid") }

func (s *soak) run(ctx context.Context, mode string, n int) error {
	if _, err := s.mgr.Install(ctx); err != nil {
		return fmt.Errorf("the first install: %w", err)
	}
	if _, err := s.waitUp(ctx, ""); err != nil {
		return fmt.Errorf("the first install: %w", err)
	}
	noun := "reinstalls"
	if mode == "stop-start" {
		noun = "stop/starts"
	}
	failed := 0
	for i := 1; i <= n && ctx.Err() == nil; i++ {
		old := s.pid()
		began := time.Now()
		pid, err := s.round(ctx, mode, old)
		took := time.Since(began).Round(100 * time.Millisecond)
		if err == nil {
			_, _ = fmt.Fprintf(s.out, "%2d/%d ok in %s (pid %s -> %s)\n", i, n, took, old, pid)
			continue
		}
		failed++
		_, _ = fmt.Fprintf(s.out, "%2d/%d FAILED after %s: %v\n", i, n, took, err)
		// Up again for the next round, so one failure doesn't fail the rest.
		if err := s.mgr.Restart(ctx); err != nil {
			return fmt.Errorf("couldn't start it again after a failure: %w", err)
		}
		if _, err := s.waitUp(ctx, ""); err != nil {
			return fmt.Errorf("couldn't start it again after a failure: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(s.out, "%d of %d %s left the service running\n", n-failed, n, noun)
	if failed > 0 {
		return fmt.Errorf("%d of %d %s failed", failed, n, noun)
	}
	return nil
}

// round runs one reinstall or stop/start and waits for the new process.
func (s *soak) round(ctx context.Context, mode, old string) (string, error) {
	var err error
	switch mode {
	case "reinstall":
		_, err = s.mgr.Install(ctx)
	case "stop-start":
		if err = s.mgr.Stop(ctx); err == nil {
			err = s.mgr.Start(ctx)
		}
	default:
		return "", fmt.Errorf("unknown mode %q", mode)
	}
	if err != nil {
		return "", err
	}
	return s.waitUp(ctx, old)
}

func (s *soak) pid() string {
	b, err := os.ReadFile(s.pidFile())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// waitUp waits for launchd to report the agent running, with a pid other
// than old: a new process, not the old one still on its way out.
func (s *soak) waitUp(ctx context.Context, old string) (string, error) {
	deadline := time.Now().Add(settle)
	for {
		st, err := s.mgr.Status(ctx)
		if err != nil {
			return "", err
		}
		if pid := s.pid(); st.Running && pid != "" && pid != old {
			return pid, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("not running %s later: launchd says %q, pid file %q", settle, st.State, s.pid())
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Close uninstalls the agent and removes its directory.
func (s *soak) Close() error {
	// Not the run's context, which may have ended.
	err := s.mgr.Uninstall(context.Background())
	if errors.Is(err, servicekit.ErrNotInstalled) {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("uninstalling %s: %w (`launchctl bootout gui/$(id -u)/%s; rm %s` removes it)",
			label, err, label, s.mgr.UnitPath())
	}
	return os.RemoveAll(s.dir)
}
