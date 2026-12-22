package rdp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The reason a session died is printed just before the client exits, so all of
// it has to be there once Wait returns.
func TestLaunch_ClientExitsAtOnce_OutputIsCompleteAfterWait(t *testing.T) {
	client := filepath.Join(t.TempDir(), "client")
	script := "#!/bin/sh\nhead -c 6000 /dev/zero | tr '\\0' x\necho LAST-LINE >&2\nexit 1\n"
	if err := os.WriteFile(client, []byte(script), 0o700); err != nil {
		t.Fatalf("write client: %v", err)
	}
	for range 100 {
		session, err := Launch(Target{Host: "h"}, Options{Executable: client})
		if err != nil {
			t.Fatalf("Launch: %v", err)
		}
		_ = session.Wait() // the script exits with an error on purpose
		if output := session.Output(); !strings.Contains(output, "LAST-LINE") {
			t.Fatalf("output lost its end: %d bytes", len(output))
		}
	}
}
