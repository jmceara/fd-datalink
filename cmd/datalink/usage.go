package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/jmceara/fd-datalink/version"
)

// usage prints the help of the program: the commands, then the options of the start command. Every command also has
// its own -h.
func usage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, `FD Datalink %s: receives ACARS, VDL2 and HFDL and serves its own web interface.

Usage:
  datalink [options]            start the receiver and its web interface (the default command)
  datalink setup [-check] [-hfplus]
                                check what a local dongle needs; on Debian-like Linux, as root, install it
  datalink doctor [-v] [-json] [-config file] [-lib path] [-hfplus]
                                no dongle found? explains why: library, USB driver (WinUSB on Windows), access
                                rules; reads only and changes nothing (datalink -check is the same)

Options of the start command:
`, version.String())
	fs.PrintDefaults()
	fmt.Fprint(w, `
Run "datalink doctor -h" or "datalink setup -h" for the options of those commands.
The first start (no configuration file yet) shows the result of the dongle check and, on Linux, offers the setup.
`)
}
