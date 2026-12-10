// Package ios discovers iOS simulators and physical devices through xcrun.
package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nichidori/mobi/internal/execx"
	"github.com/nichidori/mobi/internal/mobile"
)

// Driver discovers iOS simulators with xcrun simctl.
type Driver struct {
	runner execx.Runner
}

// New returns an iOS driver that runs commands through runner.
func New(runner execx.Runner) *Driver {
	return &Driver{runner: runner}
}

// Platform returns ios.
func (d *Driver) Platform() mobile.Platform {
	return mobile.PlatformIOS
}

// List returns available iOS simulators and physical devices. Non-iOS runtimes
// and non-iOS hardware are ignored. Physical-device discovery requires Xcode
// 15+; simulator-only Xcode versions still return simulators.
func (d *Driver) List(ctx context.Context) ([]mobile.Device, error) {
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return nil, fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	stdout, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "list", "devices", "available", "--json")
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return nil, fmt.Errorf("xcrun simctl list devices: %s", msg)
		}
		return nil, fmt.Errorf("xcrun simctl list devices: %w", err)
	}

	devices, err := parseDevices(stdout)
	if err != nil {
		return nil, err
	}

	physical, physicalErr := d.listPhysical(ctx)
	if physicalErr == nil {
		devices = append(devices, physical...)
	}

	return devices, nil
}

func (d *Driver) listPhysical(ctx context.Context) ([]mobile.Device, error) {
	stdout, stderr, err := d.runner.Run(ctx, "xcrun", "devicectl", "list", "devices", "-q", "--json-output", "-")
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return nil, fmt.Errorf("xcrun devicectl list devices: %s", msg)
		}
		return nil, fmt.Errorf("xcrun devicectl list devices: %w", err)
	}
	return parseDevicectlDevices(stdout)
}

type simctlOutput struct {
	Devices map[string][]simctlDevice `json:"devices"`
}

type simctlDevice struct {
	UDID        string `json:"udid"`
	Name        string `json:"name"`
	State       string `json:"state"`
	IsAvailable *bool  `json:"isAvailable"`
}

func parseDevices(output []byte) ([]mobile.Device, error) {
	var out simctlOutput
	if err := json.Unmarshal(output, &out); err != nil {
		return nil, fmt.Errorf("parse simctl output: %w", err)
	}

	var devices []mobile.Device
	for runtime, simulators := range out.Devices {
		if !isIOSRuntime(runtime) {
			continue
		}
		for _, sim := range simulators {
			if sim.UDID == "" {
				continue
			}
			if sim.IsAvailable != nil && !*sim.IsAvailable {
				continue
			}
			device := mobile.NewDevice(mobile.PlatformIOS, sim.UDID, sim.Name, sim.State)
			device.Kind = mobile.KindSimulator
			devices = append(devices, device)
		}
	}

	return devices, nil
}

type devicectlOutput struct {
	Result devicectlResult `json:"result"`
}

type devicectlResult struct {
	Devices []devicectlDevice `json:"devices"`
}

type devicectlDevice struct {
	Identifier           string               `json:"identifier"`
	HardwareProperties   devicectlHardware    `json:"hardwareProperties"`
	DeviceProperties     devicectlDeviceProps `json:"deviceProperties"`
	ConnectionProperties devicectlConnProps   `json:"connectionProperties"`
	Properties           *devicectlProperties `json:"properties"`
}

// devicectlProperties is the consolidated dictionary introduced with
// devicectl JSON version 5. Device state lives in "state", not "device".
type devicectlProperties struct {
	Hardware   devicectlHardware    `json:"hardware"`
	Device     devicectlDeviceProps `json:"device"`
	State      devicectlDeviceProps `json:"state"`
	Connection devicectlConnProps   `json:"connection"`
}

type devicectlHardware struct {
	UDID                 string `json:"udid"`
	Name                 string `json:"name"`
	Platform             string `json:"platform"`
	Reality              string `json:"reality"`
	DeviceType           string `json:"deviceType"`
	MarketingName        string `json:"marketingName"`
	DDIServicesAvailable bool   `json:"ddiServicesAvailable"`
}

type devicectlDeviceProps struct {
	Name                 string `json:"name"`
	BootState            string `json:"bootState"`
	DeveloperModeStatus  string `json:"developerModeStatus"`
	DDIServicesAvailable bool   `json:"ddiServicesAvailable"`
}

type devicectlConnProps struct {
	PairingState   string `json:"pairingState"`
	TunnelState    string `json:"tunnelState"`
	State          string `json:"state"` // Xcode 27+ replacement for tunnelState
	IsConnected    bool   `json:"isConnected"`
	Authentication string `json:"authenticationType"`
}

func parseDevicectlDevices(output []byte) ([]mobile.Device, error) {
	var out devicectlOutput
	if err := json.Unmarshal(output, &out); err != nil {
		return nil, fmt.Errorf("parse devicectl output: %w", err)
	}

	var devices []mobile.Device
	for _, dev := range out.Result.Devices {
		hardware := dev.HardwareProperties
		deviceProps := dev.DeviceProperties
		conn := dev.ConnectionProperties
		if props := dev.Properties; props != nil {
			hardware = mergeHardware(hardware, props.Hardware)
			deviceProps = mergeDeviceProps(deviceProps, props.Device)
			deviceProps = mergeDeviceProps(deviceProps, props.State)
			conn = mergeConnProps(conn, props.Connection)
		}

		if !strings.EqualFold(hardware.Platform, "iOS") {
			continue
		}
		if !strings.EqualFold(hardware.Reality, "physical") {
			continue
		}

		serial := firstNonEmpty(hardware.UDID, dev.Identifier)
		if serial == "" {
			continue
		}
		name := firstNonEmpty(deviceProps.Name, hardware.Name, hardware.MarketingName, serial)

		device := mobile.NewDevice(mobile.PlatformIOS, serial, name, physicalState(hardware, deviceProps, conn))
		device.Kind = mobile.KindDevice
		device.StartTarget = serial
		device.IDSerial = serial
		devices = append(devices, device)
	}

	return devices, nil
}

func physicalState(hardware devicectlHardware, deviceProps devicectlDeviceProps, conn devicectlConnProps) string {
	pairing := strings.ToLower(strings.TrimSpace(conn.PairingState))
	if pairing != "" && pairing != "paired" {
		if pairing == "unpaired" {
			return "unauthorized"
		}
		return "offline"
	}

	// devicectl opens a tunnel on demand, so "disconnected" is still usable.
	// Only "unavailable"/"connecting" mean the device cannot be reached.
	tunnel := strings.ToLower(strings.TrimSpace(firstNonEmpty(conn.State, conn.TunnelState)))
	switch tunnel {
	case "", "connected", "available", "disconnected":
	default:
		return "offline"
	}
	if tunnel == "" && !conn.IsConnected {
		return "offline"
	}

	boot := strings.ToLower(strings.TrimSpace(deviceProps.BootState))
	if boot != "" && boot != "booted" && boot != "running" {
		return "stopped"
	}

	return "Booted"
}

func mergeHardware(base, over devicectlHardware) devicectlHardware {
	base.UDID = firstNonEmpty(over.UDID, base.UDID)
	base.Name = firstNonEmpty(over.Name, base.Name)
	base.Platform = firstNonEmpty(over.Platform, base.Platform)
	base.Reality = firstNonEmpty(over.Reality, base.Reality)
	base.DeviceType = firstNonEmpty(over.DeviceType, base.DeviceType)
	base.MarketingName = firstNonEmpty(over.MarketingName, base.MarketingName)
	base.DDIServicesAvailable = base.DDIServicesAvailable || over.DDIServicesAvailable
	return base
}

func mergeDeviceProps(base, over devicectlDeviceProps) devicectlDeviceProps {
	base.Name = firstNonEmpty(over.Name, base.Name)
	base.BootState = firstNonEmpty(over.BootState, base.BootState)
	base.DeveloperModeStatus = firstNonEmpty(over.DeveloperModeStatus, base.DeveloperModeStatus)
	base.DDIServicesAvailable = base.DDIServicesAvailable || over.DDIServicesAvailable
	return base
}

func mergeConnProps(base, over devicectlConnProps) devicectlConnProps {
	base.PairingState = firstNonEmpty(over.PairingState, base.PairingState)
	base.TunnelState = firstNonEmpty(over.TunnelState, base.TunnelState)
	base.State = firstNonEmpty(over.State, base.State)
	base.IsConnected = base.IsConnected || over.IsConnected
	base.Authentication = firstNonEmpty(over.Authentication, base.Authentication)
	return base
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func isIOSRuntime(runtime string) bool {
	return strings.Contains(runtime, ".iOS-") || strings.HasSuffix(runtime, ".iOS")
}

// Start starts a stopped iOS simulator. Physical iOS devices cannot be started.
func (d *Driver) Start(ctx context.Context, device mobile.Device) error {
	if isPhysicalIOS(device) {
		return fmt.Errorf("start is not supported on real iOS devices")
	}
	if device.Kind != mobile.KindSimulator && device.Platform != mobile.PlatformIOS {
		return fmt.Errorf("device %s is not an iOS simulator", device.Name)
	}
	if device.State == "Booted" || device.DisplayState() == "running" {
		return nil
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	serial := firstNonEmpty(device.StartTarget, device.Serial, device.IDSerial)
	if serial == "" {
		return fmt.Errorf("device %s has no simulator UDID", device.Name)
	}
	if strings.HasPrefix(serial, "avd:") {
		serial = strings.TrimPrefix(serial, "avd:")
	}

	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "boot", serial)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return fmt.Errorf("simctl boot: %s", msg)
		}
		return fmt.Errorf("simctl boot: %w", err)
	}
	return nil
}

// Stop shuts down a running iOS simulator. Physical iOS devices cannot be stopped.
func (d *Driver) Stop(ctx context.Context, device mobile.Device) error {
	if isPhysicalIOS(device) {
		return fmt.Errorf("stop is not supported on real iOS devices")
	}
	if device.Kind != mobile.KindSimulator {
		return fmt.Errorf("device %s is not an iOS simulator", device.Name)
	}
	if device.State != "Booted" && device.DisplayState() != "running" {
		return nil
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	serial := firstNonEmpty(device.Serial, device.StartTarget, device.IDSerial)
	if serial == "" {
		return fmt.Errorf("device %s has no simulator UDID", device.Name)
	}
	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "shutdown", serial)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return fmt.Errorf("simctl shutdown: %s", msg)
		}
		return fmt.Errorf("simctl shutdown: %w", err)
	}
	return nil
}

// Launch starts bundleID on a booted simulator or ready physical iOS device.
func (d *Driver) Launch(ctx context.Context, device mobile.Device, bundleID string) error {
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	if isPhysicalIOS(device) {
		if device.DisplayState() != "running" {
			return fmt.Errorf("device %s is %q; physical iOS device is not ready", device.Name, device.State)
		}
		_, stderr, err := d.runner.Run(ctx, "xcrun", "devicectl", "device", "process", "launch", "--device", device.Serial, bundleID)
		if err != nil {
			if msg := strings.TrimSpace(string(stderr)); msg != "" {
				return fmt.Errorf("devicectl process launch: %s", msg)
			}
			return fmt.Errorf("devicectl process launch: %w", err)
		}
		return nil
	}

	if device.State != "Booted" {
		return fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}
	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "launch", device.Serial, bundleID)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return fmt.Errorf("simctl launch: %s", msg)
		}
		return fmt.Errorf("simctl launch: %w", err)
	}
	return nil
}

func isPhysicalIOS(device mobile.Device) bool {
	return device.Platform == mobile.PlatformIOS && device.Kind == mobile.KindDevice
}

// Log streams bundleID logs from a booted simulator using unified logging.
func (d *Driver) Log(ctx context.Context, device mobile.Device, bundleID string, stdout, stderr io.Writer) error {
	if isPhysicalIOS(device) {
		return fmt.Errorf("log streaming is not supported on real iOS devices with Xcode-only tooling")
	}
	if device.State != "Booted" {
		return fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}
	if _, err := d.runner.LookPath("plutil"); err != nil {
		return fmt.Errorf("plutil not found in PATH: iOS support requires macOS with Xcode")
	}

	appPath, err := d.appContainer(ctx, device.Serial, bundleID)
	if err != nil {
		return err
	}
	executable, err := d.bundleExecutable(ctx, appPath)
	if err != nil {
		return err
	}

	fmt.Fprintf(stderr, "Streaming logs for %s on %s (%s)...\n", bundleID, device.Name, device.ID)
	predicate := fmt.Sprintf(`process == "%s" OR subsystem == "%s"`, executable, bundleID)
	err = d.runner.RunStream(ctx, "xcrun", []string{
		"simctl", "spawn", device.Serial, "log", "stream",
		"--style", "compact", "--level", "debug",
		"--predicate", predicate,
	}, stdout, stderr)
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "Stopped.")
		return nil
	}
	if err != nil {
		return fmt.Errorf("simctl log stream: %w", err)
	}
	return nil
}

func (d *Driver) appContainer(ctx context.Context, udid, bundleID string) (string, error) {
	stdout, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "get_app_container", udid, bundleID, "app")
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return "", fmt.Errorf("simctl get_app_container: %s", msg)
		}
		return "", fmt.Errorf("simctl get_app_container: %w", err)
	}
	appPath := strings.TrimSpace(string(stdout))
	if appPath == "" {
		return "", fmt.Errorf("simctl get_app_container: empty app container path")
	}
	return appPath, nil
}

func (d *Driver) bundleExecutable(ctx context.Context, appPath string) (string, error) {
	plist := filepath.Join(appPath, "Info.plist")
	stdout, stderr, err := d.runner.Run(ctx, "plutil", "-extract", "CFBundleExecutable", "raw", "-o", "-", plist)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return "", fmt.Errorf("read CFBundleExecutable: %s", msg)
		}
		return "", fmt.Errorf("read CFBundleExecutable: %w", err)
	}
	executable := strings.TrimSpace(string(stdout))
	if executable == "" {
		return "", fmt.Errorf("read CFBundleExecutable: empty value in %s", plist)
	}
	return executable, nil
}

// Uninstall removes bundleID from a booted simulator or ready physical iOS device.
func (d *Driver) Uninstall(ctx context.Context, device mobile.Device, bundleID string) error {
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	if isPhysicalIOS(device) {
		if device.DisplayState() != "running" {
			return fmt.Errorf("device %s is %q; physical iOS device is not ready", device.Name, device.State)
		}
		_, stderr, err := d.runner.Run(ctx, "xcrun", "devicectl", "device", "uninstall", "app", "--device", device.Serial, bundleID)
		if err != nil {
			if msg := strings.TrimSpace(string(stderr)); msg != "" {
				return fmt.Errorf("devicectl uninstall app: %s", msg)
			}
			return fmt.Errorf("devicectl uninstall app: %w", err)
		}
		return nil
	}

	if device.State != "Booted" {
		return fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}

	installed, err := d.simulatorAppInstalled(ctx, device, bundleID)
	if err != nil {
		return err
	}
	if !installed {
		return fmt.Errorf("%s is not installed on %s (%s)", bundleID, device.Name, device.ID)
	}

	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "uninstall", device.Serial, bundleID)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return fmt.Errorf("simctl uninstall: %s", msg)
		}
		return fmt.Errorf("simctl uninstall: %w", err)
	}

	installed, err = d.simulatorAppInstalled(ctx, device, bundleID)
	if err != nil {
		return err
	}
	if installed {
		return fmt.Errorf("%s is still installed on %s (%s) after simctl uninstall", bundleID, device.Name, device.ID)
	}
	return nil
}

// simulatorAppInstalled reports whether bundleID has an app container on the
// simulator. simctl exits non-zero when the bundle is not installed.
func (d *Driver) simulatorAppInstalled(ctx context.Context, device mobile.Device, bundleID string) (bool, error) {
	stdout, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "get_app_container", device.Serial, bundleID)
	if err == nil {
		return strings.TrimSpace(string(stdout)) != "", nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return false, ctxErr
	}
	msg := strings.TrimSpace(string(stderr))
	if msg == "" || simctlSaysNotInstalled(msg) {
		return false, nil
	}
	return false, fmt.Errorf("simctl get_app_container: %s", msg)
}

func simctlSaysNotInstalled(msg string) bool {
	lower := strings.ToLower(msg)
	for _, marker := range []string{
		"no such file or directory",
		"not installed",
		"no such application",
		"invalid bundle identifier",
		"could not find",
		"unknown app",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

const containerMetadataFile = ".com.apple.mobile_container_manager.metadata.plist"

// freshInstallDataDirs is the data container layout iOS creates at install
// time. iOS does not recreate these directories on relaunch, so clearing must
// restore them or apps that rely on them (for example tmp for downloads) fail.
var freshInstallDataDirs = []string{
	"Documents",
	"Library/Caches",
	"Library/Preferences",
	"SystemData",
	"tmp",
}

// Reset clears bundleID's data container and privacy permissions on a booted
// simulator.
func (d *Driver) Reset(ctx context.Context, device mobile.Device, bundleID string) (mobile.ResetReport, error) {
	var report mobile.ResetReport
	if isPhysicalIOS(device) {
		return report, fmt.Errorf("reset is not supported on real iOS devices")
	}
	if device.State != "Booted" {
		return report, fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return report, fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	// simctl privacy exits successfully without changing anything for a bundle
	// that is not installed, so verify installation before reporting success.
	installed, err := d.simulatorAppInstalled(ctx, device, bundleID)
	if err != nil {
		return report, err
	}
	if !installed {
		return report, fmt.Errorf("%s is not installed on %s (%s)", bundleID, device.Name, device.ID)
	}

	// Best effort: the app may not be running. simctl signals that case as an
	// error, so ignore only those errors and surface real termination failures.
	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "terminate", device.Serial, bundleID)
	if err != nil && !simctlSaysNothingToTerminate(string(stderr)) {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return report, fmt.Errorf("simctl terminate: %s", msg)
		}
		return report, fmt.Errorf("simctl terminate: %w", err)
	}

	_, stderr, err = d.runner.Run(ctx, "xcrun", "simctl", "privacy", device.Serial, "reset", "all", bundleID)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return report, fmt.Errorf("simctl privacy: %s", msg)
		}
		return report, fmt.Errorf("simctl privacy: %w", err)
	}
	report.PermissionsReset = -1

	stdout, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "get_app_container", device.Serial, bundleID, "data")
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return report, fmt.Errorf("simctl get_app_container: %s", msg)
		}
		return report, fmt.Errorf("simctl get_app_container: %w", err)
	}
	if err := purgeContainer(strings.TrimSpace(string(stdout)), device.Serial); err != nil {
		return report, err
	}
	report.DataCleared = true
	return report, nil
}

func simctlSaysNothingToTerminate(stderr string) bool {
	lower := strings.ToLower(stderr)
	for _, marker := range []string{
		"found nothing to terminate",
		"not currently running",
		"no such process",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func purgeContainer(container, udid string) error {
	if container == "" {
		return fmt.Errorf("clear data: simctl returned an empty container path")
	}

	abs, err := filepath.Abs(container)
	if err != nil {
		return fmt.Errorf("clear data: resolve container path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return fmt.Errorf("clear data: resolve container path: %w", err)
	}

	marker := filepath.ToSlash(filepath.Join(
		"CoreSimulator", "Devices", udid, "data", "Containers", "Data", "Application",
	))
	if !strings.Contains(filepath.ToSlash(resolved), "/"+marker+"/") {
		return fmt.Errorf("clear data: refusing unsafe container path %q", resolved)
	}

	entries, err := os.ReadDir(resolved)
	if err != nil {
		return fmt.Errorf("clear data: read container: %w", err)
	}
	for _, entry := range entries {
		// The metadata file binds the container to its bundle. Removing it
		// orphans the container and breaks subsequent resets and launches.
		if entry.Name() == containerMetadataFile {
			continue
		}
		if err := os.RemoveAll(filepath.Join(resolved, entry.Name())); err != nil {
			return fmt.Errorf("clear data: remove %s: %w", entry.Name(), err)
		}
	}
	for _, dir := range freshInstallDataDirs {
		if err := os.MkdirAll(filepath.Join(resolved, filepath.FromSlash(dir)), 0o755); err != nil {
			return fmt.Errorf("clear data: recreate %s: %w", dir, err)
		}
	}
	if err := verifyContainerCleared(resolved); err != nil {
		return fmt.Errorf("clear data: %w", err)
	}
	return nil
}

func verifyContainerCleared(container string) error {
	return filepath.WalkDir(container, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if path == filepath.Join(container, containerMetadataFile) {
			return nil
		}
		return fmt.Errorf("app data remains at %s", path)
	})
}
