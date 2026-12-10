# mobi

A command line tool for controlling Android devices, iOS simulators, and
physical iOS devices. It wraps `adb` and `xcrun` behind one interface.

## Commands

```sh
mobi device list                 # list running devices and simulators
mobi device list -a              # include non-running devices
mobi device set <deviceId>       # select a device
mobi device start [deviceId]     # start an emulator or simulator
mobi device stop [deviceId]      # stop an emulator or simulator
mobi app launch <packageName>    # launch an app
mobi app log <packageName>       # stream app logs
mobi app uninstall <packageName> # uninstall an app
mobi app reset <packageName>     # clear app data and permissions
mobi version                     # print version information
```

`mobi d` and `mobi a` are aliases for `device` and `app`. `mobi device` with
no subcommand lists devices.

The selected device is marked with `*` after `STATE`. Set
`MOBI_DEVICE=<device-id>` to override the saved selection.

`device start` and `device stop` work with Android emulators and iOS
simulators only. Both default to `--wait` with `--timeout=2m`.

Devices are sorted by platform, name, state, and ID. `TYPE` is `device`,
`emulator`, or `simulator`; `STATE` is `running`, `stopped`, `offline`,
`unauthorized`, or `unknown`.

`app log` writes logs to stdout and status messages to stderr. On iOS
Simulator it does not capture Swift `print()` output.

On iOS Simulator, `app reset` clears the app data container and the privacy
permissions managed by `simctl`. Keychain and app group data are not cleared.

Physical iOS devices require macOS with Xcode 15+. `app launch` and
`app uninstall` are supported; `app reset` and `app log` return an error.

## Build

```sh
make build
```

The binary is written to `bin/mobi`. Without `make`:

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
