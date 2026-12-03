// Package cli implements the mobi command line interface.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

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
  log         Stream app logs
  reset       Clear app data and permissions
  set         Select a device for subsequent commands
  start       Start an emulator or simulator
  uninstall   Uninstall an app by package name
  version     Print version information
  help        Print this help text

Flags:
  -h, -help   Print this help text
`

const devicesUsage = `Usage:
  mobi devices [-a]

List connected Android devices, iOS simulators, and physical iOS devices. Only running devices are
listed by default; use -a or --all to include non-running devices. The selected
device is marked with *. TYPE is device, emulator, or simulator. STATE uses
shared labels across platforms: running, stopped, offline, unauthorized, or
unknown. Sort order is platform, name, state, then ID.
`

const startUsage = `Usage:
  mobi start [deviceId] [--wait|--no-wait] [--timeout=2m]

Start an Android emulator or iOS simulator. Does not launch an app. If
deviceId is omitted, the selected device is used. Real hardware is not
startable. Defaults to --wait and --timeout=2m.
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

const logUsage = `Usage:
  mobi log <packageName>

Stream logs from an app on the selected device until interrupted. On Android
this is a package name; on iOS Simulator it is a bundle identifier.
`

const resetUsage = `Usage:
  mobi reset <packageName>

Clear app data and reset permissions on the selected device. On Android this
is a package name; on iOS Simulator it is a bundle identifier.
`

type controller interface {
	ListDevices(ctx context.Context) mobile.ListResult
	SelectedID() (string, error)
	SelectDevice(ctx context.Context, id string) (mobile.Device, error)
	Start(ctx context.Context, id string, wait bool, timeout time.Duration) (mobile.Device, error)
	Launch(ctx context.Context, pkg string) (mobile.Device, error)
	Uninstall(ctx context.Context, pkg string) (mobile.Device, error)
	Reset(ctx context.Context, pkg string) (mobile.Device, mobile.ResetReport, error)
	Log(ctx context.Context, pkg string, stdout, stderr io.Writer) (mobile.Device, error)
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
		fmt.Fprintf(stdout, "mobi %s\n", version.Version)
		return 0
	case "devices":
		return cmdDevices(ctx, args[1:], stdout, stderr, ctrl)
	case "launch":
		return cmdLaunch(ctx, args[1:], stdout, stderr, ctrl)
	case "log":
		return cmdLog(ctx, args[1:], stdout, stderr, ctrl)
	case "reset":
		return cmdReset(ctx, args[1:], stdout, stderr, ctrl)
	case "set":
		return cmdSet(ctx, args[1:], stdout, stderr, ctrl)
	case "start":
		return cmdStart(ctx, args[1:], stdout, stderr, ctrl)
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
	all := flags.Bool("a", false, "list all devices, not just running devices")
	flags.BoolVar(all, "all", false, "list all devices, not just running devices")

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

	devices := result.Devices
	if !*all {
		running := make([]mobile.Device, 0, len(result.Devices))
		for _, device := range result.Devices {
			if device.DisplayState() == "running" {
				running = append(running, device)
			}
		}
		devices = running
	}
	if len(devices) == 0 {
		fmt.Fprintln(stdout, `No running devices found. Use "mobi devices -a" to list all devices.`)
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPLATFORM\tNAME\tTYPE\tSTATE")
	for _, device := range devices {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s", device.ID, device.Platform, device.Name, device.DisplayKind(), device.DisplayState())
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

func cmdStart(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi start", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, startUsage) }

	wait := flags.Bool("wait", true, "wait until the device is running")
	noWait := flags.Bool("no-wait", false, "return after starting without waiting for readiness")
	timeout := flags.Duration("timeout", 2*time.Minute, "maximum time to wait for readiness")

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	var deviceID string
	if flags.NArg() > 0 {
		deviceID = flags.Arg(0)
		if err := flags.Parse(flags.Args()[1:]); err != nil {
			if err == flag.ErrHelp {
				return 0
			}
			return 2
		}
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "mobi start: unexpected argument %q\n\n", flags.Arg(0))
		fmt.Fprint(stderr, startUsage)
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "mobi start: timeout must be greater than zero")
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, startUsage)
		return 2
	}

	device, err := ctrl.Start(ctx, deviceID, *wait && !*noWait, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Started %s (%s)\n", device.Name, device.ID)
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

func cmdLog(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi log", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, logUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		if flags.NArg() == 0 {
			fmt.Fprintln(stderr, "mobi log: missing package name")
		} else {
			fmt.Fprintf(stderr, "mobi log: unexpected argument %q\n", flags.Arg(1))
		}
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, logUsage)
		return 2
	}

	if _, err := ctrl.Log(ctx, flags.Arg(0), stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}
	return 0
}

func cmdReset(ctx context.Context, args []string, stdout, stderr io.Writer, ctrl controller) int {
	flags := flag.NewFlagSet("mobi reset", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, resetUsage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		if flags.NArg() == 0 {
			fmt.Fprintln(stderr, "mobi reset: missing package name")
		} else {
			fmt.Fprintf(stderr, "mobi reset: unexpected argument %q\n", flags.Arg(1))
		}
		fmt.Fprintln(stderr)
		fmt.Fprint(stderr, resetUsage)
		return 2
	}

	pkg := flags.Arg(0)
	device, report, err := ctrl.Reset(ctx, pkg)
	for _, warning := range report.Warnings {
		fmt.Fprintf(stderr, "mobi: warning: %v\n", warning)
	}
	if err != nil {
		fmt.Fprintf(stderr, "mobi: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Reset %s on %s (%s): %s\n", pkg, device.Name, device.ID, resetSummary(report))
	return 0
}

func resetSummary(report mobile.ResetReport) string {
	var parts []string
	if report.DataCleared {
		parts = append(parts, "data cleared")
	}

	switch {
	case report.PermissionsReset < 0:
		parts = append(parts, "permissions reset")
	case report.PermissionsReset == 1:
		parts = append(parts, "1 permission reset")
	case report.PermissionsReset > 1:
		parts = append(parts, fmt.Sprintf("%d permissions reset", report.PermissionsReset))
	default:
		parts = append(parts, "no permissions to reset")
	}

	return strings.Join(parts, ", ")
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
