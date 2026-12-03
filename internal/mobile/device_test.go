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

func TestDisplayKind(t *testing.T) {
	tests := []struct {
		name string
		kind DeviceKind
		want string
	}{
		{name: "real device", kind: KindDevice, want: "device"},
		{name: "android emulator", kind: KindEmulator, want: "emulator"},
		{name: "ios simulator", kind: KindSimulator, want: "simulator"},
		{name: "unknown defaults to device", kind: KindUnknown, want: "device"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (Device{Kind: tt.kind}).DisplayKind(); got != tt.want {
				t.Fatalf("DisplayKind() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDisplayStateUnifiedAcrossPlatforms(t *testing.T) {
	tests := []struct {
		name     string
		platform Platform
		state    string
		want     string
	}{
		{name: "android ready", platform: PlatformAndroid, state: "device", want: "running"},
		{name: "android running emulator", platform: PlatformAndroid, state: "device", want: "running"},
		{name: "ios booted", platform: PlatformIOS, state: "Booted", want: "running"},
		{name: "ios shutdown", platform: PlatformIOS, state: "Shutdown", want: "stopped"},
		{name: "android offline", platform: PlatformAndroid, state: "offline", want: "offline"},
		{name: "android unauthorized", platform: PlatformAndroid, state: "unauthorized", want: "unauthorized"},
		{name: "ios shutdown alias", platform: PlatformIOS, state: "stopped", want: "stopped"},
		{name: "unknown android", platform: PlatformAndroid, state: "mystery", want: "unknown"},
		{name: "unknown ios", platform: PlatformIOS, state: "mystery", want: "unknown"},
		{name: "empty", platform: PlatformAndroid, state: "", want: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			device := Device{Platform: tt.platform, State: tt.state}
			if got := device.DisplayState(); got != tt.want {
				t.Fatalf("DisplayState() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDisplayStateDoesNotChangeRawStateOrUsable(t *testing.T) {
	android := Device{Platform: PlatformAndroid, State: "device"}
	if got := android.DisplayState(); got != "running" {
		t.Fatalf("DisplayState() = %q, want running", got)
	}
	if android.State != "device" {
		t.Fatalf("State = %q, want raw device preserved", android.State)
	}
	if !android.Usable() {
		t.Fatal("Usable() = false, want raw Android device readiness preserved")
	}

	ios := Device{Platform: PlatformIOS, State: "Booted"}
	if got := ios.DisplayState(); got != "running" {
		t.Fatalf("DisplayState() = %q, want running", got)
	}
	if ios.State != "Booted" {
		t.Fatalf("State = %q, want raw Booted preserved", ios.State)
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
