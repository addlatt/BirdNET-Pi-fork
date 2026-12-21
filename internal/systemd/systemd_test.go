package systemd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// stubSystemctl puts a fake systemctl on PATH. Only the given services are
// enabled; actions on "fail" exit non-zero. It returns the actions performed.
func stubSystemctl(t *testing.T, fail string, enabled ...string) func() []string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `#!/bin/sh
if [ "$1" = is-enabled ]; then case " ` + strings.Join(enabled, " ") + ` " in *" $3 "*) exit 0;; esac; exit 1; fi
echo "$2 $3" >> ` + calls + `
[ "$3" != "` + fail + `" ] || { echo denied; exit 1; }
`
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return func() []string {
		data, _ := os.ReadFile(calls)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

func TestRestartAllSkipsDisabledAndContinuesPastFailures(t *testing.T) {
	calls := stubSystemctl(t, Recording, Recording, Analysis)
	err := RestartAll(context.Background())
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("expected the systemctl error, got %v", err)
	}
	want := []string{"restart " + Recording, "restart " + Analysis}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestEnableUsesHelperUnit(t *testing.T) {
	calls := stubSystemctl(t, "")
	if err := Run(context.Background(), "disable", Recording); err != nil {
		t.Fatal(err)
	}
	want := []string{"start birdnet-disable@" + Recording}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestActiveRecorder(t *testing.T) {
	stubSystemctl(t, "", Recording)
	if got := ActiveRecorder(context.Background()); got != Recording {
		t.Errorf("got %s", got)
	}
	stubSystemctl(t, "", CustomRecording)
	if got := ActiveRecorder(context.Background()); got != CustomRecording {
		t.Errorf("got %s", got)
	}
}

func TestPolkitRuleCoversEveryService(t *testing.T) {
	rule, err := os.ReadFile("../../deployment/birdnet-services.rules")
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range append([]string{WebTerminal}, restartOrder...) {
		if !strings.Contains(string(rule), `"`+service+`"`) {
			t.Errorf("%s is missing from the polkit rule", service)
		}
	}
}
