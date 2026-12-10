package ios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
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
	if len(runner.gotCalls) == 0 || !reflect.DeepEqual(runner.gotCalls[0][1:], wantArgs) {
		t.Errorf("args = %v, want %v", runner.gotArgs, wantArgs)
	}
	if len(devices) != 1 || devices[0].Name != "iPhone 15" {
		t.Fatalf("devices = %+v, want one iPhone 15", devices)
	}
}

func TestParseDevicectlDevicesPhysicalIOS(t *testing.T) {
	output := `{
		"result": {
			"devices": [
				{
					"identifier": "coredevice-id",
					"hardwareProperties": {
						"udid": "00008110-001A2B3C4D5E801E",
						"name": "iPhone 16",
						"platform": "iOS",
						"reality": "physical",
						"deviceType": "iPhone",
						"ddiServicesAvailable": true
					},
					"deviceProperties": {"name": "My iPhone", "bootState": "booted", "developerModeStatus": "enabled", "ddiServicesAvailable": true},
					"connectionProperties": {"pairingState": "paired", "tunnelState": "connected", "isConnected": true}
				},
				{
					"identifier": "sim-id",
					"hardwareProperties": {"udid": "SIM", "platform": "iOS", "reality": "simulated"},
					"deviceProperties": {"name": "iPhone 16", "bootState": "Booted"},
					"connectionProperties": {"pairingState": "paired", "tunnelState": "connected", "isConnected": true}
				},
				{
					"identifier": "watch-id",
					"hardwareProperties": {"udid": "WATCH", "platform": "watchOS", "reality": "physical"},
					"deviceProperties": {"name": "Watch", "bootState": "booted"},
					"connectionProperties": {"pairingState": "paired", "tunnelState": "connected", "isConnected": true}
				}
			]
		}
	}`

	devices, err := parseDevicectlDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevicectlDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1: %+v", len(devices), devices)
	}

	device := devices[0]
	if device.Platform != mobile.PlatformIOS || device.Kind != mobile.KindDevice {
		t.Fatalf("device = %+v, want physical iOS KindDevice", device)
	}
	if device.Serial != "00008110-001A2B3C4D5E801E" {
		t.Fatalf("Serial = %q, want UDID", device.Serial)
	}
	if device.Name != "My iPhone" {
		t.Fatalf("Name = %q, want My iPhone", device.Name)
	}
	if device.DisplayState() != "running" {
		t.Fatalf("DisplayState() = %q, want running", device.DisplayState())
	}
	if !device.Usable() {
		t.Fatalf("Usable() = false, want ready physical iOS true")
	}
}

func TestParseDevicectlDevicesXcode27Properties(t *testing.T) {
	output := `{
		"info": {"jsonVersion": 5},
		"result": {
			"devices": [
				{
					"identifier": "coredevice-id",
					"hardwareProperties": {
						"udid": "00008110-001A2B3C4D5E801E",
						"platform": "iOS",
						"reality": "physical",
						"deviceType": "iPhone",
						"marketingName": "iPhone 16"
					},
					"deviceProperties": {"name": "My iPhone", "bootState": "booted"},
					"connectionProperties": {"pairingState": "paired", "tunnelState": "connected"},
					"properties": {
						"hardware": {
							"udid": "00008110-001A2B3C4D5E801E",
							"platform": "iOS",
							"reality": "physical",
							"deviceType": "iPhone",
							"marketingName": "iPhone 16"
						},
						"connection": {
							"authenticationType": "manualPairing",
							"pairingState": "paired",
							"state": "connected",
							"transportType": "localNetwork"
						},
						"state": {"name": "My iPhone", "bootState": "booted", "developerModeStatus": "enabled"}
					}
				}
			]
		}
	}`

	devices, err := parseDevicectlDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevicectlDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1: %+v", len(devices), devices)
	}

	device := devices[0]
	if device.Serial != "00008110-001A2B3C4D5E801E" {
		t.Fatalf("Serial = %q, want UDID", device.Serial)
	}
	if device.Name != "My iPhone" {
		t.Fatalf("Name = %q, want My iPhone", device.Name)
	}
	if device.DisplayState() != "running" {
		t.Fatalf("DisplayState() = %q, want running (state = %q)", device.DisplayState(), device.State)
	}
	if !device.Usable() {
		t.Fatal("Usable() = false, want true")
	}
}

func TestParseDevicectlDevicesPropertiesOnly(t *testing.T) {
	output := `{
		"result": {
			"devices": [
				{
					"identifier": "00008101-000A0C123456001E",
					"properties": {
						"connection": {
							"authenticationType": "manualPairing",
							"pairingState": "paired",
							"state": "connected",
							"transportType": "localNetwork"
						},
						"hardware": {
							"udid": "00008101-000A0C123456001E",
							"platform": "iOS",
							"reality": "physical",
							"deviceType": "iPhone",
							"marketingName": "iPhone 15 Pro",
							"productType": "iPhone16,1"
						},
						"state": {"bootState": "booted", "name": "Tauri iPhone", "visibilityClass": "default"}
					},
					"visibilityClass": "default"
				}
			]
		}
	}`

	devices, err := parseDevicectlDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevicectlDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1: %+v", len(devices), devices)
	}

	device := devices[0]
	if device.Serial != "00008101-000A0C123456001E" {
		t.Fatalf("Serial = %q, want UDID", device.Serial)
	}
	if device.Name != "Tauri iPhone" {
		t.Fatalf("Name = %q, want Tauri iPhone", device.Name)
	}
	if device.DisplayState() != "running" {
		t.Fatalf("DisplayState() = %q, want running (state = %q)", device.DisplayState(), device.State)
	}
}

func TestParseDevicectlDevicesKeepsLegacyFieldsMissingFromProperties(t *testing.T) {
	output := `{
		"result": {
			"devices": [
				{
					"identifier": "coredevice-id",
					"hardwareProperties": {
						"udid": "00008110-001A2B3C4D5E801E",
						"platform": "iOS",
						"reality": "physical",
						"marketingName": "iPad Pro"
					},
					"deviceProperties": {"name": "My iPad", "bootState": "booted"},
					"connectionProperties": {"pairingState": "paired", "tunnelState": "connected"},
					"properties": {
						"hardware": {"udid": "00008110-001A2B3C4D5E801E", "platform": "iOS"},
						"connection": {"pairingState": "paired", "state": "connected"}
					}
				}
			]
		}
	}`

	devices, err := parseDevicectlDevices([]byte(output))
	if err != nil {
		t.Fatalf("parseDevicectlDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1: %+v", len(devices), devices)
	}
	if devices[0].DisplayState() != "running" {
		t.Fatalf("DisplayState() = %q, want running (state = %q)", devices[0].DisplayState(), devices[0].State)
	}
}

func TestPhysicalState(t *testing.T) {
	booted := devicectlDeviceProps{BootState: "booted"}
	tests := []struct {
		name  string
		props devicectlDeviceProps
		conn  devicectlConnProps
		want  string
	}{
		{name: "legacy connected", conn: devicectlConnProps{PairingState: "paired", TunnelState: "connected"}, props: booted, want: "Booted"},
		{name: "properties connected", conn: devicectlConnProps{PairingState: "paired", State: "connected"}, props: booted, want: "Booted"},
		{name: "paired without tunnel", conn: devicectlConnProps{PairingState: "paired", TunnelState: "disconnected"}, props: booted, want: "Booted"},
		{name: "isConnected only", conn: devicectlConnProps{PairingState: "paired", IsConnected: true}, props: booted, want: "Booted"},
		{name: "unreachable", conn: devicectlConnProps{PairingState: "paired", TunnelState: "unavailable"}, props: booted, want: "offline"},
		{name: "connecting", conn: devicectlConnProps{PairingState: "paired", State: "connecting"}, props: booted, want: "offline"},
		{name: "unknown tunnel", conn: devicectlConnProps{PairingState: "paired", TunnelState: "bogus"}, props: booted, want: "offline"},
		{name: "no connection data", conn: devicectlConnProps{PairingState: "paired"}, props: booted, want: "offline"},
		{name: "unpaired", conn: devicectlConnProps{PairingState: "unpaired", TunnelState: "connected"}, props: booted, want: "unauthorized"},
		{name: "shutdown", conn: devicectlConnProps{PairingState: "paired", State: "connected"}, props: devicectlDeviceProps{BootState: "shutdown"}, want: "stopped"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := physicalState(devicectlHardware{}, tt.props, tt.conn); got != tt.want {
				t.Fatalf("physicalState() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStartStoppedSimulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:          "ios1",
		Name:        "iPhone 18 Pro",
		Platform:    mobile.PlatformIOS,
		Kind:        mobile.KindSimulator,
		State:       "Shutdown",
		Serial:      "AAAA",
		StartTarget: "AAAA",
	}

	if err := New(runner).Start(context.Background(), device); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	want := []string{"xcrun", "simctl", "boot", "AAAA"}
	if len(runner.gotCalls) != 1 || !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls, want)
	}
}

func TestStopRunningSimulator(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:       "c3d4",
		Name:     "iPhone 18 Pro",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindSimulator,
		Serial:   "AAAA",
		State:    "Booted",
	}

	if err := New(runner).Stop(context.Background(), device); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	want := []string{"xcrun", "simctl", "shutdown", "AAAA"}
	if len(runner.gotCalls) != 1 || !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls, want)
	}
}

func TestStopRejectsPhysicalIOS(t *testing.T) {
	device := mobile.Device{
		Name:     "My iPhone",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindDevice,
		State:    "Booted",
		Serial:   "00008110-001A2B3C4D5E801E",
	}
	if err := New(&fakeRunner{}).Stop(context.Background(), device); err == nil || !strings.Contains(err.Error(), "real iOS devices") {
		t.Fatalf("Stop() error = %v, want real iOS error", err)
	}
}

func TestStartRejectsPhysicalIOS(t *testing.T) {
	device := mobile.Device{
		Name:     "My iPhone",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindDevice,
		State:    "Booted",
		Serial:   "00008110-001A2B3C4D5E801E",
	}
	if err := New(&fakeRunner{}).Start(context.Background(), device); err == nil || !strings.Contains(err.Error(), "real iOS devices") {
		t.Fatalf("Start() error = %v, want real iOS error", err)
	}
}

func TestLaunchPhysicalIOSDevice(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:       "real1",
		Name:     "My iPhone",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindDevice,
		Serial:   "00008110-001A2B3C4D5E801E",
		State:    "Booted",
	}

	if err := New(runner).Launch(context.Background(), device, "com.example"); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	want := []string{"xcrun", "devicectl", "device", "process", "launch", "--device", device.Serial, "com.example"}
	if len(runner.gotCalls) != 1 || !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls, want)
	}
}

func TestUninstallPhysicalIOSDevice(t *testing.T) {
	runner := &fakeRunner{}
	device := mobile.Device{
		ID:       "real1",
		Name:     "My iPhone",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindDevice,
		Serial:   "00008110-001A2B3C4D5E801E",
		State:    "Booted",
	}

	if err := New(runner).Uninstall(context.Background(), device, "com.example"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	want := []string{"xcrun", "devicectl", "device", "uninstall", "app", "--device", device.Serial, "com.example"}
	if len(runner.gotCalls) != 1 || !reflect.DeepEqual(runner.gotCalls[0], want) {
		t.Fatalf("command = %v, want %v", runner.gotCalls, want)
	}
}

func TestResetAndLogUnsupportedOnPhysicalIOS(t *testing.T) {
	device := mobile.Device{
		ID:       "real1",
		Name:     "My iPhone",
		Platform: mobile.PlatformIOS,
		Kind:     mobile.KindDevice,
		Serial:   "00008110-001A2B3C4D5E801E",
		State:    "Booted",
	}
	runner := &fakeRunner{}

	if _, err := New(runner).Reset(context.Background(), device, "com.example"); err == nil || !strings.Contains(err.Error(), "reset is not supported on real iOS devices") {
		t.Fatalf("Reset() error = %v, want unsupported physical iOS", err)
	}
	if err := New(runner).Log(context.Background(), device, "com.example", io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "log streaming is not supported on real iOS devices") {
		t.Fatalf("Log() error = %v, want unsupported physical iOS", err)
	}
	if len(runner.gotCalls) != 0 || len(runner.gotStreamCalls) != 0 {
		t.Fatalf("commands = %v / %v, want none", runner.gotCalls, runner.gotStreamCalls)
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
	checks := 0
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			checks++
			if checks == 1 {
				return []byte("/tmp/MyApp.app\n"), nil, nil
			}
			return nil, []byte("The operation couldn't be completed. No such file or directory\n"), errors.New("exit status 2")
		case hasArg(args, "uninstall"):
			return nil, nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	if err := New(runner).Uninstall(context.Background(), testSimulator(), "com.example"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	want := [][]string{
		{"xcrun", "simctl", "get_app_container", "AAAA", "com.example"},
		{"xcrun", "simctl", "uninstall", "AAAA", "com.example"},
		{"xcrun", "simctl", "get_app_container", "AAAA", "com.example"},
	}
	if !reflect.DeepEqual(runner.gotCalls, want) {
		t.Fatalf("commands = %v, want %v", runner.gotCalls, want)
	}
}

func TestUninstallShutdownSimulator(t *testing.T) {
	device := testSimulator()
	device.State = "Shutdown"
	runner := &fakeRunner{}

	err := New(runner).Uninstall(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "simctl boot") {
		t.Fatalf("Uninstall() error = %v, want boot hint", err)
	}
	if len(runner.gotCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestUninstallNotInstalled(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "get_app_container") {
			return nil, []byte("The operation couldn't be completed. No such file or directory\n"), errors.New("exit status 2")
		}
		return nil, nil, errors.New("unexpected command")
	}

	err := New(runner).Uninstall(context.Background(), testSimulator(), "missing.app")
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("Uninstall() error = %v, want not installed error", err)
	}
	if len(runner.gotCalls) != 1 {
		t.Fatalf("commands = %v, want only the installation check", runner.gotCalls)
	}
}

func TestUninstallStillInstalled(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			return []byte("/tmp/MyApp.app\n"), nil, nil
		case hasArg(args, "uninstall"):
			return nil, nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	err := New(runner).Uninstall(context.Background(), testSimulator(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "still installed") {
		t.Fatalf("Uninstall() error = %v, want still installed error", err)
	}
	if len(runner.gotCalls) != 3 {
		t.Fatalf("commands = %v, want 3 calls", runner.gotCalls)
	}
}

func TestUninstallFailureIncludesStderr(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			return []byte("/tmp/MyApp.app\n"), nil, nil
		case hasArg(args, "uninstall"):
			return nil, []byte("No such file or directory\n"), errors.New("exit status 1")
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	err := New(runner).Uninstall(context.Background(), testSimulator(), "missing.app")
	if err == nil || !strings.Contains(err.Error(), "No such file or directory") {
		t.Fatalf("Uninstall() error = %v, want stderr message", err)
	}
}

func TestUninstallContainerCheckFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "get_app_container") {
			return nil, []byte("Unable to lookup in current state: Shutdown\n"), errors.New("exit status 149")
		}
		return nil, nil, errors.New("unexpected command")
	}

	err := New(runner).Uninstall(context.Background(), testSimulator(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "Unable to lookup") {
		t.Fatalf("Uninstall() error = %v, want container check error", err)
	}
}

func testSimulator() mobile.Device {
	return mobile.Device{
		Name:     "iPhone 15",
		Platform: mobile.PlatformIOS,
		Serial:   "AAAA",
		State:    "Booted",
	}
}

func TestResetBootedSimulator(t *testing.T) {
	udid := "AAAA"
	container := filepath.Join(t.TempDir(), "CoreSimulator", "Devices", udid,
		"data", "Containers", "Data", "Application", "APP")
	files := map[string]string{
		containerMetadataFile:                   "metadata",
		"Documents/data.db":                     "x",
		"Library/Preferences/com.example.plist": "x",
		"tmp/scratch":                           "x",
	}
	for name, content := range files {
		path := filepath.Join(container, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "terminate"):
			// The app is not running; this must not abort the reset.
			return nil, []byte("found nothing to terminate\n"), errors.New("exit status 3")
		case hasArg(args, "privacy"):
			return nil, nil, nil
		case hasArg(args, "get_app_container"):
			if hasArg(args, "data") {
				return []byte(container + "\n"), nil, nil
			}
			return []byte("/tmp/MyApp.app\n"), nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	report, err := New(runner).Reset(context.Background(), testSimulator(), "com.example")
	if err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if !report.DataCleared {
		t.Error("DataCleared = false, want true")
	}
	if report.PermissionsReset != -1 {
		t.Errorf("PermissionsReset = %d, want -1", report.PermissionsReset)
	}
	if data, err := os.ReadFile(filepath.Join(container, containerMetadataFile)); err != nil || string(data) != "metadata" {
		t.Errorf("metadata = %q, %v; want preserved", data, err)
	}
	for _, dir := range freshInstallDataDirs {
		entries, err := os.ReadDir(filepath.Join(container, filepath.FromSlash(dir)))
		if err != nil {
			t.Errorf("fresh-install dir %s missing: %v", dir, err)
			continue
		}
		if len(entries) != 0 {
			t.Errorf("%s contains %d entries, want empty", dir, len(entries))
		}
	}
	want := [][]string{
		{"xcrun", "simctl", "get_app_container", "AAAA", "com.example"},
		{"xcrun", "simctl", "terminate", "AAAA", "com.example"},
		{"xcrun", "simctl", "privacy", "AAAA", "reset", "all", "com.example"},
		{"xcrun", "simctl", "get_app_container", "AAAA", "com.example", "data"},
	}
	if !reflect.DeepEqual(runner.gotCalls, want) {
		t.Fatalf("commands = %v, want %v", runner.gotCalls, want)
	}
}

func TestResetNotInstalled(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "get_app_container") {
			return nil, []byte("The operation couldn't be completed. No such file or directory\n"), errors.New("exit status 2")
		}
		return nil, nil, errors.New("unexpected command")
	}

	_, err := New(runner).Reset(context.Background(), testSimulator(), "missing.app")
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("Reset() error = %v, want not installed error", err)
	}
	if len(runner.gotCalls) != 1 {
		t.Fatalf("commands = %v, want only the installation check", runner.gotCalls)
	}
}

func TestResetTerminateFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			return []byte("/tmp/MyApp.app\n"), nil, nil
		case hasArg(args, "terminate"):
			return nil, []byte("Simulator device failed to terminate com.example.\n"), errors.New("exit status 3")
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	_, err := New(runner).Reset(context.Background(), testSimulator(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "simctl terminate") {
		t.Fatalf("Reset() error = %v, want terminate error", err)
	}
	if len(runner.gotCalls) != 2 {
		t.Fatalf("commands = %v, want installation check and terminate", runner.gotCalls)
	}
}

func TestResetShutdownSimulator(t *testing.T) {
	device := testSimulator()
	device.State = "Shutdown"
	runner := &fakeRunner{}

	_, err := New(runner).Reset(context.Background(), device, "com.example")
	if err == nil || !strings.Contains(err.Error(), "simctl boot") {
		t.Fatalf("Reset() error = %v, want boot hint", err)
	}
	if len(runner.gotCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestResetRejectsUnsafeContainer(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "terminate"), hasArg(args, "privacy"):
			return nil, nil, nil
		case hasArg(args, "get_app_container"):
			if hasArg(args, "data") {
				return []byte(dir + "\n"), nil, nil
			}
			return []byte("/tmp/MyApp.app\n"), nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	_, err := New(runner).Reset(context.Background(), testSimulator(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "unsafe container path") {
		t.Fatalf("Reset() error = %v, want unsafe path error", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("keep file was removed: %v", err)
	}
}

func TestResetPrivacyFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(_ string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			return []byte("/tmp/MyApp.app\n"), nil, nil
		case hasArg(args, "terminate"):
			return nil, nil, nil
		default:
			return nil, []byte("privacy reset failed\n"), errors.New("exit status 1")
		}
	}

	_, err := New(runner).Reset(context.Background(), testSimulator(), "com.example")
	if err == nil || !strings.Contains(err.Error(), "privacy reset failed") {
		t.Fatalf("Reset() error = %v, want privacy error", err)
	}
}

func TestLogBootedSimulator(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		switch {
		case hasArg(args, "get_app_container"):
			return []byte("/tmp/MyApp.app\n"), nil, nil
		case name == "plutil":
			return []byte("MyApp\n"), nil, nil
		default:
			return nil, nil, errors.New("unexpected command")
		}
	}

	var stdout, stderr bytes.Buffer
	runner.runStreamFn = func(_ context.Context, _ string, _ []string, out io.Writer, _ io.Writer) error {
		fmt.Fprintln(out, "log line")
		return nil
	}

	if err := New(runner).Log(context.Background(), testSimulator(), "com.example", &stdout, &stderr); err != nil {
		t.Fatalf("Log() error = %v", err)
	}
	if !strings.Contains(stdout.String(), "log line") {
		t.Errorf("stdout = %q, want log line", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Streaming logs for com.example") {
		t.Errorf("stderr = %q, want streaming message", stderr.String())
	}

	runner.mu.Lock()
	gotStreams := runner.gotStreamCalls
	gotCalls := runner.gotCalls
	runner.mu.Unlock()
	wantStream := []string{
		"xcrun", "simctl", "spawn", "AAAA", "log", "stream",
		"--style", "compact", "--level", "debug",
		"--predicate", `process == "MyApp" OR subsystem == "com.example"`,
	}
	if len(gotStreams) != 1 || !reflect.DeepEqual(gotStreams[0], wantStream) {
		t.Errorf("stream command = %v, want %v", gotStreams, wantStream)
	}
	wantPlist := []string{"plutil", "-extract", "CFBundleExecutable", "raw", "-o", "-", "/tmp/MyApp.app/Info.plist"}
	if len(gotCalls) != 2 || !reflect.DeepEqual(gotCalls[1], wantPlist) {
		t.Errorf("plutil command = %v, want %v", gotCalls, wantPlist)
	}
}

func TestLogShutdownSimulator(t *testing.T) {
	device := testSimulator()
	device.State = "Shutdown"
	runner := &fakeRunner{}

	err := New(runner).Log(context.Background(), device, "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "simctl boot") {
		t.Fatalf("Log() error = %v, want boot hint", err)
	}
	if len(runner.gotCalls) != 0 || len(runner.gotStreamCalls) != 0 {
		t.Fatalf("commands = %v, want none", runner.gotCalls)
	}
}

func TestLogContainerFailure(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("Invalid bundle identifier\n"),
	}

	err := New(runner).Log(context.Background(), testSimulator(), "missing.app", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "Invalid bundle identifier") {
		t.Fatalf("Log() error = %v, want container error", err)
	}
}

func TestLogMissingExecutable(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "get_app_container") {
			return []byte("/tmp/MyApp.app\n"), nil, nil
		}
		return nil, []byte("CFBundleExecutable does not exist\n"), errors.New("exit status 1")
	}

	err := New(runner).Log(context.Background(), testSimulator(), "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "CFBundleExecutable does not exist") {
		t.Fatalf("Log() error = %v, want executable error", err)
	}
}

func TestLogStreamFailure(t *testing.T) {
	runner := &fakeRunner{}
	runner.runFn = func(name string, args ...string) ([]byte, []byte, error) {
		if hasArg(args, "get_app_container") {
			return []byte("/tmp/MyApp.app\n"), nil, nil
		}
		return []byte("MyApp\n"), nil, nil
	}
	runner.runStreamErr = errors.New("stream failed")

	err := New(runner).Log(context.Background(), testSimulator(), "com.example", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "simctl log stream: stream failed") {
		t.Fatalf("Log() error = %v, want stream error", err)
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
