package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nichidori/mobi/internal/mobile"
)

type fakeController struct {
	result      mobile.ListResult
	selected    string
	selectedErr error

	selectDevice mobile.Device
	selectErr    error
	gotSelectID  string

	startDevice mobile.Device
	startErr    error
	gotStartID  string
	gotWait     bool
	gotTimeout  time.Duration

	stopDevice     mobile.Device
	stopErr        error
	gotStopID      string
	gotStopWait    bool
	gotStopTimeout time.Duration

	launchDevice mobile.Device
	launchErr    error
	gotLaunchPkg string

	uninstallDevice mobile.Device
	uninstallErr    error
	gotUninstallPkg string

	resetDevice mobile.Device
	resetReport mobile.ResetReport
	resetErr    error
	gotResetPkg string

	logDevice mobile.Device
	logErr    error
	logFunc   func(stdout, stderr io.Writer) error
	gotLogPkg string
}

func (f *fakeController) ListDevices(context.Context) mobile.ListResult {
	return f.result
}

func (f *fakeController) SelectedID() (string, error) {
	return f.selected, f.selectedErr
}

func (f *fakeController) SelectDevice(_ context.Context, id string) (mobile.Device, error) {
	f.gotSelectID = id
	return f.selectDevice, f.selectErr
}

func (f *fakeController) Start(_ context.Context, id string, wait bool, timeout time.Duration) (mobile.Device, error) {
	f.gotStartID = id
	f.gotWait = wait
	f.gotTimeout = timeout
	return f.startDevice, f.startErr
}

func (f *fakeController) Stop(_ context.Context, id string, wait bool, timeout time.Duration) (mobile.Device, error) {
	f.gotStopID = id
	f.gotStopWait = wait
	f.gotStopTimeout = timeout
	return f.stopDevice, f.stopErr
}

func (f *fakeController) Launch(_ context.Context, pkg string) (mobile.Device, error) {
	f.gotLaunchPkg = pkg
	return f.launchDevice, f.launchErr
}

func (f *fakeController) Uninstall(_ context.Context, pkg string) (mobile.Device, error) {
	f.gotUninstallPkg = pkg
	return f.uninstallDevice, f.uninstallErr
}

func (f *fakeController) Reset(_ context.Context, pkg string) (mobile.Device, mobile.ResetReport, error) {
	f.gotResetPkg = pkg
	return f.resetDevice, f.resetReport, f.resetErr
}

func (f *fakeController) Log(_ context.Context, pkg string, stdout, stderr io.Writer) (mobile.Device, error) {
	f.gotLogPkg = pkg
	if f.logFunc != nil {
		return f.logDevice, f.logFunc(stdout, stderr)
	}
	return f.logDevice, f.logErr
}

func hasTrailingMarker(output, lastColumn string) bool {
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasSuffix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[len(fields)-2] == lastColumn {
			return true
		}
	}
	return false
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

	code, stdout, stderr := runCLI(t, ctrl, "device", "list", "-a")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "ID") {
		t.Errorf("stdout = %q, want table to start with ID and no left padding", stdout)
	}

	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("stdout has %d lines, want 3: %q", len(lines), stdout)
	}
	if strings.Contains(lines[0], "SELECTED") {
		t.Errorf("header = %q, want no title for marker column", lines[0])
	}
	if !strings.HasSuffix(lines[1], "*") {
		t.Errorf("selected row = %q, want trailing marker", lines[1])
	}
	if strings.HasSuffix(lines[2], "*") {
		t.Errorf("unselected row = %q, want no trailing marker", lines[2])
	}
	if !strings.Contains(stdout, "Pixel 7") || !strings.Contains(stdout, "iPhone 15 Pro") {
		t.Errorf("stdout = %q, want both device names", stdout)
	}
}

func TestDevicesUnifiedStateOutput(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready: 4,
			Devices: []mobile.Device{
				{ID: "and1", Name: "Pixel 7", Platform: mobile.PlatformAndroid, Serial: "emulator-5554", State: "device"},
				{ID: "ios1", Name: "iPhone 18 Pro", Platform: mobile.PlatformIOS, State: "Booted"},
				{ID: "ios2", Name: "iPhone 18 Pro", Platform: mobile.PlatformIOS, State: "Shutdown"},
				{ID: "and2", Name: "Pixel 8", Platform: mobile.PlatformAndroid, State: "offline"},
			},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "list", "-a")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}

	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("stdout has %d lines, want header + 4 rows: %q", len(lines), stdout)
	}
	if !reflect.DeepEqual(strings.Fields(lines[0]), []string{"ID", "PLATFORM", "NAME", "TYPE", "STATE"}) {
		t.Errorf("header = %q, want unified STATE column", lines[0])
	}

	wantStates := []string{"running", "running", "stopped", "offline"}
	for i, want := range wantStates {
		fields := strings.Fields(lines[i+1])
		if len(fields) < 4 {
			t.Fatalf("row = %q, want fields", lines[i+1])
		}
		got := fields[len(fields)-1]
		if got != want {
			t.Errorf("row %d STATE = %q, want %q; row=%q", i+1, got, want, lines[i+1])
		}
	}

	if !strings.Contains(lines[1], "running") || !strings.Contains(lines[2], "running") {
		t.Errorf("running devices do not have same STATE output: %q", lines)
	}
	if strings.Contains(stdout, "Booted") || strings.Contains(stdout, "Shutdown") || strings.Contains(stdout, " STATE=device") || strings.Contains(stdout, "\tdevice") {
		t.Errorf("stdout contains raw platform state instead of unified label: %q", stdout)
	}
}

func TestDevicesDefaultsToRunningAndAllFlagIncludesOthers(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready: 2,
			Devices: []mobile.Device{
				{ID: "and1", Name: "Pixel", Platform: mobile.PlatformAndroid, State: "device"},
				{ID: "and2", Name: "Pixel", Platform: mobile.PlatformAndroid, State: "offline"},
				{ID: "ios1", Name: "iPhone", Platform: mobile.PlatformIOS, State: "Booted"},
				{ID: "ios2", Name: "iPhone", Platform: mobile.PlatformIOS, State: "Shutdown"},
			},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("default output has %d lines, want header + 2 running rows: %q", len(lines), stdout)
	}
	if strings.Contains(stdout, "offline") || strings.Contains(stdout, "stopped") {
		t.Fatalf("default output includes non-running devices: %q", stdout)
	}

	for _, args := range [][]string{{"device", "list", "-a"}, {"device", "list", "--all"}} {
		code, stdout, stderr = runCLI(t, ctrl, args...)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 for %v (stderr %q)", code, args, stderr)
		}
		lines = strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		if len(lines) != 5 {
			t.Fatalf("%v output has %d lines, want header + 4 rows: %q", args, len(lines), stdout)
		}
		if !strings.Contains(stdout, "offline") || !strings.Contains(stdout, "stopped") {
			t.Fatalf("%v output missing non-running devices: %q", args, stdout)
		}
	}
}

func TestDevicesIncludesSelectedNonRunningWithMarker(t *testing.T) {
	ctrl := &fakeController{
		selected: "c3d4",
		result: mobile.ListResult{
			Ready: 1,
			Devices: []mobile.Device{
				{ID: "a1b2", Name: "Pixel 7", Platform: mobile.PlatformAndroid, Kind: mobile.KindDevice, State: "device"},
				{ID: "c3d4", Name: "iPhone 18 Pro", Platform: mobile.PlatformIOS, Kind: mobile.KindSimulator, State: "Shutdown"},
				{ID: "e5f6", Name: "Pixel 8", Platform: mobile.PlatformAndroid, Kind: mobile.KindDevice, State: "offline"},
			},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}

	if !strings.Contains(stdout, "iPhone 18 Pro") {
		t.Fatalf("stdout = %q, want selected non-running device", stdout)
	}
	if !hasTrailingMarker(stdout, "stopped") {
		t.Fatalf("stdout = %q, want * after last column for selected device", stdout)
	}
	if strings.Contains(stdout, "e5f6") || strings.Contains(stdout, "Pixel 8") {
		t.Fatalf("stdout = %q, want unselected non-running devices hidden", stdout)
	}
	if strings.Contains(stdout, "No running devices found") {
		t.Fatalf("stdout = %q, should render selected hidden device table", stdout)
	}
}

func TestDevicesSelectedNonRunningWithNoRunningDevices(t *testing.T) {
	ctrl := &fakeController{
		selected: "c3d4",
		result: mobile.ListResult{
			Ready:   1,
			Devices: []mobile.Device{{ID: "c3d4", Name: "iPhone 18 Pro", Platform: mobile.PlatformIOS, Kind: mobile.KindSimulator, State: "Shutdown"}},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "d")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !hasTrailingMarker(stdout, "stopped") || strings.Contains(stdout, "No running devices found") {
		t.Fatalf("stdout = %q, want selected stopped device with trailing *", stdout)
	}
}

func TestDevicesUnselectedNonRunningRemainsHidden(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready:   1,
			Devices: []mobile.Device{{ID: "ios1", Name: "iPhone", Platform: mobile.PlatformIOS, State: "Shutdown"}},
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `No running devices found. Use "mobi device list -a" to list all devices.`) {
		t.Fatalf("stdout = %q, want no-running message", stdout)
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

	code, _, stderr := runCLI(t, ctrl, "device", "list")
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
	code, stdout, stderr := runCLI(t, &fakeController{result: mobile.ListResult{Ready: 1}}, "device", "list")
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

	code, _, stderr := runCLI(t, ctrl, "device", "list")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "no supported platform tools found") {
		t.Errorf("stderr = %q, want no-tools message", stderr)
	}
}

func TestDevicesRejectsExtraArgs(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "device", "list", "extra")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unexpected argument") {
		t.Errorf("stderr = %q, want unexpected argument", stderr)
	}
}

func TestDevicesHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "device", "list", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi device list") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}

func TestDeviceAliasAndDefaultList(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready:   1,
			Devices: []mobile.Device{{ID: "a1b2", Name: "Pixel 7", Platform: mobile.PlatformAndroid, Kind: mobile.KindDevice, State: "device"}},
		},
	}

	canonicalCode, canonical, canonicalErr := runCLI(t, ctrl, "device", "list")
	if canonicalCode != 0 {
		t.Fatalf("canonical exit code = %d, stderr=%q", canonicalCode, canonicalErr)
	}

	for _, args := range [][]string{{"device"}, {"d"}, {"d", "list"}} {
		code, stdout, stderr := runCLI(t, ctrl, args...)
		if code != 0 {
			t.Fatalf("%v exit code = %d, stderr=%q", args, code, stderr)
		}
		if stdout != canonical {
			t.Fatalf("%v output = %q, want %q", args, stdout, canonical)
		}
	}
}

func TestDeviceAliasDoesNotConfuseAppDomain(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready:   1,
			Devices: []mobile.Device{{ID: "a1b2", Name: "Pixel 7", Platform: mobile.PlatformAndroid, State: "device"}},
		},
	}

	code, stdout, _ := runCLI(t, ctrl, "d", "list")
	if code != 0 || !strings.Contains(stdout, "Pixel 7") {
		t.Fatalf("mobi d list output = %q code=%d", stdout, code)
	}

	code, _, _ = runCLI(t, ctrl, "a", "launch", "com.example")
	if code != 0 || ctrl.gotLaunchPkg != "com.example" {
		t.Fatalf("mobi a launch code=%d pkg=%q", code, ctrl.gotLaunchPkg)
	}
}

func TestDeviceAliasAllFlag(t *testing.T) {
	ctrl := &fakeController{
		result: mobile.ListResult{
			Ready: 1,
			Devices: []mobile.Device{
				{ID: "a1b2", Name: "Pixel 7", Platform: mobile.PlatformAndroid, State: "device"},
				{ID: "c3d4", Name: "Pixel 7", Platform: mobile.PlatformAndroid, State: "offline"},
			},
		},
	}

	for _, args := range [][]string{{"d", "-a"}, {"device", "-a"}, {"d", "list", "-a"}, {"d", "--all"}} {
		code, stdout, stderr := runCLI(t, ctrl, args...)
		if code != 0 {
			t.Fatalf("%v exit code = %d, stderr=%q", args, code, stderr)
		}
		if !strings.Contains(stdout, "offline") {
			t.Fatalf("%v output = %q, want non-running device", args, stdout)
		}
	}
}

func TestAppAliasRequiresSubcommand(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "a")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "mobi app: missing subcommand") {
		t.Fatalf("stderr = %q, want app missing subcommand", stderr)
	}
}

func TestSetDevice(t *testing.T) {
	ctrl := &fakeController{
		selectDevice: mobile.Device{
			ID:       "a1b2c3d4",
			Name:     "Pixel 7",
			Platform: mobile.PlatformAndroid,
			State:    "device",
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "set", "a1b2c3d4")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotSelectID != "a1b2c3d4" {
		t.Errorf("SelectDevice() id = %q, want a1b2c3d4", ctrl.gotSelectID)
	}
	if !strings.Contains(stdout, "Selected Pixel 7 (a1b2c3d4, android)") {
		t.Errorf("stdout = %q, want selection confirmation", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestSetDeviceWarnsWhenNotReady(t *testing.T) {
	ctrl := &fakeController{
		selectDevice: mobile.Device{
			ID:       "a1b2c3d4",
			Name:     "Pixel 7",
			Platform: mobile.PlatformAndroid,
			State:    "unauthorized",
		},
	}

	code, _, stderr := runCLI(t, ctrl, "device", "set", "a1b2c3d4")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, `device is "unauthorized"`) {
		t.Errorf("stderr = %q, want not-ready warning", stderr)
	}
}

func TestSetDeviceUnknown(t *testing.T) {
	ctrl := &fakeController{selectErr: errors.New("device not found")}

	code, _, stderr := runCLI(t, ctrl, "device", "set", "nope")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "device not found") {
		t.Errorf("stderr = %q, want error", stderr)
	}
}

func TestSetDeviceUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing subcommand", args: []string{"device", "set"}},
		{name: "missing id", args: []string{"device", "set"}},
		{name: "extra args", args: []string{"device", "set", "a", "b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, &fakeController{}, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, "mobi device set") {
				t.Errorf("stderr = %q, want usage", stderr)
			}
		})
	}
}

func TestSetHelp(t *testing.T) {
	code, stdout, _ := runCLI(t, &fakeController{}, "device", "set", "help")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "mobi device set") {
		t.Errorf("stdout = %q, want usage", stdout)
	}
}

func TestStartDefaultsAndFlags(t *testing.T) {
	ctrl := &fakeController{
		startDevice: mobile.Device{ID: "ios1", Name: "iPhone 18 Pro", Kind: mobile.KindSimulator},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "start", "ios1")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotStartID != "ios1" {
		t.Fatalf("Start() id = %q, want ios1", ctrl.gotStartID)
	}
	if !ctrl.gotWait {
		t.Fatalf("wait = false, want default true")
	}
	if ctrl.gotTimeout != 2*time.Minute {
		t.Fatalf("timeout = %s, want 2m", ctrl.gotTimeout)
	}
	if !strings.Contains(stdout, "Started iPhone 18 Pro (ios1)") {
		t.Fatalf("stdout = %q, want started message", stdout)
	}

	code, _, stderr = runCLI(t, ctrl, "device", "start", "ios1", "--no-wait", "--timeout=30s")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotWait {
		t.Fatalf("wait = true, want --no-wait")
	}
	if ctrl.gotTimeout != 30*time.Second {
		t.Fatalf("timeout = %s, want 30s", ctrl.gotTimeout)
	}
}

func TestStartError(t *testing.T) {
	ctrl := &fakeController{startErr: errors.New("not a simulator")}

	code, _, stderr := runCLI(t, ctrl, "device", "start", "and1")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "not a simulator") {
		t.Fatalf("stderr = %q, want error", stderr)
	}
}

func TestStartUsage(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "device", "start", "a", "b")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "mobi device start") {
		t.Fatalf("stderr = %q, want usage", stderr)
	}

	code, _, stderr = runCLI(t, &fakeController{}, "device", "start", "--timeout=0s")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 for invalid timeout", code)
	}
}

func TestStopDefaultsAndFlags(t *testing.T) {
	ctrl := &fakeController{
		stopDevice: mobile.Device{ID: "c3d4", Name: "iPhone 18 Pro", Kind: mobile.KindSimulator},
	}

	code, stdout, stderr := runCLI(t, ctrl, "device", "stop", "c3d4")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotStopID != "c3d4" || !ctrl.gotStopWait || ctrl.gotStopTimeout != 2*time.Minute {
		t.Fatalf("Stop args id=%q wait=%v timeout=%s", ctrl.gotStopID, ctrl.gotStopWait, ctrl.gotStopTimeout)
	}
	if !strings.Contains(stdout, "Stopped iPhone 18 Pro (c3d4)") {
		t.Fatalf("stdout = %q, want stopped message", stdout)
	}

	code, _, stderr = runCLI(t, ctrl, "d", "stop", "c3d4", "--no-wait", "--timeout=30s")
	if code != 0 {
		t.Fatalf("alias exit code = %d, stderr=%q", code, stderr)
	}
	if ctrl.gotStopWait || ctrl.gotStopTimeout != 30*time.Second {
		t.Fatalf("alias Stop wait=%v timeout=%s", ctrl.gotStopWait, ctrl.gotStopTimeout)
	}
}

func TestStopErrorAndUsage(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{stopErr: errors.New("not stoppable")}, "device", "stop", "c3d4")
	if code != 1 || !strings.Contains(stderr, "not stoppable") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, &fakeController{}, "device", "stop", "a", "b")
	if code != 2 || !strings.Contains(stderr, "mobi device stop") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestLaunch(t *testing.T) {
	ctrl := &fakeController{
		launchDevice: mobile.Device{
			ID:       "a1b2c3d4",
			Name:     "Pixel 7",
			Platform: mobile.PlatformAndroid,
			State:    "device",
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "app", "launch", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotLaunchPkg != "com.example" {
		t.Errorf("Launch() pkg = %q, want com.example", ctrl.gotLaunchPkg)
	}
	if !strings.Contains(stdout, "Launched com.example on Pixel 7 (a1b2c3d4)") {
		t.Errorf("stdout = %q, want launch confirmation", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestLaunchError(t *testing.T) {
	ctrl := &fakeController{launchErr: errors.New("app is not installed")}

	code, _, stderr := runCLI(t, ctrl, "app", "launch", "com.example")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "app is not installed") {
		t.Errorf("stderr = %q, want launch error", stderr)
	}
}

func TestLaunchUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing package", args: []string{"app", "launch"}},
		{name: "extra args", args: []string{"app", "launch", "com.example", "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, &fakeController{}, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, "mobi app launch") {
				t.Errorf("stderr = %q, want usage", stderr)
			}
		})
	}
}

func TestLaunchHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "app", "launch", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi app launch") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}

func TestUninstall(t *testing.T) {
	ctrl := &fakeController{
		uninstallDevice: mobile.Device{
			ID:       "a1b2c3d4",
			Name:     "Pixel 7",
			Platform: mobile.PlatformAndroid,
			State:    "device",
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "app", "uninstall", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotUninstallPkg != "com.example" {
		t.Errorf("Uninstall() pkg = %q, want com.example", ctrl.gotUninstallPkg)
	}
	if !strings.Contains(stdout, "Uninstalled com.example from Pixel 7 (a1b2c3d4)") {
		t.Errorf("stdout = %q, want uninstall confirmation", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestUninstallError(t *testing.T) {
	ctrl := &fakeController{uninstallErr: errors.New("app is not installed")}

	code, _, stderr := runCLI(t, ctrl, "app", "uninstall", "com.example")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "app is not installed") {
		t.Errorf("stderr = %q, want uninstall error", stderr)
	}
}

func TestUninstallUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing package", args: []string{"app", "uninstall"}},
		{name: "extra args", args: []string{"app", "uninstall", "com.example", "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, &fakeController{}, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, "mobi app uninstall") {
				t.Errorf("stderr = %q, want usage", stderr)
			}
		})
	}
}

func TestUninstallHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "app", "uninstall", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi app uninstall") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}

func TestResetAndroid(t *testing.T) {
	ctrl := &fakeController{
		resetDevice: mobile.Device{
			ID:       "a1b2c3d4",
			Name:     "Pixel 7",
			Platform: mobile.PlatformAndroid,
			State:    "device",
		},
		resetReport: mobile.ResetReport{DataCleared: true, PermissionsReset: 3},
	}

	code, stdout, stderr := runCLI(t, ctrl, "app", "reset", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotResetPkg != "com.example" {
		t.Errorf("Reset() pkg = %q, want com.example", ctrl.gotResetPkg)
	}
	want := "Reset com.example on Pixel 7 (a1b2c3d4): data cleared, 3 permissions reset"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestResetIOS(t *testing.T) {
	ctrl := &fakeController{
		resetDevice: mobile.Device{
			ID:       "e5f6a7b8",
			Name:     "iPhone 15",
			Platform: mobile.PlatformIOS,
			State:    "Booted",
		},
		resetReport: mobile.ResetReport{DataCleared: true, PermissionsReset: -1},
	}

	code, stdout, _ := runCLI(t, ctrl, "app", "reset", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "Reset com.example on iPhone 15 (e5f6a7b8): data cleared, permissions reset"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestResetWarnings(t *testing.T) {
	ctrl := &fakeController{
		resetDevice: mobile.Device{ID: "a1b2c3d4", Name: "Pixel 7"},
		resetReport: mobile.ResetReport{
			DataCleared:      true,
			PermissionsReset: 1,
			Warnings:         []error{errors.New("revoke CAMERA: denied")},
		},
	}

	code, _, stderr := runCLI(t, ctrl, "app", "reset", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "revoke CAMERA: denied") {
		t.Errorf("stderr = %q, want warning", stderr)
	}
}

func TestResetError(t *testing.T) {
	ctrl := &fakeController{
		resetReport: mobile.ResetReport{DataCleared: true},
		resetErr:    errors.New("permission reset failed"),
	}

	code, _, stderr := runCLI(t, ctrl, "app", "reset", "com.example")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "permission reset failed") {
		t.Errorf("stderr = %q, want reset error", stderr)
	}
}

func TestResetUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing package", args: []string{"app", "reset"}},
		{name: "extra args", args: []string{"app", "reset", "com.example", "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, &fakeController{}, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, "mobi app reset") {
				t.Errorf("stderr = %q, want usage", stderr)
			}
		})
	}
}

func TestResetHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "app", "reset", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi app reset") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}

func TestLogStreamsOutput(t *testing.T) {
	ctrl := &fakeController{
		logDevice: mobile.Device{ID: "a1b2c3d4", Name: "Pixel 7"},
		logFunc: func(stdout, stderr io.Writer) error {
			io.WriteString(stdout, "app log line\n")
			io.WriteString(stderr, "Attached to com.example\n")
			return nil
		},
	}

	code, stdout, stderr := runCLI(t, ctrl, "app", "log", "com.example")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if ctrl.gotLogPkg != "com.example" {
		t.Errorf("Log() pkg = %q, want com.example", ctrl.gotLogPkg)
	}
	if !strings.Contains(stdout, "app log line") {
		t.Errorf("stdout = %q, want log line", stdout)
	}
	if !strings.Contains(stderr, "Attached to com.example") {
		t.Errorf("stderr = %q, want status line", stderr)
	}
}

func TestLogError(t *testing.T) {
	ctrl := &fakeController{logErr: errors.New("log stream failed")}

	code, _, stderr := runCLI(t, ctrl, "app", "log", "com.example")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "log stream failed") {
		t.Errorf("stderr = %q, want log error", stderr)
	}
}

func TestLogUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing package", args: []string{"app", "log"}},
		{name: "extra args", args: []string{"app", "log", "com.example", "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, &fakeController{}, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr, "mobi app log") {
				t.Errorf("stderr = %q, want usage", stderr)
			}
		})
	}
}

func TestLogHelp(t *testing.T) {
	code, _, stderr := runCLI(t, &fakeController{}, "app", "log", "-h")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "mobi app log") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}
