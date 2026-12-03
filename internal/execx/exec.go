// Package execx provides a small, testable wrapper around os/exec.
package execx

import (
	"bytes"
	"context"
	"io"
	"os/exec"
)

// Runner executes external commands and looks up executables.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)
	RunStream(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error
	StartDetached(name string, args []string, stdout, stderr io.Writer) error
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

// RunStream executes name with args, connecting its output to stdout and
// stderr as it is produced.
func (OS) RunStream(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// StartDetached starts name and returns without waiting for it to exit.
func (OS) StartDetached(name string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Start()
}

// LookPath searches for an executable in PATH.
func (OS) LookPath(name string) (string, error) {
	return exec.LookPath(name)
}
