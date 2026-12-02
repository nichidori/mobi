// Package execx provides a small, testable wrapper around os/exec.
package execx

import (
	"bytes"
	"context"
	"os/exec"
)

// Runner executes external commands and looks up executables.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)
	LookPath(name string) (string, error)
}

// OS runs commands using os/exec.
type OS struct{}

// Run executes name with args and returns its stdout and stderr.
func (OS) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// LookPath searches for an executable in PATH.
func (OS) LookPath(name string) (string, error) {
	return exec.LookPath(name)
}
