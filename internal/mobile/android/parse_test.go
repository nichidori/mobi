package android

import (
	"testing"

	"github.com/nichidori/mobi/internal/mobile"
)

func TestParseDevices(t *testing.T) {
	output := `List of devices attached
emulator-5554          device product:sdk_gphone64_arm64 model:sdk_gphone64_arm64 device:emu64a transport_id:1
R58M123ABC             unauthorized usb:1-1 transport_id:2
192.168.1.20:5555      offline transport_id:3
`

	devices := parseDevices([]byte(output))
	if len(devices) != 3 {
		t.Fatalf("len(devices) = %d, want 3", len(devices))
	}

	if got := devices[0].Name; got != "sdk gphone64 arm64" {
		t.Errorf("devices[0].Name = %q, want model with spaces", got)
	}
	if got := devices[0].State; got != "device" {
		t.Errorf("devices[0].State = %q, want device", got)
	}
	if got := devices[1].Name; got != "R58M123ABC" {
		t.Errorf("devices[1].Name = %q, want serial fallback", got)
	}
	if got := devices[1].State; got != "unauthorized" {
		t.Errorf("devices[1].State = %q, want unauthorized", got)
	}
	if got := devices[2].State; got != "offline" {
		t.Errorf("devices[2].State = %q, want offline", got)
	}
}

func TestAndroidKindDetection(t *testing.T) {
	if got := androidKind("emulator-5554"); got != mobile.KindEmulator {
		t.Fatalf("androidKind(emulator) = %q, want emulator", got)
	}
	if got := androidKind("R58M123ABC"); got != mobile.KindDevice {
		t.Fatalf("androidKind(physical) = %q, want device", got)
	}
}

func TestParseDevicesEmpty(t *testing.T) {
	if devices := parseDevices([]byte("List of devices attached\n")); len(devices) != 0 {
		t.Fatalf("len(devices) = %d, want 0", len(devices))
	}
}

func TestParseRuntimePermissions(t *testing.T) {
	output := `Packages:
  Package [com.example] (abc):
    requested permissions:
      android.permission.CAMERA
    install permissions:
      android.permission.INTERNET: granted=true
    runtime permissions:
      android.permission.CAMERA: granted=true, flags=[ USER_SET ]
      android.permission.POST_NOTIFICATIONS: granted=false, flags=[]
    user 0:
      android.permission.CAMERA: granted=true
`

	got := parseRuntimePermissions([]byte(output))
	want := []string{"android.permission.CAMERA"}
	if len(got) != len(want) {
		t.Fatalf("permissions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("permissions = %v, want %v", got, want)
		}
	}
}

func TestParseRuntimePermissionsMissingSection(t *testing.T) {
	if got := parseRuntimePermissions([]byte("Packages:\n  Package [com.example] ():\n")); len(got) != 0 {
		t.Fatalf("permissions = %v, want none", got)
	}
}
