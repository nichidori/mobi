// Package mobile defines devices and the platform drivers that control them.
package mobile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/nichidori/mobi/internal/config"
)

// Platform identifies a device platform.
type Platform string

const (
	PlatformAndroid Platform = "android"
	PlatformIOS     Platform = "ios"
)

// DeviceKind identifies whether a device is real hardware, an emulator, or a
// simulator. It is independent of Platform and State.
type DeviceKind string

const (
	KindUnknown   DeviceKind = ""
	KindDevice    DeviceKind = "device"
	KindEmulator  DeviceKind = "emulator"
	KindSimulator DeviceKind = "simulator"
)

// Device is a connected mobile device or simulator.
type Device struct {
	ID       string
	Name     string
	Platform Platform
	Kind     DeviceKind
	Serial   string
	State    string

	// StartTarget is the stable key used to start a stopped emulator or
	// simulator. Serial is the current command target and may be empty while
	// stopped. IDSerial is the stable serial passed to NewID.
	StartTarget string
	IDSerial    string
}

// NewID returns a stable, short ID for a platform device serial.
func NewID(platform Platform, serial string) string {
	sum := sha256.Sum256([]byte(string(platform) + "\x00" + serial))
	return hex.EncodeToString(sum[:2])
}

// NewDevice builds a Device and falls back to the serial when no name exists.
func NewDevice(platform Platform, serial, name, state string) Device {
	if name == "" {
		name = serial
	}
	return Device{
		ID:          NewID(platform, serial),
		Name:        name,
		Platform:    platform,
		Serial:      serial,
		State:       state,
		StartTarget: serial,
		IDSerial:    serial,
	}
}

// DisplayKind returns the TYPE label for devices output.
func (d Device) DisplayKind() string {
	if d.Kind == KindUnknown {
		return string(KindDevice)
	}
	return string(d.Kind)
}

// DisplayState returns a platform-independent STATE label for devices output.
// It does not change the raw State used for readiness checks.
func (d Device) DisplayState() string {
	state := strings.ToLower(strings.TrimSpace(d.State))

	switch state {
	case "device", "booted", "running", "available", "connected":
		return "running"
	case "shutdown", "stopped", "not running":
		return "stopped"
	case "offline":
		return "offline"
	case "unauthorized":
		return "unauthorized"
	default:
		return "unknown"
	}
}

// Usable reports whether the device can run commands right now. Android
// devices must be authorized and online; iOS simulators may be booted later; physical iOS devices must be ready.
func (d Device) Usable() bool {
	switch d.Platform {
	case PlatformAndroid:
		return d.State == "device"
	case PlatformIOS:
		if d.Kind == KindDevice {
			return d.DisplayState() == "running"
		}
		return true
	default:
		return false
	}
}

// Driver discovers and controls devices for a platform.
type Driver interface {
	Platform() Platform
	List(ctx context.Context) ([]Device, error)
	Start(ctx context.Context, device Device) error
	Stop(ctx context.Context, device Device) error
	Launch(ctx context.Context, device Device, pkg string) error
	Uninstall(ctx context.Context, device Device, pkg string) error
	Reset(ctx context.Context, device Device, pkg string) (ResetReport, error)
	Log(ctx context.Context, device Device, pkg string, stdout, stderr io.Writer) error
}

// ResetReport describes what a reset operation changed.
type ResetReport struct {
	DataCleared      bool
	PermissionsReset int // -1 means all permissions were reset
	Warnings         []error
}

// ListResult contains the merged device list and per-platform failures.
type ListResult struct {
	Devices  []Device
	Warnings []error
	// Ready is the number of drivers that completed successfully.
	Ready int
}

// Service aggregates platform drivers.
type Service struct {
	config  *config.Store
	drivers []Driver
}

// NewService returns a Service backed by cfg and the given drivers.
func NewService(cfg *config.Store, drivers ...Driver) *Service {
	return &Service{config: cfg, drivers: drivers}
}

// ListDevices lists devices from every driver, collecting warnings instead of
// failing the whole listing when one platform is unavailable.
func (s *Service) ListDevices(ctx context.Context) ListResult {
	var result ListResult

	for _, driver := range s.drivers {
		devices, err := driver.List(ctx)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Errorf("%s: %w", driver.Platform(), err))
			continue
		}
		result.Ready++
		result.Devices = append(result.Devices, devices...)
	}

	sort.SliceStable(result.Devices, func(i, j int) bool {
		a, b := result.Devices[i], result.Devices[j]
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		aState, bState := a.DisplayState(), b.DisplayState()
		if aState != bState {
			return aState < bState
		}
		return a.ID < b.ID
	})

	return result
}

// SelectedID returns the selected device ID, preferring MOBI_DEVICE over the
// persisted configuration.
func (s *Service) SelectedID() (string, error) {
	if id := strings.TrimSpace(os.Getenv("MOBI_DEVICE")); id != "" {
		return id, nil
	}
	if s.config == nil {
		return "", nil
	}

	cfg, err := s.config.Load()
	if err != nil {
		return "", err
	}
	return cfg.DeviceID, nil
}

// SelectDevice persists id as the device used by subsequent commands.
func (s *Service) SelectDevice(ctx context.Context, id string) (Device, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Device{}, fmt.Errorf("device ID is empty")
	}

	result := s.ListDevices(ctx)
	for _, device := range result.Devices {
		if device.ID != id {
			continue
		}
		if s.config == nil {
			return Device{}, fmt.Errorf("config store is not configured")
		}
		cfg := config.Config{
			DeviceID: device.ID,
			Name:     device.Name,
			Platform: string(device.Platform),
		}
		if err := s.config.Save(cfg); err != nil {
			return Device{}, fmt.Errorf("save selected device: %w", err)
		}
		return device, nil
	}

	message := fmt.Sprintf("device %q not found", id)
	if warnings := formatWarnings(result.Warnings); warnings != "" {
		message += " (" + warnings + ")"
	}
	return Device{}, fmt.Errorf("%s; run \"mobi device list\" to see available devices", message)
}

// SelectedDevice resolves the selected device against currently connected
// devices.
func (s *Service) SelectedDevice(ctx context.Context) (Device, error) {
	id, err := s.SelectedID()
	if err != nil {
		return Device{}, fmt.Errorf("read selected device: %w", err)
	}
	if id == "" {
		return Device{}, fmt.Errorf("no device selected; run \"mobi device list\" and \"mobi device set <id>\"")
	}

	result := s.ListDevices(ctx)
	for _, device := range result.Devices {
		if device.ID == id {
			return device, nil
		}
	}

	message := fmt.Sprintf("selected device %q is not connected", id)
	if warnings := formatWarnings(result.Warnings); warnings != "" {
		message += " (" + warnings + ")"
	}
	return Device{}, fmt.Errorf("%s; run \"mobi device list\" to see available devices", message)
}

// Start starts a stopped emulator or simulator. It never launches an app.
func (s *Service) Start(ctx context.Context, id string, wait bool, timeout time.Duration) (Device, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		var err error
		id, err = s.SelectedID()
		if err != nil {
			return Device{}, fmt.Errorf("read selected device: %w", err)
		}
		id = strings.TrimSpace(id)
	}
	if id == "" {
		return Device{}, fmt.Errorf("no device selected; run \"mobi device list -a\" and \"mobi device set <id>\" or pass a device ID")
	}
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}

	result := s.ListDevices(ctx)
	device, driver, ok := s.findStartDevice(result.Devices, id)
	if !ok {
		message := fmt.Sprintf("device %q not found", id)
		if warnings := formatWarnings(result.Warnings); warnings != "" {
			message += " (" + warnings + ")"
		}
		return Device{}, fmt.Errorf("%s; run \"mobi device list -a\" to see available devices", message)
	}
	if device.Kind == KindDevice {
		return Device{}, fmt.Errorf("start is not supported on real device %s", device.Name)
	}
	if device.Usable() && device.DisplayState() == "running" {
		return device, nil
	}

	if err := driver.Start(ctx, device); err != nil {
		return Device{}, err
	}
	if !wait {
		return device, nil
	}

	ready, err := s.waitForStarted(ctx, id, device, timeout)
	if err != nil {
		return Device{}, err
	}
	return ready, nil
}

// Stop stops a running emulator or simulator. It never stops real hardware.
func (s *Service) Stop(ctx context.Context, id string, wait bool, timeout time.Duration) (Device, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		var err error
		id, err = s.SelectedID()
		if err != nil {
			return Device{}, fmt.Errorf("read selected device: %w", err)
		}
		id = strings.TrimSpace(id)
	}
	if id == "" {
		return Device{}, fmt.Errorf("no device selected; run \"mobi device list -a\" and \"mobi device set <id>\" or pass a device ID")
	}
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}

	result := s.ListDevices(ctx)
	device, driver, ok := s.findStartDevice(result.Devices, id)
	if !ok {
		message := fmt.Sprintf("device %q not found", id)
		if warnings := formatWarnings(result.Warnings); warnings != "" {
			message += " (" + warnings + ")"
		}
		return Device{}, fmt.Errorf("%s; run \"mobi device list -a\" to see available devices", message)
	}
	if device.Kind == KindDevice {
		return Device{}, fmt.Errorf("stop is not supported on real device %s", device.Name)
	}
	if !deviceRunning(device) {
		return device, nil
	}

	if err := driver.Stop(ctx, device); err != nil {
		return Device{}, err
	}
	if !wait {
		return device, nil
	}

	stopped, err := s.waitForStopped(ctx, id, device, timeout)
	if err != nil {
		return Device{}, err
	}
	return stopped, nil
}

func deviceRunning(device Device) bool {
	return device.Usable() && device.DisplayState() == "running"
}

func (s *Service) waitForStopped(ctx context.Context, id string, original Device, timeout time.Duration) (Device, error) {
	deadline := time.Now().Add(timeout)
	interval := 100 * time.Millisecond
	target := original.ID
	if target == "" {
		target = id
	}

	for {
		result := s.ListDevices(ctx)
		matched := false
		for _, device := range result.Devices {
			if !deviceMatchesStartTarget(device, target) && !deviceMatchesStartTarget(device, id) && !sameDeviceIdentity(device, original) {
				continue
			}
			matched = true
			if !deviceRunning(device) {
				return device, nil
			}
		}
		if !matched {
			return stoppedCopy(original), nil
		}

		if err := ctx.Err(); err != nil {
			return Device{}, err
		}
		if !time.Now().Before(deadline) {
			return Device{}, fmt.Errorf("timed out after %s waiting for %s to stop", timeout, original.Name)
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Device{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func stoppedCopy(device Device) Device {
	device.State = "Shutdown"
	return device
}

func (s *Service) findStartDevice(devices []Device, id string) (Device, Driver, bool) {
	for _, device := range devices {
		if !deviceMatchesStartTarget(device, id) {
			continue
		}
		if driver := s.driverFor(device.Platform); driver != nil {
			return device, driver, true
		}
		return Device{}, nil, false
	}
	return Device{}, nil, false
}

func deviceMatchesStartTarget(device Device, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	for _, value := range []string{device.ID, device.Name, device.Serial, device.StartTarget, device.IDSerial} {
		if value != "" && strings.EqualFold(value, id) {
			return true
		}
	}
	// Accept AVD names with or without the synthetic avd: prefix.
	if device.Kind == KindEmulator {
		trimmed := strings.TrimPrefix(id, "avd:")
		return strings.EqualFold(strings.TrimPrefix(device.StartTarget, "avd:"), trimmed) ||
			strings.EqualFold(strings.TrimPrefix(device.IDSerial, "avd:"), trimmed)
	}
	return false
}

func (s *Service) waitForStarted(ctx context.Context, id string, original Device, timeout time.Duration) (Device, error) {
	deadline := time.Now().Add(timeout)
	interval := 100 * time.Millisecond
	target := original.ID
	if target == "" {
		target = id
	}

	for {
		result := s.ListDevices(ctx)
		for _, device := range result.Devices {
			if !deviceMatchesStartTarget(device, target) && !deviceMatchesStartTarget(device, id) && !sameDeviceIdentity(device, original) {
				continue
			}
			if device.Usable() && device.DisplayState() == "running" {
				return device, nil
			}
		}

		if err := ctx.Err(); err != nil {
			return Device{}, err
		}
		if !time.Now().Before(deadline) {
			return Device{}, fmt.Errorf("timed out after %s waiting for %s to start", timeout, original.Name)
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Device{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func sameDeviceIdentity(a, b Device) bool {
	if a.Platform != b.Platform || a.Kind != b.Kind {
		return false
	}
	for _, left := range []string{a.ID, a.Serial, a.StartTarget, a.IDSerial} {
		if left == "" {
			continue
		}
		for _, right := range []string{b.ID, b.Serial, b.StartTarget, b.IDSerial} {
			if right != "" && left == right {
				return true
			}
		}
	}
	return a.Name == b.Name
}

// Launch starts pkg on the selected device and returns the device it used.
func (s *Service) Launch(ctx context.Context, pkg string) (Device, error) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return Device{}, fmt.Errorf("package name is empty")
	}

	device, driver, err := s.selectedDriver(ctx)
	if err != nil {
		return Device{}, err
	}
	if err := driver.Launch(ctx, device, pkg); err != nil {
		return Device{}, err
	}
	return device, nil
}

// Uninstall removes pkg from the selected device and returns the device it
// used.
func (s *Service) Uninstall(ctx context.Context, pkg string) (Device, error) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return Device{}, fmt.Errorf("package name is empty")
	}

	device, driver, err := s.selectedDriver(ctx)
	if err != nil {
		return Device{}, err
	}
	if err := driver.Uninstall(ctx, device, pkg); err != nil {
		return Device{}, err
	}
	return device, nil
}

// Reset clears pkg data and permissions on the selected device.
func (s *Service) Reset(ctx context.Context, pkg string) (Device, ResetReport, error) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return Device{}, ResetReport{}, fmt.Errorf("package name is empty")
	}

	device, driver, err := s.selectedDriver(ctx)
	if err != nil {
		return Device{}, ResetReport{}, err
	}
	report, err := driver.Reset(ctx, device, pkg)
	return device, report, err
}

// Log streams pkg logs from the selected device until ctx is canceled.
func (s *Service) Log(ctx context.Context, pkg string, stdout, stderr io.Writer) (Device, error) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return Device{}, fmt.Errorf("package name is empty")
	}

	device, driver, err := s.selectedDriver(ctx)
	if err != nil {
		return Device{}, err
	}
	if err := driver.Log(ctx, device, pkg, stdout, stderr); err != nil {
		return device, err
	}
	return device, nil
}

func (s *Service) selectedDriver(ctx context.Context) (Device, Driver, error) {
	device, err := s.SelectedDevice(ctx)
	if err != nil {
		return Device{}, nil, err
	}
	if !device.Usable() {
		return Device{}, nil, fmt.Errorf("device %s is %q; it will not accept commands until it is ready", device.Name, device.State)
	}

	driver := s.driverFor(device.Platform)
	if driver == nil {
		return Device{}, nil, fmt.Errorf("no driver available for platform %q", device.Platform)
	}
	return device, driver, nil
}

func (s *Service) driverFor(platform Platform) Driver {
	for _, driver := range s.drivers {
		if driver.Platform() == platform {
			return driver
		}
	}
	return nil
}

func formatWarnings(warnings []error) string {
	if len(warnings) == 0 {
		return ""
	}
	reasons := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		reasons = append(reasons, warning.Error())
	}
	return strings.Join(reasons, "; ")
}
