// Package mobile defines devices and the platform drivers that control them.
package mobile

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/nichidori/mobi/internal/config"
)

// Platform identifies a device platform.
type Platform string

const (
	PlatformAndroid Platform = "android"
	PlatformIOS     Platform = "ios"
)

// Device is a connected mobile device or simulator.
type Device struct {
	ID       string
	Name     string
	Platform Platform
	Serial   string
	State    string
}

// NewID returns a stable, short ID for a platform device serial.
func NewID(platform Platform, serial string) string {
	sum := sha256.Sum256([]byte(string(platform) + "\x00" + serial))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:5]))
}

// NewDevice builds a Device and falls back to the serial when no name exists.
func NewDevice(platform Platform, serial, name, state string) Device {
	if name == "" {
		name = serial
	}
	return Device{
		ID:       NewID(platform, serial),
		Name:     name,
		Platform: platform,
		Serial:   serial,
		State:    state,
	}
}

// Usable reports whether the device can run commands right now. Android
// devices must be authorized and online; iOS simulators may be booted later.
func (d Device) Usable() bool {
	switch d.Platform {
	case PlatformAndroid:
		return d.State == "device"
	case PlatformIOS:
		return true
	default:
		return false
	}
}

// Driver discovers devices for a platform.
type Driver interface {
	Platform() Platform
	List(ctx context.Context) ([]Device, error)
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
	if len(result.Warnings) > 0 {
		reasons := make([]string, 0, len(result.Warnings))
		for _, warning := range result.Warnings {
			reasons = append(reasons, warning.Error())
		}
		message += " (" + strings.Join(reasons, "; ") + ")"
	}
	return Device{}, fmt.Errorf("%s; run \"mobi devices\" to see available devices", message)
}
