package mobile

import (
	"strings"
	"testing"
)

func TestNewID(t *testing.T) {
	id := NewID(PlatformAndroid, "emulator-5554")
	if len(id) != 4 {
		t.Fatalf("len(NewID()) = %d, want 4", len(id))
	}
	for _, char := range id {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz234567", char) {
			t.Fatalf("NewID() = %q, contains invalid character %q", id, char)
		}
	}
	if got := NewID(PlatformAndroid, "emulator-5554"); got != id {
		t.Fatalf("NewID() = %q on second call, want %q", got, id)
	}
	if got := NewID(PlatformIOS, "emulator-5554"); got == id {
		t.Fatalf("NewID() for ios = %q, want it to differ from android", got)
	}
}

func TestNewDeviceNameFallback(t *testing.T) {
	device := NewDevice(PlatformAndroid, "emulator-5554", "", "device")

	if device.Name != "emulator-5554" {
		t.Fatalf("Name = %q, want serial fallback", device.Name)
	}
	if device.Serial != "emulator-5554" {
		t.Fatalf("Serial = %q, want emulator-5554", device.Serial)
	}
	if device.ID != NewID(PlatformAndroid, "emulator-5554") {
		t.Fatalf("ID = %q, want generated ID", device.ID)
	}
}
