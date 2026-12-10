# mobi

A command line tool for controlling Android devices, iOS simulators, and
physical iOS devices. It wraps `adb` and `xcrun` behind one interface.

## Commands

```sh
mobi device list              # list running devices and simulators
mobi device list -a           # list all devices, including non-running
mobi device set <deviceId>    # select a device for subsequent commands
mobi device start [deviceId]  # start an Android emulator or iOS simulator
mobi device stop [deviceId]   # stop an Android emulator or iOS simulator
mobi app launch <packageName> # launch an app (Android package or iOS bundle ID)
mobi app log <packageName>    # stream app logs until interrupted
mobi app uninstall <packageName> # uninstall an app
mobi app reset <packageName>  # clear app data and reset permissions
mobi version                  # print version information
```

`mobi device list` marks the selected device with `*` after `STATE`. Set
`MOBI_DEVICE=<device-id>` to override the saved selection. A selected
non-running device is shown even though other non-running devices are hidden.

Aliases: `mobi d` = `mobi device`, `mobi a` = `mobi app`. `mobi d` or
`mobi device` with no subcommand is the same as `mobi device list`.

`mobi device stop [deviceId]` (also `mobi d stop`) shuts down an Android
emulator with `adb -s <serial> emu kill` or an iOS simulator with
`xcrun simctl shutdown <udid>`. It does not stop real hardware, erase/reset a
simulator, uninstall apps, or launch apps. Defaults to `--wait`; use `--no-wait`
or `--timeout=2m`.

`mobi device start [deviceId]` starts only an Android emulator or iOS simulator; it
does not launch an app. If `deviceId` is omitted, the selected device is used.
It resolves generated IDs, names, UDIDs, and Android AVD names; use
`mobi device list -a` to see stopped emulators/simulators. Defaults to `--wait`
with `--timeout=2m`; `--no-wait` returns after the start request. Real hardware
and physical iOS devices are not startable. `mobi app launch` still does not
auto-start a device.

Only running devices are listed by default, plus a selected non-running device.
Use `mobi device list -a` (or `mobi device list --all`) to include all
non-running devices. Devices are sorted by platform, name, state, then ID.

`TYPE` distinguishes real hardware (`device`), Android `emulator`, and iOS
`simulator`. `STATE` uses shared labels on Android and iOS:

- `running`: Android adb state `device` / iOS `Booted`; a running emulator or
  simulator is `running`
- `stopped`: iOS `Shutdown`
- `offline`: connected but not ready, such as Android `offline`
- `unauthorized`: authorization is required, such as Android `unauthorized`
- `unknown`: any other or missing state

The raw platform state is still preserved internally for readiness checks.

`mobi app log` writes app logs to stdout and status messages to stderr. On Android
it follows the app process across restarts. On iOS Simulator it streams unified
logging (`os_log`/`Logger` and `NSLog`), but not Swift `print()`/stdout.

`mobi app reset` on iOS Simulator clears the app's data container, keeps the
fresh-install directory layout, and resets privacy permissions managed by
`simctl`. Keychain items, app group containers, and permissions not managed by
`simctl` (such as camera or Face ID) are not reset.

Physical iOS devices are supported on macOS with Xcode 15+ `xcrun devicectl`
when paired, trusted, unlocked as required, and provisioned. `mobi app launch` and
`mobi app uninstall` work on physical iOS devices. `mobi app reset` and `mobi app log`
return an error on real iOS devices; no external reset/log service is used.

## Build

```sh
make build
```

The binary is written to `bin/mobi`.

To build without `make`:

```sh
go build -o bin/mobi .
```

## Run

```sh
./bin/mobi
# or
go run .
```

## Test

```sh
make test
```
