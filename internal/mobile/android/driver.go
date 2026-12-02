// Package android discovers Android devices through adb.
package android

import (
	"context"
	"fmt"
	"strings"

	"github.com/nichidori/mobi/internal/execx"
	"github.com/nichidori/mobi/internal/mobile"
)

// Driver discovers Android devices with adb.
type Driver struct {
	runner execx.Runner
}

// New returns an Android driver that runs commands through runner.
func New(runner execx.Runner) *Driver {
	return &Driver{runner: runner}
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

	return parseDevices(stdout), nil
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
		devices = append(devices, mobile.NewDevice(mobile.PlatformAndroid, serial, name, state))
	}

	return devices
}
