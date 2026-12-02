# mobi

A command line tool for controlling Android devices and iOS simulators. It
wraps `adb` and `xcrun` behind one interface.

## Commands

```sh
mobi devices    # list connected devices and simulators
mobi version    # print version information
```

`mobi devices` marks the selected device with `*`. Until `mobi set device`
is implemented, set `MOBI_DEVICE=<device-id>` to mark a device.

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
