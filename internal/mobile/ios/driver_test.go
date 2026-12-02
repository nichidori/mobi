package ios

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nichidori/mobi/internal/mobile"
)

func TestParseDevicesFiltersRuntimesAndUnavailable(t *testing.T) {
	output := `{
		"devices": {
			"com.apple.CoreSimulator.SimRuntime.iOS-17-5": [
				{"udid": "AAAA", "name": "iPhone 15 Pro", "state": "Booted", "isAvailable": true},
				{"udid": "BBBB", "name": "Old iPhone", "state": "Shutdown", "isAvailable": false}
			],
			"com.apple.CoreSimulator.SimRuntime.watchOS-10-0": [
				{"udid": "CCCC", "name": "Apple Watch", "state": "Shutdown", "isAvailable": true}
			]
		}
	}`

	devices, err := parseDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1", len(devices))
	}
	if devices[0].Name != "iPhone 15 Pro" {
		t.Errorf("Name = %q, want iPhone 15 Pro", devices[0].Name)
	}
	if devices[0].State != "Booted" {
		t.Errorf("State = %q, want Booted", devices[0].State)
	}
}

func TestParseDevicesMissingAvailabilityIsIncluded(t *testing.T) {
	output := `{
		"devices": {
			"com.apple.CoreSimulator.SimRuntime.iOS-18-0": [
				{"udid": "DDDD", "name": "iPhone 16", "state": "Shutdown"}
			]
		}
	}`

	devices, err := parseDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1", len(devices))
	}
}

func TestParseDevicesInvalidJSON(t *testing.T) {
	if _, err := parseDevices([]byte("{not json")); err == nil {
		t.Fatal("parseDevices() error = nil, want error")
	}
}

type fakeRunner struct {
	lookPathErr error
	stdout      []byte
	stderr      []byte
	runErr      error

	gotName string
	gotArgs []string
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
	return f.stdout, f.stderr, f.runErr
}

func TestListMissingXcrun(t *testing.T) {
	driver := New(&fakeRunner{lookPathErr: errors.New("not found")})

	_, err := driver.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "xcrun not found") {
		t.Fatalf("List() error = %v, want xcrun not found", err)
	}
}

func TestListRunsSimctl(t *testing.T) {
	runner := &fakeRunner{
		stdout: []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-5":[{"udid":"AAAA","name":"iPhone 15","state":"Booted","isAvailable":true}]}}`),
	}

	devices, err := New(runner).List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if runner.gotName != "xcrun" {
		t.Errorf("command = %q, want xcrun", runner.gotName)
	}
	wantArgs := []string{"simctl", "list", "devices", "available", "--json"}
	if !reflect.DeepEqual(runner.gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", runner.gotArgs, wantArgs)
	}
	if len(devices) != 1 || devices[0].Name != "iPhone 15" {
		t.Fatalf("devices = %+v, want one iPhone 15", devices)
	}
}

func TestLaunchBootedSimulator(t *testing.T) {
	runner := &fakeRunner{stdout: []byte("com.example: 1234\n")}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Booted",
	}

	if err := New(runner).Launch(context.Background(), device, "com.example"); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if runner.gotName != "xcrun" {
		t.Errorf("command = %q, want xcrun", runner.gotName)
	}
	wantArgs := []string{"simctl", "launch", "AAAA", "com.example"}
	if !reflect.DeepEqual(runner.gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", runner.gotArgs, wantArgs)
	}
}

func TestLaunchShutdownSimulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Shutdown",
	}

	err := New(runner).Launch(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "simctl boot") {
		t.Fatalf("Launch() error = %v, want boot hint", err)
	}
	if runner.gotName != "" {
		t.Errorf("command = %q, want no command", runner.gotName)
	}
}

func TestLaunchFailureIncludesStderr(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("An error was encountered processing the command: Invalid bundle identifier\n"),
	}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Booted",
	}

	err := New(runner).Launch(context.Background(), device, "bad.bundle")
	if err == nil || !strings.Contains(err.Error(), "Invalid bundle identifier") {
		t.Fatalf("Launch() error = %v, want stderr message", err)
	}
}

func TestUninstallBootedSimulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Booted",
	}

	if err := New(runner).Uninstall(context.Background(), device, "com.example"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if runner.gotName != "xcrun" {
		t.Errorf("command = %q, want xcrun", runner.gotName)
	}
	wantArgs := []string{"simctl", "uninstall", "AAAA", "com.example"}
	if !reflect.DeepEqual(runner.gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", runner.gotArgs, wantArgs)
	}
}

func TestUninstallShutdownSimulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Shutdown",
	}

	if err := New(runner).Uninstall(context.Background(), device, "com.example"); err != nil {
		t.Fatalf("Uninstall() error = %v, want shutdown uninstall to work", err)
	}
	if runner.gotName != "xcrun" {
		t.Errorf("command = %q, want xcrun", runner.gotName)
	}
}

func TestUninstallFailureIncludesStderr(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("No such file or directory\n"),
	}
	device := mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Booted",
	}

	err := New(runner).Uninstall(context.Background(), device, "missing.app")
	if err == nil || !strings.Contains(err.Error(), "No such file or directory") {
		t.Fatalf("Uninstall() error = %v, want stderr message", err)
	}
}
