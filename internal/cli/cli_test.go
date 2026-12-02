package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nichidori/mobi/internal/mobile"
)

type fakeController struct {
	result      mobile.ListResult
	selected    string
	selectedErr error
}

func (f *fakeController) ListDevices(context.Context) mobile.ListResult {
	return f.result
}

func (f *fakeController) SelectedID() (string, error) {
	return f.selected, f.selectedErr
}

func runCLI(t *testing.T, ctrl controller, args ...string) (code int, stdout, stderr string) {
	t.Helper()

	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut, ctrl)
	return code, out.String(), errOut.String()
}

func TestRunBasics(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no args prints usage", wantCode: 0, wantStdout: "Usage:"},
		{name: "help command", args: []string{"help"}, wantCode: 0, wantStdout: "Usage:"},
		{name: "help flag", args: []string{"-h"}, wantCode: 0, wantStdout: "Usage:"},
		{name: "version command", args: []string{"version"}, wantCode: 0, wantStdout: "mobi "},
		{name: "unknown command", args: []string{"nope"}, wantCode: 2, wantStderr: `unknown command "nope"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, &fakeController{}, tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(stdout, tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout, tt.wantStdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestDevicesListsAndMarksSelected(t *testing.T) {
	ctrl := &fakeController{
		selected: "a1b2c3d4",
		result: mobile.ListResult{
			Ready: 2,
			Devices: []mobile.Device{
				{ID: "a1b2c3d4", Name: "Pixel 7", Platform: mobile.PlatformAndroid, State: "device"},
				{ID: "e5f6a7b8", Name: "iPhone 15 Pro", Platform: mobile.PlatformIOS, State: "Booted"},
			},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "devices")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "* a1b2c3d4") {
		t.Errorf("stdout = %q, want selected marker", stdout)
	}
	if !strings.Contains(stdout, "Pixel 7") || !strings.Contains(stdout, "iPhone 15 Pro") {
		t.Errorf("stdout = %q, want both device names", stdout)
	}
}

func TestDevicesWarningsAndSelectedError(t *testing.T) {
	ctrl := &fakeController{
		selectedErr: errors.New("bad config"),
		result: mobile.ListResult{
			Ready:    1,
			Warnings: []error{errors.New("adb not found")},
			Devices:  []mobile.Device{{ID: "a1", Name: "Pixel", Platform: mobile.PlatformAndroid}},
		},
	}

	code, _, stderr := runCLI(t, ctrl, "devices")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "adb not found") {
		t.Errorf("stderr = %q, want driver warning", stderr)
	}
	if !strings.Contains(stderr, "bad config") {
		t.Errorf("stderr = %q, want selected-device warning", stderr)
	}
}

func TestDevicesNoDevices(t *testing.T) {
	code, stdout, stderr := runCLI(t, &fakeController{result: mobile.ListResult{Ready: 1}}, "devices")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "No devices found.") {
		t.Errorf("stdout = %q, want no devices message", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestDevicesNoTools(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Warnings: []error{errors.New("adb not found"), errors.New("xcrun not found")},
		},
	}

	code, _, stderr := runCLI(t, ctrl, "devices")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "no supported platform tools found") {
		t.Errorf("stderr = %q, want no-tools message", stderr)
	}
}

func TestDevicesRejectsExtraArgs(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "devices", "extra")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unexpected argument") {
		t.Errorf("stderr = %q, want unexpected argument", stderr)
	}
}

func TestDevicesHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "devices", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi devices") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}
