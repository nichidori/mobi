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
