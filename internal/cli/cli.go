// Package cli implements the mobi command line interface.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/nichidori/mobi/internal/config"
	"github.com/nichidori/mobi/internal/execx"
	"github.com/nichidori/mobi/internal/mobile"
	"github.com/nichidori/mobi/internal/mobile/android"
	"github.com/nichidori/mobi/internal/mobile/ios"
	"github.com/nichidori/mobi/internal/version"
)

const usage = `mobi is a command line tool for controlling mobile devices.

Usage:
  mobi <command> [flags]

Commands:
  devices     List connected devices
  launch      Launch an app by package name
  set         Select a device for subsequent commands
  uninstall   Uninstall an app by package name
  version     Print version information
  help        Print this help text

Flags:
  -h, -help   Print this help text
`

const devicesUsage = `Usage:
  mobi devices

List connected Android devices and iOS simulators. The selected device is
marked with *.
`

const setUsage = `Usage:
  mobi set device <deviceId>

Set the device used by subsequent commands.
`

const launchUsage = `Usage:
  mobi launch <packageName>

Launch an app on the selected device. On Android this is a package name; on
iOS Simulator it is a bundle identifier.
`

const uninstallUsage = `Usage:
  mobi uninstall <packageName>

Uninstall an app from the selected device. On Android this is a package name;
on iOS Simulator it is a bundle identifier.
`

type controller interface {
	ListDevices(ctx context.Context) mobile.ListResult
	SelectedID() (string, error)
	SelectDevice(ctx context.Context, id string) (mobile.Device, error)
	Launch(ctx context.Context, pkg string) (mobile.Device, error)
	Uninstall(ctx context.Context, pkg string) (mobile.Device, error)
}

// Run executes the CLI with args (excluding the program name) and returns an
// exit code.
func Run(ctx context.Context, args []string) int {
	path, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "mobi: %v\n", err)
		return 1
	}

	runner := execx.OS{}
	service := mobile.NewService(
		config.NewStore(path),
		android.New(runner),
		ios.New(runner),
	)

	return run(ctx, args, os.Stdout, os.Stderr, service)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}

	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintf(stdout, "mobi %s (commit %s, built %s)\n", version.Version, version.Commit, version.Date)
		return 0
	case "devices":
		return cmdDevices(ctx, args[1:], stdout, stderr, ctrl)
	case "launch":
		return cmdLaunch(ctx, args[1:], stdout, stderr, ctrl)
	case "set":
		return cmdSet(ctx, args[1:], stdout, stderr, ctrl)
	case "uninstall":
		return cmdUninstall(ctx, args[1:], stdout, stderr, ctrl)
	default:
		fmt.Fprintf(stderr, "mobi: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}

func cmdDevices(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi devices", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, devicesUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "mobi devices: unexpected argument %q\n\n", flags.Arg(0))
		fmt.Fprint(stderr, devicesUsage)
		return 2
	}

	result := ctrl.ListDevices(ctx)
	for _, warning := range result.Warnings {
		fmt.Fprintf(stderr, "mobi: warning: %v\n", warning)
	}

	selected, err := ctrl.SelectedID()
	if err != nil {
		fmt.Fprintf(stderr, "mobi: warning: read selected device: %v\n", err)
	}

	if len(result.Devices) == 0 {
		if result.Ready == 0 {
			fmt.Fprintln(stderr, "mobi: no supported platform tools found")
			return 1
		}
		fmt.Fprintln(stdout, "No devices found.")
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPLATFORM\tNAME\tSTATE")
	for _, device := range result.Devices {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s", device.ID, device.Platform, device.Name, device.State)
		if device.ID == selected {
			fmt.Fprint(tw, "\t*")
		}
		fmt.Fprintln(tw)
	}
	if err := tw.Flush(); err != nil {
		fmt.Fprintf(stderr, "mobi: write output: %v\n", err)
		return 1
	}

	return 0
}

func cmdLaunch(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi launch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, launchUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		if flags.NArg() == 0 {
			fmt.Fprintln(stderr, "mobi launch: missing package name")
		} else {
			fmt.Fprintf(stderr, "mobi launch: unexpected argument %q\n", flags.Arg(1))
		}
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, launchUsage)
		return 2
	}

	pkg := flags.Arg(0)
	device, err := ctrl.Launch(ctx, pkg)
	if err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Launched %s on %s (%s)\n", pkg, device.Name, device.ID)
	return 0
}

func cmdUninstall(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, uninstallUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		if flags.NArg() == 0 {
			fmt.Fprintln(stderr, "mobi uninstall: missing package name")
		} else {
			fmt.Fprintf(stderr, "mobi uninstall: unexpected argument %q\n", flags.Arg(1))
		}
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, uninstallUsage)
		return 2
	}

	pkg := flags.Arg(0)
	device, err := ctrl.Uninstall(ctx, pkg)
	if err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Uninstalled %s from %s (%s)\n", pkg, device.Name, device.ID)
	return 0
}

func cmdSet(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "mobi set: missing subcommand")
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, setUsage)
		return 2
	}

	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, setUsage)
		return 0
	case "device":
		return cmdSetDevice(ctx, args[1:], stdout, stderr, ctrl)
	default:
		fmt.Fprintf(stderr, "mobi set: unknown subcommand %q\n\n", args[0])
		fmt.Fprint(stderr, setUsage)
		return 2
	}
}

func cmdSetDevice(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi set device", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, setUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		if flags.NArg() == 0 {
			fmt.Fprintln(stderr, "mobi set device: missing device ID")
		} else {
			fmt.Fprintf(stderr, "mobi set device: unexpected argument %q\n", flags.Arg(1))
		}
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, setUsage)
		return 2
	}

	device, err := ctrl.SelectDevice(ctx, flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Selected %s (%s, %s)\n", device.Name, device.ID, device.Platform)
	if !device.Usable() {
		fmt.Fprintf(stderr, "mobi: warning: device is %q; it will not accept commands until it is ready\n", device.State)
	}

	return 0
}
