// Package ios discovers iOS simulators through xcrun simctl.
package ios

import (
	"context"
	"encoding/json"
	"fmt"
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
