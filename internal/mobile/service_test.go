package mobile

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nichidori/mobi/internal/config"
)

type fakeDriver struct {
	platform Platform
	devices  []Device
	err      error

	launchErr  error
	launchFunc func(Device, string) error

	uninstallErr  error
	uninstallFunc func(Device, string) error

	resetReport ResetReport
	resetErr    error
	resetFunc   func(Device, string) (ResetReport, error)

	logErr  error
	logFunc func(Device, string, io.Writer, io.Writer) error
}

func (f fakeDriver) Platform() Platform {
	return f.platform
}

func (f fakeDriver) List(context.Context) ([]Device, error) {
	return f.devices, f.err
}

func (f fakeDriver) Start(_ context.Context, device Device) error {
	return nil
}

func (f fakeDriver) Stop(_ context.Context, device Device) error {
	return nil
}

func (f fakeDriver) Launch(_ context.Context, device Device, pkg string) error {
	if f.launchFunc != nil {
		return f.launchFunc(device, pkg)
	}
	return f.launchErr
}

func (f fakeDriver) Uninstall(_ context.Context, device Device, pkg string) error {
	if f.uninstallFunc != nil {
		return f.uninstallFunc(device, pkg)
	}
	return f.uninstallErr
}

func (f fakeDriver) Reset(_ context.Context, device Device, pkg string) (ResetReport, error) {
	if f.resetFunc != nil {
		return f.resetFunc(device, pkg)
	}
	return f.resetReport, f.resetErr
}

func (f fakeDriver) Log(_ context.Context, device Device, pkg string, stdout, stderr io.Writer) error {
	if f.logFunc != nil {
		return f.logFunc(device, pkg, stdout, stderr)
	}
	return f.logErr
}

func TestListDevicesSortsAndCollectsWarnings(t *testing.T) {
	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{
				{ID: "ios1", Name: "iPhone 15", Platform: PlatformIOS, State: "Booted"},
			},
		},
		fakeDriver{
			platform: PlatformAndroid,
			devices: []Device{
				{ID: "and2", Name: "Pixel 8", Platform: PlatformAndroid, State: "device"},
				{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, State: "device"},
			},
		},
		fakeDriver{
			platform: Platform("broken"),
			err:      errors.New("boom"),
		},
	)

	result := service.ListDevices(context.Background())

	if result.Ready != 2 {
		t.Fatalf("Ready = %d, want 2", result.Ready)
	}
	if len(result.Warnings) != 1 {
		t.Fatalf("Warnings = %d, want 1", len(result.Warnings))
	}
	if got := result.Devices[0].Name; got != "Pixel 7" {
		t.Fatalf("first device = %q, want Pixel 7", got)
	}
	if got := result.Devices[1].Name; got != "Pixel 8" {
		t.Fatalf("second device = %q, want Pixel 8", got)
	}
	if got := result.Devices[2].Platform; got != PlatformIOS {
		t.Fatalf("third device platform = %q, want ios", got)
	}
}

func TestListDevicesSortsPlatformNameStateID(t *testing.T) {
	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{
				{ID: "ios-z", Name: "iPhone", Platform: PlatformIOS, State: "Shutdown"},
			},
		},
		fakeDriver{
			platform: PlatformAndroid,
			devices: []Device{
				{ID: "and-running", Name: "Pixel", Platform: PlatformAndroid, State: "device"},
				{ID: "and-unknown", Name: "Pixel", Platform: PlatformAndroid, State: "mystery"},
				{ID: "and-offline-b", Name: "Pixel", Platform: PlatformAndroid, State: "offline"},
				{ID: "and-offline-a", Name: "Pixel", Platform: PlatformAndroid, State: "offline"},
				{ID: "and-unauthorized", Name: "Pixel", Platform: PlatformAndroid, State: "unauthorized"},
				{ID: "and-alice", Name: "Alice", Platform: PlatformAndroid, State: "offline"},
			},
		},
	)

	result := service.ListDevices(context.Background())
	if len(result.Devices) != 7 {
		t.Fatalf("len(devices) = %d, want 7", len(result.Devices))
	}

	wantIDs := []string{
		"and-alice",
		"and-offline-a",
		"and-offline-b",
		"and-running",
		"and-unauthorized",
		"and-unknown",
		"ios-z",
	}
	for i, want := range wantIDs {
		if got := result.Devices[i].ID; got != want {
			t.Fatalf("device[%d].ID = %q, want %q; order=%+v", i, got, want, result.Devices)
		}
	}

	// Sorting by display state must not rewrite raw readiness state.
	if result.Devices[3].State != "device" {
		t.Fatalf("running Android raw State = %q, want device", result.Devices[3].State)
	}
	if result.Devices[6].State != "Shutdown" {
		t.Fatalf("iOS raw State = %q, want Shutdown", result.Devices[6].State)
	}
}

func TestStartNoWaitStoppedSimulator(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{{
				ID:          "ios1",
				Name:        "iPhone 18 Pro",
				Platform:    PlatformIOS,
				Kind:        KindSimulator,
				State:       "Shutdown",
				StartTarget: "AAAA",
				IDSerial:    "AAAA",
			}},
		},
	)

	device, err := service.Start(context.Background(), "ios1", false, time.Second)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if device.ID != "ios1" || device.Kind != KindSimulator {
		t.Fatalf("Start() device = %+v, want stopped simulator ios1", device)
	}
}

func TestStartRejectsRealHardware(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{{
				ID:       "real1",
				Name:     "My iPhone",
				Platform: PlatformIOS,
				Kind:     KindDevice,
				State:    "Booted",
			}},
		},
	)

	if _, err := service.Start(context.Background(), "real1", false, time.Second); err == nil || !strings.Contains(err.Error(), "real device") {
		t.Fatalf("Start() error = %v, want real hardware error", err)
	}
}

func TestStopNoWaitRunningEmulator(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformAndroid,
			devices: []Device{{
				ID:       "a1b2",
				Name:     "Pixel_8",
				Platform: PlatformAndroid,
				Kind:     KindEmulator,
				Serial:   "emulator-5554",
				State:    "device",
			}},
		},
	)

	device, err := service.Stop(context.Background(), "a1b2", false, time.Second)
	if err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if device.ID != "a1b2" || device.Kind != KindEmulator {
		t.Fatalf("Stop() device = %+v", device)
	}
}

func TestStopNoOpAlreadyStopped(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{{
				ID:       "c3d4",
				Name:     "iPhone 18 Pro",
				Platform: PlatformIOS,
				Kind:     KindSimulator,
				State:    "Shutdown",
			}},
		},
	)

	if _, err := service.Stop(context.Background(), "c3d4", true, time.Second); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func TestStopRejectsRealHardware(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{{
				ID:       "e5f6",
				Name:     "My iPhone",
				Platform: PlatformIOS,
				Kind:     KindDevice,
				State:    "Booted",
			}},
		},
	)

	if _, err := service.Stop(context.Background(), "e5f6", false, time.Second); err == nil || !strings.Contains(err.Error(), "real device") {
		t.Fatalf("Stop() error = %v, want real hardware error", err)
	}
}

func TestSelectedIDFromConfig(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "abc123"}); err != nil {
		t.Fatal(err)
	}

	got, err := NewService(store).SelectedID()
	if err != nil {
		t.Fatalf("SelectedID() error = %v", err)
	}
	if got != "abc123" {
		t.Fatalf("SelectedID() = %q, want abc123", got)
	}
}

func TestSelectedIDEnvOverride(t *testing.T) {
	t.Setenv("MOBI_DEVICE", " env-id ")

	got, err := NewService(config.NewStore(filepath.Join(t.TempDir(), "config.json"))).SelectedID()
	if err != nil {
		t.Fatalf("SelectedID() error = %v", err)
	}
	if got != "env-id" {
		t.Fatalf("SelectedID() = %q, want env-id", got)
	}
}

func TestSelectDeviceSavesConfig(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	service := NewService(store, fakeDriver{
		platform: PlatformAndroid,
		devices: []Device{
			{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, Serial: "emulator-5554", State: "device"},
		},
	})

	got, err := service.SelectDevice(context.Background(), "and1")
	if err != nil {
		t.Fatalf("SelectDevice() error = %v", err)
	}
	if got.ID != "and1" {
		t.Fatalf("SelectDevice() = %+v, want and1", got)
	}

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := config.Config{DeviceID: "and1", Name: "Pixel 7", Platform: "android"}
	if cfg != want {
		t.Fatalf("config = %+v, want %+v", cfg, want)
	}
}

func TestSelectDeviceUnknownIncludesPlatformWarnings(t *testing.T) {
	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{platform: PlatformAndroid, devices: []Device{{ID: "and1", Name: "Pixel"}}},
		fakeDriver{platform: PlatformIOS, err: errors.New("xcrun not found")},
	)

	_, err := service.SelectDevice(context.Background(), "nope")
	if err == nil {
		t.Fatal("SelectDevice() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error = %q, want not found", err)
	}
	if !strings.Contains(err.Error(), "xcrun not found") {
		t.Errorf("error = %q, want platform warning", err)
	}
}

func TestSelectDeviceSaveError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	service := NewService(
		config.NewStore(filepath.Join(file, "config.json")),
		fakeDriver{platform: PlatformAndroid, devices: []Device{{ID: "and1", Name: "Pixel"}}},
	)

	_, err := service.SelectDevice(context.Background(), "and1")
	if err == nil || !strings.Contains(err.Error(), "save selected device") {
		t.Fatalf("SelectDevice() error = %v, want save error", err)
	}
}

func TestDeviceUsable(t *testing.T) {
	tests := []struct {
		name   string
		device Device
		want   bool
	}{
		{name: "android online", device: Device{Platform: PlatformAndroid, State: "device"}, want: true},
		{name: "android unauthorized", device: Device{Platform: PlatformAndroid, State: "unauthorized"}, want: false},
		{name: "ios booted", device: Device{Platform: PlatformIOS, State: "Booted"}, want: true},
		{name: "ios shutdown", device: Device{Platform: PlatformIOS, State: "Shutdown"}, want: true},
		{name: "unknown platform", device: Device{Platform: Platform("other"), State: "device"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.device.Usable(); got != tt.want {
				t.Fatalf("Usable() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLaunchNoSelection(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{platform: PlatformAndroid, devices: []Device{{ID: "and1", Name: "Pixel", State: "device"}}},
	)

	_, err := service.Launch(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "no device selected") {
		t.Fatalf("Launch() error = %v, want no device selected", err)
	}
}

func TestLaunchSelectedDeviceNotConnected(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "missing"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{platform: PlatformAndroid, devices: []Device{{ID: "and1", Name: "Pixel", State: "device"}}},
	)

	_, err := service.Launch(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("Launch() error = %v, want not connected", err)
	}
}

func TestLaunchRejectsUnusableDevice(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{platform: PlatformAndroid, devices: []Device{{ID: "and1", Name: "Pixel", Platform: PlatformAndroid, State: "unauthorized"}}},
	)

	_, err := service.Launch(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "will not accept commands") {
		t.Fatalf("Launch() error = %v, want unusable device error", err)
	}
}

func TestLaunchDispatchesToDriver(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}

	var gotDevice Device
	var gotPkg string
	driver := fakeDriver{
		platform: PlatformAndroid,
		devices:  []Device{{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, Serial: "emulator-5554", State: "device"}},
		launchFunc: func(device Device, pkg string) error {
			gotDevice = device
			gotPkg = pkg
			return nil
		},
	}
	service := NewService(store, driver)

	device, err := service.Launch(context.Background(), " com.example ")
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if gotPkg != "com.example" {
		t.Errorf("driver pkg = %q, want trimmed com.example", gotPkg)
	}
	if gotDevice.ID != "and1" {
		t.Errorf("driver device = %+v, want and1", gotDevice)
	}
	if device.ID != "and1" {
		t.Errorf("Launch() device = %+v, want and1", device)
	}
}

func TestLaunchDriverError(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{
			platform:  PlatformAndroid,
			devices:   []Device{{ID: "and1", Name: "Pixel", Platform: PlatformAndroid, State: "device"}},
			launchErr: errors.New("boom"),
		},
	)

	_, err := service.Launch(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Launch() error = %v, want driver error", err)
	}
}

func TestUninstallDispatchesToDriver(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}

	var gotDevice Device
	var gotPkg string
	driver := fakeDriver{
		platform: PlatformAndroid,
		devices:  []Device{{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, Serial: "emulator-5554", State: "device"}},
		uninstallFunc: func(device Device, pkg string) error {
			gotDevice = device
			gotPkg = pkg
			return nil
		},
	}
	service := NewService(store, driver)

	device, err := service.Uninstall(context.Background(), " com.example ")
	if err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if gotPkg != "com.example" {
		t.Errorf("driver pkg = %q, want trimmed com.example", gotPkg)
	}
	if gotDevice.ID != "and1" {
		t.Errorf("driver device = %+v, want and1", gotDevice)
	}
	if device.ID != "and1" {
		t.Errorf("Uninstall() device = %+v, want and1", device)
	}
}

func TestUninstallDriverError(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{
			platform:     PlatformAndroid,
			devices:      []Device{{ID: "and1", Name: "Pixel", Platform: PlatformAndroid, State: "device"}},
			uninstallErr: errors.New("boom"),
		},
	)

	_, err := service.Uninstall(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Uninstall() error = %v, want driver error", err)
	}
}

func TestUninstallEmptyPackage(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	_, err := NewService(config.NewStore(filepath.Join(t.TempDir(), "config.json"))).Uninstall(context.Background(), "  ")
	if err == nil || !strings.Contains(err.Error(), "package name is empty") {
		t.Fatalf("Uninstall() error = %v, want empty package error", err)
	}
}

func TestResetDispatchesToDriver(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}

	var gotPkg string
	wantReport := ResetReport{DataCleared: true, PermissionsReset: 2}
	driver := fakeDriver{
		platform: PlatformAndroid,
		devices:  []Device{{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, Serial: "emulator-5554", State: "device"}},
		resetFunc: func(_ Device, pkg string) (ResetReport, error) {
			gotPkg = pkg
			return wantReport, nil
		},
	}
	service := NewService(store, driver)

	device, report, err := service.Reset(context.Background(), " com.example ")
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if gotPkg != "com.example" {
		t.Errorf("driver pkg = %q, want trimmed com.example", gotPkg)
	}
	if device.ID != "and1" {
		t.Errorf("Reset() device = %+v, want and1", device)
	}
	if report.DataCleared != wantReport.DataCleared || report.PermissionsReset != wantReport.PermissionsReset {
		t.Errorf("Reset() report = %+v, want %+v", report, wantReport)
	}
}

func TestResetDriverErrorReturnsReport(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{
			platform:    PlatformAndroid,
			devices:     []Device{{ID: "and1", Name: "Pixel", Platform: PlatformAndroid, State: "device"}},
			resetReport: ResetReport{DataCleared: true},
			resetErr:    errors.New("boom"),
		},
	)

	_, report, err := service.Reset(context.Background(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Reset() error = %v, want driver error", err)
	}
	if !report.DataCleared {
		t.Errorf("Reset() report = %+v, want data cleared retained", report)
	}
}

func TestResetEmptyPackage(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	_, _, err := NewService(config.NewStore(filepath.Join(t.TempDir(), "config.json"))).Reset(context.Background(), "  ")
	if err == nil || !strings.Contains(err.Error(), "package name is empty") {
		t.Fatalf("Reset() error = %v, want empty package error", err)
	}
}

func TestLogDispatchesToDriver(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}

	var gotDevice Device
	var gotPkg string
	driver := fakeDriver{
		platform: PlatformAndroid,
		devices:  []Device{{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, Serial: "emulator-5554", State: "device"}},
		logFunc: func(device Device, pkg string, stdout, stderr io.Writer) error {
			gotDevice = device
			gotPkg = pkg
			io.WriteString(stdout, "log line")
			return nil
		},
	}
	service := NewService(store, driver)

	var stdout, stderr strings.Builder
	device, err := service.Log(context.Background(), " com.example ", &stdout, &stderr)
	if err != nil {
		t.Fatalf("Log() error = %v", err)
	}
	if gotPkg != "com.example" {
		t.Errorf("driver pkg = %q, want trimmed com.example", gotPkg)
	}
	if gotDevice.ID != "and1" {
		t.Errorf("driver device = %+v, want and1", gotDevice)
	}
	if device.ID != "and1" {
		t.Errorf("Log() device = %+v, want and1", device)
	}
	if stdout.String() != "log line" {
		t.Errorf("stdout = %q, want log line", stdout.String())
	}
}

func TestLogDriverError(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "and1"}); err != nil {
		t.Fatal(err)
	}
	service := NewService(
		store,
		fakeDriver{
			platform: PlatformAndroid,
			devices:  []Device{{ID: "and1", Name: "Pixel", Platform: PlatformAndroid, State: "device"}},
			logErr:   errors.New("boom"),
		},
	)

	_, err := service.Log(context.Background(), "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Log() error = %v, want driver error", err)
	}
}

func TestLogEmptyPackage(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	_, err := NewService(config.NewStore(filepath.Join(t.TempDir(), "config.json"))).Log(context.Background(), "  ", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "package name is empty") {
		t.Fatalf("Log() error = %v, want empty package error", err)
	}
}
