package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jmceara/fd-sdr/diag"
)

// startCheck is what the program does about the dongle drivers when it starts.
//
// The first start (no configuration file yet) is the one where people have not read anything, so it says so, shows
// what it found and, on a terminal, offers the setup when something is wrong. Later starts only log one line when
// something stops a dongle from working. It never stops the program from starting and never asks without a terminal
// (a service, a redirected input).
type startCheck struct {
	First    bool // no configuration file exists yet
	Terminal bool // a person is looking at the console and can answer
	OS       string
	In       io.Reader
	Out      io.Writer
	Logf     func(string, ...any)
	// Diagnose returns the report of the drivers (diag.Run on the real computer).
	Diagnose func(context.Context) diag.Report
	// Setup runs the same steps as `datalink setup`; it reports whether everything required is present.
	Setup func(context.Context) (bool, error)
}

func (c startCheck) run(ctx context.Context) {
	if !c.First {
		if rep := c.Diagnose(ctx); rep.Failed() {
			c.Logf("WARNING: something stops a dongle from working; run 'datalink doctor' to see what")
		} else if len(rep.Devices) == 0 {
			c.Logf("no dongle found on this computer (network receivers need none); run 'datalink doctor' if one is plugged in")
		}
		return
	}
	if !c.Terminal {
		c.Logf("first start: run 'datalink doctor' to check the dongle drivers, and open the page to choose the password")
		return
	}
	fmt.Fprintln(c.Out, "\nThis is the first time FD Datalink starts on this computer (there is no datalink.json yet).")
	fmt.Fprintln(c.Out, "Checking what a dongle needs to work; nothing is changed by the check.")
	fmt.Fprintln(c.Out)
	rep := c.Diagnose(ctx)
	rep.WriteText(c.Out)
	if !rep.Failed() {
		fmt.Fprintln(c.Out, "\nNext: open the address below and choose the administrator password.")
		return
	}
	if c.OS != "linux" {
		fmt.Fprintln(c.Out, "\nFix the lines marked [FAIL] above (they say how), plug the dongle in again and run: datalink doctor")
		fmt.Fprintln(c.Out, "The program starts anyway: a dongle can be fixed while it runs, and network receivers need none.")
		return
	}
	in := bufio.NewReader(c.In)
	if !confirm(ctx, in, c.Out, "\nRun the setup now (it installs what is missing and needs administrator rights)?") {
		fmt.Fprintln(c.Out, "Starting without it. Later, run: sudo datalink setup")
		return
	}
	if _, err := c.Setup(ctx); err != nil {
		c.Logf("setup failed: %v", err)
	}
}

// confirm asks a question and takes Enter, y, s, yes or sim as yes (the first start proposes the setup); n or no
// is no. The end of the input and a cancelled ctx mean no.
func confirm(ctx context.Context, in *bufio.Reader, out io.Writer, question string) bool {
	fmt.Fprintf(out, "%s [Y/n] ", question)
	answer := make(chan string, 1)
	go func() {
		defer func() { _ = recover() }()
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			line = "n"
		}
		answer <- line
	}()
	select {
	case <-ctx.Done():
		return false
	case line := <-answer:
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "", "y", "yes", "s", "sim":
			return true
		}
		return false
	}
}

// isTerminal reports a console on f: a character device, which a pipe or a file is not.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
