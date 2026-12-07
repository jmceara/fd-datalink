// Package deploy_test guards the launch scripts and the service unit: encoding
// rules (LF, no BOM, ASCII-only PowerShell) and the names the release tool packs.
package deploy_test

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestScriptsAreLFWithoutBOM(t *testing.T) {
	for _, n := range []string{"run.sh", "run.ps1", "fd-datalink.service"} {
		b := read(t, n)
		if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
			t.Errorf("%s has a BOM", n)
		}
		// PowerShell scripts are CRLF (.gitattributes).
		if n != "run.ps1" && bytes.Contains(b, []byte("\r")) {
			t.Errorf("%s has CR line endings", n)
		}
	}
}

func TestPowerShellIsASCII(t *testing.T) {
	for i, c := range read(t, "run.ps1") {
		if c > 0x7F {
			t.Fatalf("run.ps1 byte %d is not ASCII", i)
		}
	}
}

func TestScriptsNameTheReleaseBinaries(t *testing.T) {
	sh := string(read(t, "run.sh"))
	for _, n := range []string{"fd-datalink-linux-amd64", "fd-datalink-linux-arm64"} {
		if !strings.Contains(sh, n) {
			t.Errorf("run.sh does not name %s", n)
		}
	}
	if !strings.Contains(string(read(t, "run.ps1")), "fd-datalink-windows-amd64.exe") {
		t.Error("run.ps1 does not name the Windows binary")
	}
}

func TestServiceRunsTheBinary(t *testing.T) {
	if !strings.Contains(string(read(t, "fd-datalink.service")), "ExecStart=/opt/fd/datalink/fd-datalink") {
		t.Error("unit does not start the binary")
	}
}
