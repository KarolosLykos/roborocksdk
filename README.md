# roborocksdk

**Control Roborock vacuums from Go, over your own network.**

A Go library without dependencies, plus a command-line client, a terminal UI and
an MCP server built on it.

| | What it is | |
| --- | --- | --- |
| **roborocksdk** | Go library, using only the standard library | [guide](website/library/index.md) |
| **[roborockctl](cmd/roborockctl)** | command-line client, with JSON output | [docs](website/roborockctl.md) |
| **[roborocktui](cmd/roborocktui)** | terminal UI, with the map of your home | [docs](website/roborocktui.md) |
| **[roborockmcp](cmd/roborockmcp)** | MCP server, so that AI assistants can control the vacuum | [docs](website/roborockmcp.md) |

## Install

```sh
go get github.com/karoloslykos/roborocksdk

go install github.com/karoloslykos/roborocksdk/cmd/roborockctl@latest
go install github.com/karoloslykos/roborocksdk/cmd/roborocktui@latest
go install github.com/karoloslykos/roborocksdk/cmd/roborockmcp@latest
```

This needs Go 1.26 or later. In a clone of this repository, use
`go run ./cmd/roborockctl` instead.

## Quick start

### roborockctl

```sh
roborockctl login                       # with a code sent by email
roborockctl status
roborockctl clean kitchen "living room"
roborockctl set fan-speed quiet
roborockctl dock
```

### roborocktui

```sh
roborocktui
```

### roborockmcp

```sh
claude mcp add roborock --scope user -- roborockmcp
```

The three share one login.

### Library

```go
client := roborocksdk.NewClient()
challenge, err := client.RequestCode(ctx, "you@example.com")
account, err := client.Login(ctx, challenge, code) // the code from the email
home, err := client.Home(ctx, account)             // store both, as JSON for instance

device, err := roborocksdk.NewDevice(account, home.Devices[0], roborocksdk.WithRooms(home.Rooms))
defer device.Close()

status, err := device.Status(ctx)
fmt.Println(status.State, status.Battery)

rooms, err := device.Rooms(ctx)
err = device.CleanRooms(ctx, []int{rooms[0].ID}, 1)
```

## What goes where

| | |
| --- | --- |
| Status, commands, settings, history | directly to the vacuum, TCP port 58867 |
| Finding the vacuum | your network, UDP port 58866; otherwise Roborock's cloud |
| Login, list of devices and rooms, routines | Roborock's cloud |
| Maps | Roborock's cloud, as vacuums don't provide them over the network |

## Which vacuums

Those with protocol version `1.0`, which `roborockctl devices` shows. That is most
of them, but not the Q7 and Q10 series, washers and wet-dry vacuums. It is
developed with a Qrevo. Which commands and settings work depends on the model.

## Development

The library is the module at the root, and each tool has its own under `cmd`.
`go.work` ties them together. In each module you touched, run:

```sh
gofmt -l . && go vet ./... && go test -race ./... && golangci-lint run ./...
```

The tests use a fake vacuum, in `internal/fakevacuum`.

## Credits

Roborock doesn't document the protocol. This implementation relies on what
[python-roborock](https://github.com/Python-roborock/python-roborock) and
[roborocli](https://github.com/jwmoss/roborocli) found out about it.

This project is not affiliated with Roborock.

## License

[MIT](LICENSE)
