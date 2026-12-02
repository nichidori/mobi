package android

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nichidori/mobi/internal/mobile"
)

type fakeRunner struct {
	lookPathErr error
	stdout      []byte
	stderr      []byte
	runErr      error
	runFn       func(name string, args ...string) ([]byte, []byte, error)

	gotName  string
	gotArgs  []string
	gotCalls [][]string
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.lookPathErr != nil {
		return "", f.lookPathErr
	}
	return "/usr/bin/" + name, nil
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	f.gotName = name
	f.gotArgs = append([]string(nil), args...)
	f.gotCalls = append(f.gotCalls, append([]string{name}, args...))
	if f.runFn != nil {
		return f.runFn(name, args...)
	}
	return f.stdout, f.stderr, f.runErr
}

func TestListMissingADB(t *testing.T) {
	driver := New(&fakeRunner{lookPathErr: errors.New("not found")})

	_, err := driver.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "adb not found") {
		t.Fatalf("List() error = %v, want adb not found", err)
	}
}

func TestListRunsADBDevices(t *testing.T) {
	runner := &fakeRunner{
		stdout: []byte("List of devices attached\nemulator-5554\tdevice model:Pixel_7\n"),
	}

	devices, err := New(runner).List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if runner.gotName != "adb" {
		t.Errorf("command = %q, want adb", runner.gotName)
	}
	if want := []string{"devices", "-l"}; !reflect.DeepEqual(runner.gotArgs, want) {
		t.Errorf("args = %v, want %v", runner.gotArgs, want)
	}
	if len(devices) != 1 || devices[0].Name != "Pixel 7" {
		t.Fatalf("devices = %+v, want one Pixel 7", devices)
	}
}

func TestListCommandErrorIncludesStderr(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("adb server is out of date\n"),
	}

	_, err := New(runner).List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "adb server is out of date") {
		t.Fatalf("List() error = %v, want stderr message", err)
	}
}

func testDevice() mobile.Device {
	return mobile.Device{
		Name:     "Pixel 7",
		Platform: mobile.PlatformAndroid,
		Serial:   "emulator-5554",
		State:    "device",
	}
}

func TestLaunchResolvesAndStartsActivity(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "resolve-activity"):
			return []byte("priority=0 preferredOrder=0 match=0x108000\ncom.example/.MainActivity\n"), nil, nil
		case hasArg(args, "am"):
			return []byte("Starting: Intent { cmp=com.example/.MainActivity }\nStatus: ok\n"), nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	if err := New(runner).Launch(context.Background(), testDevice(), "com.example"); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if len(runner.gotCalls) != 2 {
		t.Fatalf("commands = %v, want 2 calls", runner.gotCalls)
	}

	wantResolve := []string{
		"adb", "-s", "emulator-5554", "shell",
		"cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN",
		"-c", "android.intent.category.LAUNCHER",
		"com.example",
	}
	if !reflect.DeepEqual(runner.gotCalls[0], wantResolve) {
		t.Errorf("resolve command = %v, want %v", runner.gotCalls[0], wantResolve)
	}

	wantStart := []string{"adb", "-s", "emulator-5554", "shell", "am", "start", "-n", "com.example/.MainActivity"}
	if !reflect.DeepEqual(runner.gotCalls[1], wantStart) {
		t.Errorf("start command = %v, want %v", runner.gotCalls[1], wantStart)
	}
}

func TestLaunchFallsBackToMonkey(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "resolve-activity") {
			return nil, []byte("No activity found"), errors.New("exit status 1")
		}
		if hasArg(args, "monkey") {
			return []byte("Events injected: 1\n"), nil, nil
		}
		return nil, nil, errors.New("unexpected command")
	}

	if err := New(runner).Launch(context.Background(), testDevice(), "com.example"); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if len(runner.gotCalls) != 2 {
		t.Fatalf("commands = %v, want resolve then monkey", runner.gotCalls)
	}

	wantMonkey := []string{
		"adb", "-s", "emulator-5554", "shell",
		"monkey", "-p", "com.example", "-c", "android.intent.category.LAUNCHER", "1",
	}
	if !reflect.DeepEqual(runner.gotCalls[1], wantMonkey) {
		t.Errorf("monkey command = %v, want %v", runner.gotCalls[1], wantMonkey)
	}
}

func TestLaunchReportsActivityError(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "resolve-activity") {
			return []byte("com.example/.MainActivity\n"), nil, nil
		}
		return []byte("Error type 3\nError: Activity class {com.example/.MainActivity} does not exist.\n"), nil, nil
	}

	err := New(runner).Launch(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "am start") {
		t.Fatalf("Launch() error = %v, want am start error", err)
	}
}

func TestLaunchMonkeyFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "resolve-activity") {
			return []byte("No activity found\n"), nil, nil
		}
		return []byte("No activities found to run, monkey aborted.\n"), nil, nil
	}

	err := New(runner).Launch(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "monkey fallback failed") {
		t.Fatalf("Launch() error = %v, want monkey fallback error", err)
	}
}

func TestLaunchRejectsNotReadyDevice(t *testing.T) {
	device := testDevice()
	device.State = "unauthorized"
	runner := &fakeRunner{}

	err := New(runner).Launch(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("Launch() error = %v, want not-ready error", err)
	}
	if len(runner.gotCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestUninstallSuccess(t *testing.T) {
	runner := &fakeRunner{stdout: []byte("Success\n")}

	if err := New(runner).Uninstall(context.Background(), testDevice(), "com.example"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	wantArgs := []string{"-s", "emulator-5554", "shell", "pm", "uninstall", "com.example"}
	if !reflect.DeepEqual(runner.gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", runner.gotArgs, wantArgs)
	}
}

func TestUninstallFailureOutput(t *testing.T) {
	runner := &fakeRunner{stdout: []byte("Failure [not installed for 0]\n")}

	err := New(runner).Uninstall(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "Failure [not installed for 0]") {
		t.Fatalf("Uninstall() error = %v, want failure output", err)
	}
}

func TestUninstallEmptyOutput(t *testing.T) {
	runner := &fakeRunner{}

	err := New(runner).Uninstall(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "no output") {
		t.Fatalf("Uninstall() error = %v, want empty output error", err)
	}
}

func TestUninstallRejectsNotReadyDevice(t *testing.T) {
	device := testDevice()
	device.State = "offline"
	runner := &fakeRunner{}

	err := New(runner).Uninstall(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("Uninstall() error = %v, want not-ready error", err)
	}
	if len(runner.gotCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestUninstallCommandErrorIncludesStderr(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("adb: device offline\n"),
	}

	err := New(runner).Uninstall(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "adb: device offline") {
		t.Fatalf("Uninstall() error = %v, want stderr", err)
	}
}

const runtimePermissionsFixture = `Packages:
  Package [com.example] (abc):
    runtime permissions:
      android.permission.CAMERA: granted=true, flags=[ USER_SET ]
      android.permission.POST_NOTIFICATIONS: granted=true, flags=[]
    user 0:
      android.permission.CAMERA: granted=true
`

func TestResetSuccess(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "clear"):
			return []byte("Success\n"), nil, nil
		case hasArg(args, "dumpsys"):
			return []byte(runtimePermissionsFixture), nil, nil
		case hasArg(args, "revoke"):
			return nil, nil, nil
		case hasArg(args, "appops"):
			return nil, nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	report, err := New(runner).Reset(context.Background(), testDevice(), "com.example")
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !report.DataCleared {
		t.Error("DataCleared = false, want true")
	}
	if report.PermissionsReset != 2 {
		t.Errorf("PermissionsReset = %d, want 2", report.PermissionsReset)
	}
	if len(report.Warnings) != 0 {
		t.Errorf("Warnings = %v, want none", report.Warnings)
	}
	if len(runner.gotCalls) != 5 {
		t.Fatalf("commands = %v, want 5 calls", runner.gotCalls)
	}
	if !reflect.DeepEqual(runner.gotCalls[0], []string{"adb", "-s", "emulator-5554", "shell", "pm", "clear", "com.example"}) {
		t.Errorf("clear command = %v", runner.gotCalls[0])
	}
	if !reflect.DeepEqual(runner.gotCalls[4], []string{"adb", "-s", "emulator-5554", "shell", "cmd", "appops", "reset", "com.example"}) {
		t.Errorf("appops command = %v", runner.gotCalls[4])
	}
}

func TestResetClearFailure(t *testing.T) {
	runner := &fakeRunner{stdout: []byte("Failed\n")}

	report, err := New(runner).Reset(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "pm clear") {
		t.Fatalf("Reset() error = %v, want clear error", err)
	}
	if report.DataCleared {
		t.Error("DataCleared = true, want false")
	}
	if len(runner.gotCalls) != 1 {
		t.Fatalf("commands = %v, want only clear", runner.gotCalls)
	}
}

func TestResetPartialRevokeFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "clear"):
			return []byte("Success\n"), nil, nil
		case hasArg(args, "dumpsys"):
			return []byte(runtimePermissionsFixture), nil, nil
		case hasArg(args, "revoke"):
			if args[len(args)-1] == "android.permission.CAMERA" {
				return nil, []byte("SecurityException: cannot revoke\n"), errors.New("exit status 1")
			}
			return nil, nil, nil
		case hasArg(args, "appops"):
			return nil, nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	report, err := New(runner).Reset(context.Background(), testDevice(), "com.example")
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if report.PermissionsReset != 1 {
		t.Errorf("PermissionsReset = %d, want 1", report.PermissionsReset)
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0].Error(), "cannot revoke") {
		t.Errorf("Warnings = %v, want revoke warning", report.Warnings)
	}
}

func TestResetDumpsysFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "clear") {
			return []byte("Success\n"), nil, nil
		}
		return nil, []byte("dumpsys failed\n"), errors.New("exit status 1")
	}

	report, err := New(runner).Reset(context.Background(), testDevice(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "dumpsys failed") {
		t.Fatalf("Reset() error = %v, want dumpsys error", err)
	}
	if !report.DataCleared {
		t.Error("DataCleared = false, want true")
	}
}

func TestResetAppopsFailureIsWarning(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "clear"):
			return []byte("Success\n"), nil, nil
		case hasArg(args, "dumpsys"):
			return []byte("Packages:\n"), nil, nil
		case hasArg(args, "appops"):
			return nil, []byte("appops unavailable\n"), errors.New("exit status 1")
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	report, err := New(runner).Reset(context.Background(), testDevice(), "com.example")
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0].Error(), "appops") {
		t.Errorf("Warnings = %v, want appops warning", report.Warnings)
	}
}

func TestResetRejectsNotReadyDevice(t *testing.T) {
	device := testDevice()
	device.State = "offline"
	runner := &fakeRunner{}

	_, err := New(runner).Reset(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("Reset() error = %v, want not-ready error", err)
	}
	if len(runner.gotCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
