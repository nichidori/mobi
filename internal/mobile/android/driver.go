// Package android discovers Android devices through adb.
package android

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nichidori/mobi/internal/execx"
	"github.com/nichidori/mobi/internal/mobile"
)

const defaultPollInterval = time.Second

// Driver discovers Android devices with adb.
type Driver struct {
	runner       execx.Runner
	pollInterval time.Duration
}

// New returns an Android driver that runs commands through runner.
func New(runner execx.Runner) *Driver {
	return &Driver{runner: runner, pollInterval: defaultPollInterval}
}

// Platform returns android.
func (d *Driver) Platform() mobile.Platform {
	return mobile.PlatformAndroid
}

// List returns all devices reported by adb, including unauthorized and
// offline ones.
func (d *Driver) List(ctx context.Context) ([]mobile.Device, error) {
	if _, err := d.runner.LookPath("adb"); err != nil {
		return nil, fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	stdout, stderr, err := d.runner.Run(ctx, "adb", "devices", "-l")
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return nil, fmt.Errorf("adb devices: %s", msg)
		}
		return nil, fmt.Errorf("adb devices: %w", err)
	}

	devices := parseDevices(stdout)
	for i := range devices {
		devices[i] = d.enrichDevice(ctx, devices[i])
	}
	devices = append(devices, d.stoppedAVDs(ctx, devices)...)
	return devices, nil
}

func parseDevices(output []byte) []mobile.Device {
	var devices []mobile.Device

	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		serial, state := fields[0], fields[1]
		attrs := make(map[string]string)
		for _, field := range fields[2:] {
			key, value, ok := strings.Cut(field, ":")
			if ok {
				attrs[key] = value
			}
		}

		name := strings.ReplaceAll(attrs["model"], "_", " ")
		device := mobile.NewDevice(mobile.PlatformAndroid, serial, name, state)
		device.Kind = androidKind(serial)
		device.StartTarget = serial
		device.IDSerial = serial
		devices = append(devices, device)
	}

	return devices
}

func (d *Driver) stoppedAVDs(ctx context.Context, connected []mobile.Device) []mobile.Device {
	emulatorPath, err := d.findEmulator()
	if err != nil {
		return nil
	}

	stdout, _, err := d.runner.Run(ctx, emulatorPath, "-list-avds")
	if err != nil {
		return nil
	}

	running := make(map[string]bool)
	for _, device := range connected {
		if device.Kind != mobile.KindEmulator {
			continue
		}
		name := strings.TrimPrefix(device.StartTarget, "avd:")
		if name != "" {
			running[name] = true
		}
	}

	var stopped []mobile.Device
	for _, name := range parseAVDs(stdout) {
		if name == "" || running[name] {
			continue
		}
		idSerial := "avd:" + name
		device := mobile.Device{
			ID:          mobile.NewID(mobile.PlatformAndroid, idSerial),
			Name:        name,
			Platform:    mobile.PlatformAndroid,
			Kind:        mobile.KindEmulator,
			State:       "Shutdown",
			StartTarget: idSerial,
			IDSerial:    idSerial,
		}
		stopped = append(stopped, device)
	}
	return stopped
}

func parseAVDs(output []byte) []string {
	var names []string
	for _, line := range strings.Split(string(output), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		names = append(names, name)
	}
	return names
}

func androidKind(serial string) mobile.DeviceKind {
	if isEmulatorSerial(serial) {
		return mobile.KindEmulator
	}
	return mobile.KindDevice
}

func isEmulatorSerial(serial string) bool {
	return strings.HasPrefix(serial, "emulator-")
}

func (d *Driver) enrichDevice(ctx context.Context, device mobile.Device) mobile.Device {
	device.Kind = androidKind(device.Serial)
	if device.Kind == mobile.KindDevice {
		device.Kind = mobile.KindDevice
	}
	if device.State != "device" || device.Serial == "" {
		return device
	}

	props := d.readProperties(ctx, device.Serial)
	emulator := device.Kind == mobile.KindEmulator || isEmulatorProperty(props)
	if emulator {
		device.Kind = mobile.KindEmulator
	} else {
		device.Kind = mobile.KindDevice
	}

	avdName := firstNonEmpty(props["ro.boot.qemu.avd_name"], props["ro.kernel.qemu.avd_name"])
	if avdName != "" {
		if device.Name == "" || isEmulatorSerial(device.Name) {
			device.Name = avdName
		}
		device.StartTarget = "avd:" + avdName
		device.IDSerial = "avd:" + avdName
		device.ID = mobile.NewID(mobile.PlatformAndroid, device.IDSerial)
	} else {
		device.StartTarget = device.Serial
		device.IDSerial = device.Serial
	}

	return device
}

func (d *Driver) readProperties(ctx context.Context, serial string) map[string]string {
	props := make(map[string]string)
	for _, name := range []string{
		"ro.kernel.qemu",
		"ro.boot.qemu",
		"ro.build.characteristics",
		"ro.boot.qemu.avd_name",
		"ro.kernel.qemu.avd_name",
	} {
		stdout, _, err := d.runner.Run(ctx, "adb", "-s", serial, "shell", "getprop", name)
		if err != nil {
			continue
		}
		props[name] = strings.TrimSpace(string(stdout))
	}
	return props
}

func isEmulatorProperty(props map[string]string) bool {
	if props["ro.kernel.qemu"] == "1" || props["ro.boot.qemu"] == "1" {
		return true
	}
	characteristics := strings.ToLower(props["ro.build.characteristics"])
	if strings.Contains(characteristics, "emulator") {
		return true
	}
	return props["ro.boot.qemu.avd_name"] != "" || props["ro.kernel.qemu.avd_name"] != ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// Start starts a stopped Android emulator. Real Android hardware cannot be started.
func (d *Driver) Start(ctx context.Context, device mobile.Device) error {
	if device.Kind == mobile.KindDevice {
		return fmt.Errorf("start is not supported on real Android devices")
	}
	if device.Kind != mobile.KindEmulator {
		return fmt.Errorf("device %s is not an Android emulator", device.Name)
	}
	if device.DisplayState() == "running" {
		return nil
	}

	target := firstNonEmpty(device.StartTarget, device.IDSerial, device.Serial)
	if target == "" {
		return fmt.Errorf("device %s has no Android emulator start target", device.Name)
	}
	avdName := strings.TrimPrefix(target, "avd:")
	if avdName == "" {
		return fmt.Errorf("device %s has no Android Virtual Device name", device.Name)
	}

	emulatorPath, err := d.findEmulator()
	if err != nil {
		return err
	}
	return d.runner.StartDetached(emulatorPath, []string{"-avd", avdName}, io.Discard, io.Discard)
}

func (d *Driver) findEmulator() (string, error) {
	if path, err := d.runner.LookPath("emulator"); err == nil {
		return path, nil
	}

	roots := []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, name := range []string{"emulator", "emulator.exe"} {
			path := filepath.Join(root, "emulator", name)
			if fileExists(path) {
				return path, nil
			}
		}
	}

	return "", fmt.Errorf("emulator not found in PATH or Android SDK emulator directory")
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Stop shuts down a running Android emulator. Real Android hardware cannot be stopped.
func (d *Driver) Stop(ctx context.Context, device mobile.Device) error {
	if device.Kind == mobile.KindDevice {
		return fmt.Errorf("stop is not supported on real Android devices")
	}
	if device.Kind != mobile.KindEmulator {
		return fmt.Errorf("device %s is not an Android emulator", device.Name)
	}
	if device.State != "device" {
		return nil
	}
	if _, err := d.runner.LookPath("adb"); err != nil {
		return fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", device.Serial, "emu", "kill")
	if err != nil {
		return commandError("adb emu kill", stdout, stderr, err)
	}
	return nil
}

// Launch starts the launcher activity for pkg on device.
func (d *Driver) Launch(ctx context.Context, device mobile.Device, pkg string) error {
	if device.State != "device" {
		return fmt.Errorf("device %s is %q; wait for it to become ready", device.Name, device.State)
	}
	if _, err := d.runner.LookPath("adb"); err != nil {
		return fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	component, resolveErr := d.resolveActivity(ctx, device.Serial, pkg)
	if resolveErr == nil {
		return d.startActivity(ctx, device.Serial, component)
	}

	if err := d.launchWithMonkey(ctx, device.Serial, pkg); err != nil {
		return fmt.Errorf("launch %s: %v; monkey fallback failed: %w", pkg, resolveErr, err)
	}
	return nil
}

// Uninstall removes pkg from device.
func (d *Driver) Uninstall(ctx context.Context, device mobile.Device, pkg string) error {
	if device.State != "device" {
		return fmt.Errorf("device %s is %q; wait for it to become ready", device.Name, device.State)
	}
	if _, err := d.runner.LookPath("adb"); err != nil {
		return fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", device.Serial, "shell", "pm", "uninstall", pkg)
	output := commandOutput(stdout, stderr)
	if err != nil {
		if output != "" {
			return fmt.Errorf("pm uninstall: %s", output)
		}
		return fmt.Errorf("pm uninstall: %w", err)
	}
	if strings.HasPrefix(strings.TrimSpace(output), "Success") {
		return nil
	}
	if output == "" {
		output = "no output"
	}
	return fmt.Errorf("pm uninstall %s: %s", pkg, output)
}

// Reset clears pkg data and revokes its granted runtime permissions on device.
func (d *Driver) Reset(ctx context.Context, device mobile.Device, pkg string) (mobile.ResetReport, error) {
	var report mobile.ResetReport
	if device.State != "device" {
		return report, fmt.Errorf("device %s is %q; wait for it to become ready", device.Name, device.State)
	}
	if _, err := d.runner.LookPath("adb"); err != nil {
		return report, fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", device.Serial, "shell", "pm", "clear", pkg)
	if err != nil {
		return report, commandError("pm clear", stdout, stderr, err)
	}
	output := strings.TrimSpace(commandOutput(stdout, stderr))
	if !strings.HasPrefix(output, "Success") {
		if output == "" {
			output = "no output"
		}
		return report, fmt.Errorf("pm clear %s: %s", pkg, output)
	}
	report.DataCleared = true

	permissions, err := d.runtimePermissions(ctx, device.Serial, pkg)
	if err != nil {
		return report, err
	}
	for _, permission := range permissions {
		stdout, stderr, revokeErr := d.runner.Run(ctx, "adb", "-s", device.Serial, "shell", "pm", "revoke", pkg, permission)
		revokeOutput := strings.TrimSpace(commandOutput(stdout, stderr))
		if revokeErr != nil {
			report.Warnings = append(report.Warnings, fmt.Errorf("revoke %s: %s", permission, errorDetail(stdout, stderr, revokeErr)))
			continue
		}
		lower := strings.ToLower(revokeOutput)
		if strings.Contains(lower, "exception") || strings.Contains(lower, "error") || strings.Contains(lower, "failure") {
			report.Warnings = append(report.Warnings, fmt.Errorf("revoke %s: %s", permission, revokeOutput))
			continue
		}
		report.PermissionsReset++
	}

	if stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", device.Serial, "shell", "cmd", "appops", "reset", pkg); err != nil {
		report.Warnings = append(report.Warnings, fmt.Errorf("reset app ops: %s", errorDetail(stdout, stderr, err)))
	}

	return report, nil
}

// Log streams pkg logs from device, waiting for the process to start and
// reattaching when it restarts.
func (d *Driver) Log(ctx context.Context, device mobile.Device, pkg string, stdout, stderr io.Writer) error {
	if device.State != "device" {
		return fmt.Errorf("device %s is %q; wait for it to become ready", device.Name, device.State)
	}
	if _, err := d.runner.LookPath("adb"); err != nil {
		return fmt.Errorf("adb not found in PATH: install Android platform-tools")
	}

	fmt.Fprintf(stderr, "Waiting for %s to start...\n", pkg)
	for {
		pid, err := d.waitForPID(ctx, device.Serial, pkg)
		if err != nil {
			if ctx.Err() != nil {
				fmt.Fprintln(stderr, "Stopped.")
				return nil
			}
			return err
		}

		fmt.Fprintf(stderr, "Attached to %s (PID: %s)\n", pkg, pid)

		streamCtx, cancel := context.WithCancel(ctx)
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			d.watchPID(streamCtx, device.Serial, pkg, pid, cancel)
		}()

		streamErr := d.runner.RunStream(streamCtx, "adb", []string{
			"-s", device.Serial, "logcat", "--pid=" + pid, "*:V",
		}, stdout, stderr)
		watcherCanceled := ctx.Err() == nil && streamCtx.Err() != nil
		cancel()
		<-watchDone

		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "Stopped.")
			return nil
		}

		fmt.Fprintf(stderr, "Process %s ended. Waiting for %s to restart...\n", pid, pkg)
		if streamErr != nil && !watcherCanceled {
			fmt.Fprintf(stderr, "mobi: warning: logcat: %v\n", streamErr)
			if err := waitForRetry(ctx, d.pollInterval); err != nil {
				fmt.Fprintln(stderr, "Stopped.")
				return nil
			}
		}
	}
}

func (d *Driver) waitForPID(ctx context.Context, serial, pkg string) (string, error) {
	for {
		pid, err := d.lookupPID(ctx, serial, pkg)
		if err != nil {
			return "", err
		}
		if pid != "" {
			return pid, nil
		}
		if err := waitForRetry(ctx, d.pollInterval); err != nil {
			return "", err
		}
	}
}

func (d *Driver) lookupPID(ctx context.Context, serial, pkg string) (string, error) {
	stdout, _, _ := d.runner.Run(ctx, "adb", "-s", serial, "shell", "pidof", "-s", pkg)
	if pid := parsePidof(stdout); pid != "" {
		return pid, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	// pidof is unavailable on some older devices; ps is the fallback.
	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", serial, "shell", "ps", "-A")
	if err != nil {
		return "", commandError("ps -A", stdout, stderr, err)
	}
	return parsePSPid(stdout, pkg), nil
}

func (d *Driver) watchPID(ctx context.Context, serial, pkg, pid string, cancel context.CancelFunc) {
	ticker := time.NewTicker(d.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := d.lookupPID(ctx, serial, pkg)
			if err != nil {
				continue
			}
			if current != pid {
				cancel()
				return
			}
		}
	}
}

func parsePidof(output []byte) string {
	fields := strings.Fields(string(output))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func parsePSPid(output []byte, pkg string) string {
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[len(fields)-1] == pkg {
			return fields[1]
		}
	}
	return ""
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (d *Driver) runtimePermissions(ctx context.Context, serial, pkg string) ([]string, error) {
	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", serial, "shell", "dumpsys", "package", pkg)
	if err != nil {
		return nil, commandError("dumpsys package", stdout, stderr, err)
	}
	return parseRuntimePermissions(stdout), nil
}

func parseRuntimePermissions(output []byte) []string {
	lines := strings.Split(string(output), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "runtime permissions:" {
			continue
		}

		sectionIndent := indentation(line)
		var permissions []string
		for _, inner := range lines[i+1:] {
			if strings.TrimSpace(inner) == "" {
				continue
			}
			if indentation(inner) <= sectionIndent {
				break
			}

			trimmed := strings.TrimSpace(inner)
			if !strings.Contains(trimmed, "granted=true") {
				continue
			}
			name, _, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			if name = strings.TrimSpace(name); name != "" {
				permissions = append(permissions, name)
			}
		}
		return permissions
	}
	return nil
}

func indentation(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

func errorDetail(stdout, stderr []byte, err error) string {
	if output := commandOutput(stdout, stderr); output != "" {
		return output
	}
	return err.Error()
}

func (d *Driver) resolveActivity(ctx context.Context, serial, pkg string) (string, error) {
	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", serial, "shell",
		"cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN",
		"-c", "android.intent.category.LAUNCHER",
		pkg,
	)
	if err != nil {
		return "", commandError("resolve activity", stdout, stderr, err)
	}

	lines := strings.Split(string(stdout), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" && strings.Contains(line, "/") && !strings.ContainsAny(line, " \t") {
			return line, nil
		}
	}

	return "", fmt.Errorf("resolve activity: no launcher activity found for %s", pkg)
}

func (d *Driver) startActivity(ctx context.Context, serial, component string) error {
	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", serial, "shell", "am", "start", "-n", component)
	if err != nil {
		return commandError("am start", stdout, stderr, err)
	}
	if output := commandOutput(stdout, stderr); launchFailed(output) {
		return fmt.Errorf("am start: %s", output)
	}
	return nil
}

func (d *Driver) launchWithMonkey(ctx context.Context, serial, pkg string) error {
	stdout, stderr, err := d.runner.Run(ctx, "adb", "-s", serial, "shell",
		"monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1",
	)
	if err != nil {
		return commandError("monkey launch", stdout, stderr, err)
	}

	output := commandOutput(stdout, stderr)
	lower := strings.ToLower(output)
	if strings.Contains(lower, "aborted") || strings.Contains(lower, "no activities found") || strings.Contains(lower, "error") {
		return fmt.Errorf("monkey launch: %s", output)
	}
	return nil
}

func commandError(action string, stdout, stderr []byte, err error) error {
	if output := commandOutput(stdout, stderr); output != "" {
		return fmt.Errorf("%s: %s", action, output)
	}
	return fmt.Errorf("%s: %w", action, err)
}

func commandOutput(stdout, stderr []byte) string {
	var parts []string
	if out := strings.TrimSpace(string(stdout)); out != "" {
		parts = append(parts, out)
	}
	if out := strings.TrimSpace(string(stderr)); out != "" {
		parts = append(parts, out)
	}
	return strings.Join(parts, "\n")
}

func launchFailed(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "error") ||
		strings.Contains(lower, "does not exist") ||
		strings.Contains(lower, "no activities")
}
