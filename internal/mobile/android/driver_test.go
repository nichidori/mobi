package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nichidori/mobi/internal/mobile"
)

type fakeRunner struct {
	mu sync.Mutex

	lookPathErr error
	stdout      []byte
	stderr      []byte
	runErr      error
	runFn       func(name string, args ...string) ([]byte, []byte, error)

	runStreamErr error
	runStreamFn  func(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error

	gotName        string
	gotArgs        []string
	gotCalls       [][]string
	gotStreamCalls [][]string
}

func (f *fakeRunner) StartDetached(name string, args []string, stdout, stderr io.Writer) error {
	f.mu.Lock()
	f.gotCalls = append(f.gotCalls, append([]string{name}, args...))
	f.mu.Unlock()
	return nil
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.lookPathErr != nil {
		return "", f.lookPathErr
	}
	return "/usr/bin/" + name, nil
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	f.mu.Lock()
	f.gotName = name
	f.gotArgs = append([]string(nil), args...)
	f.gotCalls = append(f.gotCalls, append([]string{name}, args...))
	fn := f.runFn
	stdout, stderr, err := f.stdout, f.stderr, f.runErr
	f.mu.Unlock()

	if fn != nil {
		return fn(name, args...)
	}
	return stdout, stderr, err
}

func (f *fakeRunner) RunStream(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	f.mu.Lock()
	f.gotStreamCalls = append(f.gotStreamCalls, append([]string{name}, args...))
	fn := f.runStreamFn
	f.mu.Unlock()

	if fn != nil {
		return fn(ctx, name, args, stdout, stderr)
	}
	return f.runStreamErr
}

func TestListMissingADB(t *testing.T) {
	driver := New(&fakeRunner{lookPathErr: errors.New("not found")})

	_, err := driver.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "adb not found") {
		t.Fatalf("List() error = %v, want adb not found", err)
	}
}

func TestListRunsADBDevices(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		if name == "adb" && len(args) >= 1 && args[0] == "devices" {
			return []byte("List of devices attached\nemulator-5554\tdevice model:Pixel_7\n"), nil, nil
		}
		return nil, nil, nil
	}

	devices, err := New(runner).List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(runner.gotCalls) == 0 || runner.gotCalls[0][0] != "adb" {
		t.Fatalf("first command = %v, want adb", runner.gotCalls)
	}
	if want := []string{"devices", "-l"}; !reflect.DeepEqual(runner.gotCalls[0][1:], want) {
		t.Errorf("args = %v, want %v", runner.gotCalls[0][1:], want)
	}
	if len(devices) != 1 || devices[0].Name != "Pixel 7" {
		t.Fatalf("devices = %+v, want one Pixel 7", devices)
	}
}

func TestEnrichEmulatorUsesStableAVDTargetAndID(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		if len(args) == 5 && args[2] == "shell" && args[3] == "getprop" {
			prop := args[4]
			switch prop {
			case "ro.kernel.qemu", "ro.boot.qemu":
				return []byte("1\n"), nil, nil
			case "ro.boot.qemu.avd_name":
				return []byte("Pixel_8\n"), nil, nil
			default:
				return []byte("\n"), nil, nil
			}
		}
		return nil, nil, nil
	}

	device := mobile.NewDevice(mobile.PlatformAndroid, "emulator-5554", "sdk gphone64 arm64", "device")
	device.Kind = mobile.KindEmulator
	got := New(runner).enrichDevice(context.Background(), device)

	if got.Kind != mobile.KindEmulator {
		t.Fatalf("Kind = %q, want emulator", got.Kind)
	}
	if got.StartTarget != "avd:Pixel_8" {
		t.Fatalf("StartTarget = %q, want avd:Pixel_8", got.StartTarget)
	}
	if got.IDSerial != "avd:Pixel_8" {
		t.Fatalf("IDSerial = %q, want avd:Pixel_8", got.IDSerial)
	}
	if got.ID != mobile.NewID(mobile.PlatformAndroid, "avd:Pixel_8") {
		t.Fatalf("ID = %q, want stable AVD ID", got.ID)
	}
	if got.Serial != "emulator-5554" {
		t.Fatalf("Serial = %q, want current adb serial", got.Serial)
	}
}

func TestStartStoppedEmulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:          "and1",
		Name:        "Pixel_8",
		Platform:    mobile.PlatformAndroid,
		Kind:        mobile.KindEmulator,
		State:       "Shutdown",
		StartTarget: "avd:Pixel_8",
		IDSerial:    "avd:Pixel_8",
	}

	if err := New(runner).Start(context.Background(), device); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if len(runner.gotCalls) != 1 {
		t.Fatalf("commands = %v, want one detached emulator command", runner.gotCalls)
	}
	want := []string{"/usr/bin/emulator", "-avd", "Pixel_8"}
	if !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls[0], want)
	}
}

func TestStopRunningEmulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:       "a1b2",
		Name:     "Pixel_8",
		Platform: mobile.PlatformAndroid,
		Kind:     mobile.KindEmulator,
		Serial:   "emulator-5554",
		State:    "device",
	}

	if err := New(runner).Stop(context.Background(), device); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	want := []string{"adb", "-s", "emulator-5554", "emu", "kill"}
	if len(runner.gotCalls) != 1 || !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls, want)
	}
}

func TestStopRejectsRealAndroidHardware(t *testing.T) {
	device := mobile.Device{Name: "Pixel", Platform: mobile.PlatformAndroid, Kind: mobile.KindDevice, State: "device"}
	if err := New(&fakeRunner{}).Stop(context.Background(), device); err == nil || !strings.Contains(err.Error(), "real Android devices") {
		t.Fatalf("Stop() error = %v, want real hardware error", err)
	}
}

func TestStartRejectsRealAndroidHardware(t *testing.T) {
	device := mobile.Device{Name: "Pixel", Platform: mobile.PlatformAndroid, Kind: mobile.KindDevice, State: "device"}
	if err := New(&fakeRunner{}).Start(context.Background(), device); err == nil || !strings.Contains(err.Error(), "real Android devices") {
		t.Fatalf("Start() error = %v, want real hardware error", err)
	}
}

func TestStoppedAVDsListedWhenAllDevicesRequested(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		if name == "adb" && len(args) > 0 && args[0] == "devices" {
			return []byte("List of devices attached\n"), nil, nil
		}
		if name == "/usr/bin/emulator" && len(args) == 1 && args[0] == "-list-avds" {
			return []byte("Pixel_8\nPixel_7\n"), nil, nil
		}
		return nil, nil, nil
	}

	devices, err := New(runner).List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("len(devices) = %d, want 2 stopped AVDs: %+v", len(devices), devices)
	}
	for _, device := range devices {
		if device.Kind != mobile.KindEmulator || device.State != "Shutdown" || device.DisplayState() != "stopped" {
			t.Fatalf("device = %+v, want stopped emulator", device)
		}
		if !strings.HasPrefix(device.StartTarget, "avd:") {
			t.Fatalf("StartTarget = %q, want avd:<name>", device.StartTarget)
		}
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

func TestParsePidof(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{name: "single", output: "1234\n", want: "1234"},
		{name: "carriage return", output: "1234\r\n", want: "1234"},
		{name: "first of several", output: "1234 5678\n", want: "1234"},
		{name: "empty", output: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePidof([]byte(tt.output)); got != tt.want {
				t.Fatalf("parsePidof(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}

func TestParsePSPid(t *testing.T) {
	output := `USER           PID  PPID     VSZ    RSS WCHAN            ADDR S NAME
root             1     0 1234567   5678 0                    0 S init
u0_a123       4321  1234 2345678   9012 0                    0 S com.example
u0_a123       8765  1234 2345678   9012 0                    0 S com.example:remote
`

	if got := parsePSPid([]byte(output), "com.example"); got != "4321" {
		t.Fatalf("parsePSPid() = %q, want 4321", got)
	}
	if got := parsePSPid([]byte(output), "missing"); got != "" {
		t.Fatalf("parsePSPid(missing) = %q, want empty", got)
	}
}

func TestLogRejectsNotReadyDevice(t *testing.T) {
	device := testDevice()
	device.State = "offline"
	runner := &fakeRunner{}

	err := New(runner).Log(context.Background(), device, "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("Log() error = %v, want not-ready error", err)
	}
	if len(runner.gotCalls) != 0 || len(runner.gotStreamCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestLogStreamsUntilCanceled(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "pidof") {
			return []byte("123\r\n"), nil, nil
		}
		return nil, nil, errors.New("unexpected command")
	}

	var stdout, stderr bytes.Buffer
	started := make(chan struct{})
	runner.runStreamFn = func(ctx context.Context, _ string, _ []string, out io.Writer, _ io.Writer) error {
		fmt.Fprintln(out, "hello log")
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}

	driver := New(runner)
	driver.pollInterval = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- driver.Log(ctx, testDevice(), "com.example", &stdout, &stderr)
	}()

	waitForSignal(t, started, "log stream")

	runner.mu.Lock()
	gotStream := append([]string(nil), runner.gotStreamCalls[0]...)
	runner.mu.Unlock()
	wantStream := []string{"adb", "-s", "emulator-5554", "logcat", "--pid=123", "*:V"}
	if !reflect.DeepEqual(gotStream, wantStream) {
		t.Errorf("stream command = %v, want %v", gotStream, wantStream)
	}

	stopLog(t, cancel, errCh)

	if !strings.Contains(stdout.String(), "hello log") {
		t.Errorf("stdout = %q, want log line", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Attached to com.example (PID: 123)") {
		t.Errorf("stderr = %q, want attach message", stderr.String())
	}
	if !strings.Contains(stderr.String(), "Stopped.") {
		t.Errorf("stderr = %q, want stop message", stderr.String())
	}
}

func TestLogReattachesAfterProcessRestart(t *testing.T) {
	var pidCalls atomic.Int32
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if !hasArg(args, "pidof") {
			return nil, nil, errors.New("unexpected command")
		}
		if pidCalls.Add(1) == 1 {
			return []byte("111\n"), nil, nil
		}
		return []byte("222\n"), nil, nil
	}

	var streams atomic.Int32
	secondStarted := make(chan struct{})
	runner.runStreamFn = func(ctx context.Context, _ string, _ []string, out io.Writer, _ io.Writer) error {
		if streams.Add(1) == 1 {
			fmt.Fprintln(out, "first")
		} else {
			fmt.Fprintln(out, "second")
			close(secondStarted)
		}
		<-ctx.Done()
		return ctx.Err()
	}

	driver := New(runner)
	driver.pollInterval = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr bytes.Buffer
	errCh := make(chan error, 1)
	go func() {
		errCh <- driver.Log(ctx, testDevice(), "com.example", &stdout, &stderr)
	}()

	waitForSignal(t, secondStarted, "second log stream")
	stopLog(t, cancel, errCh)

	if got := streams.Load(); got != 2 {
		t.Fatalf("streams = %d, want 2", got)
	}
	runner.mu.Lock()
	gotStreams := make([][]string, len(runner.gotStreamCalls))
	for i, call := range runner.gotStreamCalls {
		gotStreams[i] = append([]string(nil), call...)
	}
	runner.mu.Unlock()
	wantFirst := []string{"adb", "-s", "emulator-5554", "logcat", "--pid=111", "*:V"}
	wantSecond := []string{"adb", "-s", "emulator-5554", "logcat", "--pid=222", "*:V"}
	if len(gotStreams) != 2 || !reflect.DeepEqual(gotStreams[0], wantFirst) || !reflect.DeepEqual(gotStreams[1], wantSecond) {
		t.Errorf("stream commands = %v, want %v then %v", gotStreams, wantFirst, wantSecond)
	}
	if !strings.Contains(stdout.String(), "first") || !strings.Contains(stdout.String(), "second") {
		t.Errorf("stdout = %q, want both streams", stdout.String())
	}
}

func TestLogFallsBackToPS(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "pidof"):
			return nil, []byte("pidof: not found\n"), errors.New("exit status 127")
		case hasArg(args, "ps"):
			return []byte("USER PID PPID VSZ RSS WCHAN ADDR S NAME\nu0_a1 4321 1 0 0 0 0 S com.example\n"), nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	var stdout, stderr bytes.Buffer
	started := make(chan struct{})
	runner.runStreamFn = func(ctx context.Context, _ string, args []string, _ io.Writer, _ io.Writer) error {
		if !hasArg(args, "--pid=4321") {
			return fmt.Errorf("args = %v, want --pid=4321", args)
		}
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}

	driver := New(runner)
	driver.pollInterval = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- driver.Log(ctx, testDevice(), "com.example", &stdout, &stderr)
	}()

	waitForSignal(t, started, "fallback log stream")
	stopLog(t, cancel, errCh)
}

func TestLogReturnsPSFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "pidof") {
			return nil, nil, errors.New("pidof unavailable")
		}
		return nil, []byte("adb: device offline\n"), errors.New("exit status 1")
	}

	err := New(runner).Log(context.Background(), testDevice(), "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "adb: device offline") {
		t.Fatalf("Log() error = %v, want ps error", err)
	}
}

func waitForSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func stopLog(t *testing.T, cancel context.CancelFunc, errCh <-chan error) {
	t.Helper()
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Log() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Log did not stop after cancel")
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
