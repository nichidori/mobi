# mobi

A command line tool for controlling Android devices, iOS simulators, and
physical iOS devices. It wraps `adb` and `xcrun` behind one interface.

## Commands

| Command | Description |
| --- | --- |
| `mobi device list [-a]` | List devices, sorted by platform, name, state, and ID. Shows running devices by default; `-a` includes non-running devices. The selected device is marked with `*`. `TYPE` is `device`, `emulator`, or `simulator`; `STATE` is `running`, `stopped`, `offline`, `unauthorized`, or `unknown`. |
| `mobi device set <deviceId>` | Select the device used by subsequent commands. `MOBI_DEVICE=<device-id>` overrides the saved selection. |
| `mobi device start [deviceId]` | Start an Android emulator or iOS simulator. Defaults to `--wait` with `--timeout=2m`. |
| `mobi device stop [deviceId]` | Stop an Android emulator or iOS simulator. Defaults to `--wait` with `--timeout=2m`. |
| `mobi app launch <packageName>` | Launch an app on the selected device. Accepts an Android package or iOS bundle ID. Physical iOS devices require macOS with Xcode 15+. |
| `mobi app log <packageName>` | Stream app logs until interrupted. Writes logs to stdout and status messages to stderr; Swift `print()` output is not captured. iOS Simulator only. |
| `mobi app uninstall <packageName>` | Uninstall an app from the selected device. Accepts an Android package or iOS bundle ID. Physical iOS devices require macOS with Xcode 15+. |
| `mobi app reset <packageName>` | Clear app data and reset permissions. Accepts an Android package or iOS bundle ID. On iOS Simulator, keychain and app group data are not cleared. |
| `mobi version` | Print version information. |
| `mobi help` | Print help. |
| `mobi d`, `mobi a` | Aliases for `mobi device` and `mobi app`. |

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
