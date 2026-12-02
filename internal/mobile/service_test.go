package mobile

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/nichidori/mobi/internal/config"
)

type fakeDriver struct {
	platform Platform
	devices  []Device
	err      error
}

func (f fakeDriver) Platform() Platform {
	return f.platform
}

func (f fakeDriver) List(context.Context) ([]Device, error) {
	return f.devices, f.err
}

func TestListDevicesSortsAndCollectsWarnings(t *testing.T) {
	service := NewService(
		config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		fakeDriver{
			platform: PlatformIOS,
			devices: []Device{
				{ID: "ios1", Name: "iPhone 15", Platform: PlatformIOS, State: "Booted"},
			},
		},
		fakeDriver{
			platform: PlatformAndroid,
			devices: []Device{
				{ID: "and2", Name: "Pixel 8", Platform: PlatformAndroid, State: "device"},
				{ID: "and1", Name: "Pixel 7", Platform: PlatformAndroid, State: "device"},
			},
		},
		fakeDriver{
			platform: Platform("broken"),
			err:      errors.New("boom"),
		},
	)

	result := service.ListDevices(context.Background())

	if result.Ready != 2 {
		t.Fatalf("Ready = %d, want 2", result.Ready)
	}
	if len(result.Warnings) != 1 {
		t.Fatalf("Warnings = %d, want 1", len(result.Warnings))
	}
	if got := result.Devices[0].Name; got != "Pixel 7" {
		t.Fatalf("first device = %q, want Pixel 7", got)
	}
	if got := result.Devices[1].Name; got != "Pixel 8" {
		t.Fatalf("second device = %q, want Pixel 8", got)
	}
	if got := result.Devices[2].Platform; got != PlatformIOS {
		t.Fatalf("third device platform = %q, want ios", got)
	}
}

func TestSelectedIDFromConfig(t *testing.T) {
	t.Setenv("MOBI_DEVICE", "")

	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{DeviceID: "abc123"}); err != nil {
		t.Fatal(err)
	}

	got, err := NewService(store).SelectedID()
	if err != nil {
		t.Fatalf("SelectedID() error = %v", err)
	}
	if got != "abc123" {
		t.Fatalf("SelectedID() = %q, want abc123", got)
	}
}

func TestSelectedIDEnvOverride(t *testing.T) {
	t.Setenv("MOBI_DEVICE", " env-id ")

	got, err := NewService(config.NewStore(filepath.Join(t.TempDir(), "config.json"))).SelectedID()
	if err != nil {
		t.Fatalf("SelectedID() error = %v", err)
	}
	if got != "env-id" {
		t.Fatalf("SelectedID() = %q, want env-id", got)
	}
}
