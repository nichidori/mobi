// Package ios discovers iOS simulators through xcrun simctl.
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

// List returns available iOS simulators. Non-iOS runtimes are ignored.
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

	return parseDevices(stdout)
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
			devices = append(devices, mobile.NewDevice(mobile.PlatformIOS, sim.UDID, sim.Name, sim.State))
		}
	}

	return devices, nil
}

func isIOSRuntime(runtime string) bool {
	return strings.Contains(runtime, ".iOS-") || strings.HasSuffix(runtime, ".iOS")
}

// Launch starts bundleID on a booted simulator.
func (d *Driver) Launch(ctx context.Context, device mobile.Device, bundleID string) error {
	if device.State != "Booted" {
		return fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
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

// Log streams bundleID logs from a booted simulator using unified logging.
func (d *Driver) Log(ctx context.Context, device mobile.Device, bundleID string, stdout, stderr io.Writer) error {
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

// Uninstall removes bundleID from a simulator, booted or not.
func (d *Driver) Uninstall(ctx context.Context, device mobile.Device, bundleID string) error {
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "uninstall", device.Serial, bundleID)
	if err != nil {
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return fmt.Errorf("simctl uninstall: %s", msg)
		}
		return fmt.Errorf("simctl uninstall: %w", err)
	}
	return nil
}

// Reset clears bundleID data and privacy permissions on a booted simulator.
func (d *Driver) Reset(ctx context.Context, device mobile.Device, bundleID string) (mobile.ResetReport, error) {
	var report mobile.ResetReport
	if device.State != "Booted" {
		return report, fmt.Errorf("device %s is %q; run \"xcrun simctl boot %s\" first", device.Name, device.State, device.Serial)
	}
	if _, err := d.runner.LookPath("xcrun"); err != nil {
		return report, fmt.Errorf("xcrun not found in PATH: iOS support requires macOS with Xcode")
	}

	// Best effort: the app may not be running.
	_, _, _ = d.runner.Run(ctx, "xcrun", "simctl", "terminate", device.Serial, bundleID)

	_, stderr, err := d.runner.Run(ctx, "xcrun", "simctl", "privacy", device.Serial, "reset", "all", bundleID)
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
		if err := os.RemoveAll(filepath.Join(resolved, entry.Name())); err != nil {
			return fmt.Errorf("clear data: remove %s: %w", entry.Name(), err)
		}
	}
	return nil
}
