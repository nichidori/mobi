package android

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	lookPathErr error
	stdout      []byte
	stderr      []byte
	runErr      error

	gotName string
	gotArgs []string
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.lookPathErr != nil {
		return "", f.lookPathErr
	}
	return "/usr/bin/" + name, nil
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	f.gotName = name
	f.gotArgs = append([]string(nil), args...)
	return f.stdout, f.stderr, f.runErr
}

func TestListMissingADB(t *testing.T) {
	driver := New(&fakeRunner{lookPathErr: errors.New("not found")})

	_, err := driver.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "adb not found") {
		t.Fatalf("List() error = %v, want adb not found", err)
	}
}

func TestListRunsADBDevices(t *testing.T) {
	runner := &fakeRunner{
		stdout: []byte("List of devices attached\nemulator-5554\tdevice model:Pixel_7\n"),
	}

	devices, err := New(runner).List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if runner.gotName != "adb" {
		t.Errorf("command = %q, want adb", runner.gotName)
	}
	if want := []string{"devices", "-l"}; !reflect.DeepEqual(runner.gotArgs, want) {
		t.Errorf("args = %v, want %v", runner.gotArgs, want)
	}
	if len(devices) != 1 || devices[0].Name != "Pixel 7" {
		t.Fatalf("devices = %+v, want one Pixel 7", devices)
	}
}

func TestListCommandErrorIncludesStderr(t *testing.T) {
	runner := &fakeRunner{
		runErr: errors.New("exit status 1"),
		stderr: []byte("adb server is out of date\n"),
	}

	_, err := New(runner).List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "adb server is out of date") {
		t.Fatalf("List() error = %v, want stderr message", err)
	}
}
