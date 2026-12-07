// Package setup checks, and on Debian-like Linux installs, what the receiver
// needs to read a local receiver: for an RTL-SDR dongle the librtlsdr library,
// the USB access rule and the removal of the DVB-T television driver that claims
// the dongle; for an Airspy HF+, when asked, libairspyhf and its USB rule.
// Network receivers need none of it.
package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

const (
	rulePath      = "/etc/udev/rules.d/60-fd-rtlsdr.rules"
	rule          = `SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2838", MODE="0660", GROUP="plugdev", TAG+="uaccess"` + "\n"
	blacklistPath = "/etc/modprobe.d/fd-rtlsdr-blacklist.conf"
	blacklist     = "blacklist dvb_usb_rtl28xxu\n"
	hfRulePath    = "/etc/udev/rules.d/60-fd-airspyhf.rules"
	hfRule        = `SUBSYSTEM=="usb", ATTRS{idVendor}=="03eb", ATTRS{idProduct}=="800c", MODE="0660", GROUP="plugdev", TAG+="uaccess"` + "\n"
)

// System is what the checks ask of the computer; tests replace it.
type System struct {
	OS      string
	Root    bool
	Library func() bool // librtlsdr can be loaded
	// HFPlus, when set, also asks for an Airspy HF+; it reports whether libairspyhf can be loaded.
	HFPlus func() bool
	Exists func(path string) bool
	Write  func(path, content string) error
	Run    func(ctx context.Context, name string, args ...string) error
}

// Host is the computer the program runs on; library reports whether librtlsdr loads.
func Host(goos string, library func() bool, out io.Writer) System {
	return System{
		OS:      goos,
		Root:    os.Geteuid() == 0,
		Library: library,
		Exists:  func(p string) bool { _, err := os.Stat(p); return err == nil },
		Write:   func(p, c string) error { return os.WriteFile(p, []byte(c), 0o644) },
		Run: func(ctx context.Context, name string, args ...string) error {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdout, cmd.Stderr = out, out
			return cmd.Run()
		},
	}
}

type step struct {
	text  string
	done  bool
	apply func(context.Context) error
}

func steps(s System) []step {
	if s.OS != "linux" {
		out := []step{{text: "librtlsdr (put rtlsdr.dll or librtlsdr next to the program; on Windows also install the WinUSB driver with Zadig)", done: s.Library()}}
		if s.HFPlus != nil {
			out = append(out, step{text: "libairspyhf for the Airspy HF+ (on Windows put the 64-bit airspyhf.dll and libusb-1.0.dll next to the program, in native\\ or in %LOCALAPPDATA%\\FD\\native; on macOS: brew install airspyhf)", done: s.HFPlus()})
		}
		return out
	}
	out := []step{
		{"librtlsdr library", s.Library(), func(ctx context.Context) error { return s.Run(ctx, "apt-get", "install", "-y", "rtl-sdr") }},
		{"USB access rule " + rulePath, s.Exists(rulePath), func(ctx context.Context) error {
			if err := s.Write(rulePath, rule); err != nil {
				return err
			}
			return s.Run(ctx, "udevadm", "control", "--reload-rules")
		}},
		{"DVB-T driver blocked " + blacklistPath, s.Exists(blacklistPath), func(context.Context) error { return s.Write(blacklistPath, blacklist) }},
	}
	if s.HFPlus != nil {
		out = append(out,
			step{"libairspyhf library (Airspy HF+)", s.HFPlus(), func(ctx context.Context) error { return s.Run(ctx, "apt-get", "install", "-y", "libairspyhf1") }},
			step{"USB access rule " + hfRulePath, s.Exists(hfRulePath), func(ctx context.Context) error {
				if err := s.Write(hfRulePath, hfRule); err != nil {
					return err
				}
				return s.Run(ctx, "udevadm", "control", "--reload-rules")
			}})
	}
	return out
}

// Run reports every requirement and, unless checkOnly, installs the missing
// ones (Linux, as root). It returns false when something is still missing.
func Run(ctx context.Context, s System, checkOnly bool, out io.Writer) (bool, error) {
	var missing []step
	for _, st := range steps(s) {
		tag := "[ok]     "
		if !st.done {
			tag = "[missing]"
			missing = append(missing, st)
		}
		fmt.Fprintf(out, "%s %s\n", tag, st.text)
	}
	if len(missing) == 0 {
		return true, nil
	}
	if checkOnly || s.OS != "linux" {
		return false, nil
	}
	if !s.Root {
		fmt.Fprintln(out, "Run again as root to install: sudo fd-datalink setup")
		return false, nil
	}
	var done []string
	for _, st := range missing {
		if err := st.apply(ctx); err != nil {
			return false, fmt.Errorf("setup: %s: %w", st.text, err)
		}
		done = append(done, st.text)
	}
	fmt.Fprintf(out, "Installed: %s. Unplug and plug the dongle again.\n", strings.Join(done, "; "))
	return true, nil
}
