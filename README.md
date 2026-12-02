# mobi

A command line tool for controlling Android devices and iOS simulators. It
wraps `adb` and `xcrun` behind one interface.

## Commands

```sh
mobi devices                  # list connected devices and simulators
mobi set device <deviceId>    # select a device for subsequent commands
mobi launch <packageName>     # launch an app (Android package or iOS bundle ID)
mobi uninstall <packageName>  # uninstall an app
mobi reset <packageName>      # clear app data and reset permissions
mobi version                  # print version information
```

`mobi devices` marks the selected device with `*`. Set `MOBI_DEVICE=<device-id>`
to override the saved selection.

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
