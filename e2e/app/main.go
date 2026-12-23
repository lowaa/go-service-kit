// Command app is the service the e2e suite installs. At each start it tells
// the suite what it was given, through the FIFO named by E2E_REPORT, and then
// behaves as E2E_MODE says.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// Report is what the app sees at a start.
type Report struct {
	PID        int
	Executable string
	Args       []string
	Env        []string
	Dir        string
	// Status is /proc/self/status, which has the umask and NoNewPrivs.
	Status string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "app:", err)
		os.Exit(1)
	}
}

func run() error {
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	if err := report(); err != nil {
		return err
	}
	switch os.Getenv("E2E_MODE") {
	case "crash":
		return fmt.Errorf("asked to crash")
	case "stubborn":
		select {}
	}
	<-term
	return nil
}

func report() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return err
	}
	line, err := json.Marshal(&Report{
		PID: os.Getpid(), Executable: os.Args[0], Args: os.Args[1:], Env: os.Environ(), Dir: dir, Status: string(status),
	})
	if err != nil {
		return err
	}
	fifo, err := os.OpenFile(os.Getenv("E2E_REPORT"), os.O_WRONLY, 0) // #nosec G304 G703 -- the suite's own FIFO
	if err != nil {
		return err
	}
	_, err = fifo.Write(append(line, '\n'))
	if cerr := fifo.Close(); err == nil {
		err = cerr
	}
	return err
}
