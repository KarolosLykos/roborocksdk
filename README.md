# roborocksdk

A Go library, and a small command, for Roborock robot vacuums. It uses only the
standard library.

It can log in to a Roborock account, list its devices, read a vacuum's status
over the LAN, and get the map of the home as data or as a PNG image.

## What goes where

| Operation | Path |
| --- | --- |
| Login, list of devices and rooms | Roborock's cloud |
| Status and commands | the LAN, TCP port 58867 |
| Finding the vacuum's address | the LAN, UDP port 58866; otherwise Roborock's cloud |
| Map | Roborock's cloud (MQTT), as vacuums don't provide it over the LAN |

Vacuums using protocol version `1.0` are supported. The B01 models (Q7 and Q10
series), washers and wet-dry vacuums are not. `roborockctl devices` shows the version.

## Command

```sh
go install github.com/karoloslykos/roborocksdk/cmd/roborockctl@latest

roborockctl login         # asks for your email address and the code sent to it
roborockctl devices
roborockctl status
roborockctl map home.png
```

The login is kept in `roborock/state.json` in your configuration directory
(`~/.config` on Linux). That file gives control over your devices: keep it secret.

If your vacuum isn't found, pass its IP address with `-address`. Use `-v` to see
what is going on.

## Library

```go
client := roborocksdk.NewClient()
challenge, err := client.RequestCode(ctx, "you@example.com")
account, err := client.Login(ctx, challenge, code) // the code from the email
home, err := client.Home(ctx, account)

device, err := roborocksdk.NewDevice(account, home.Devices[0], roborocksdk.WithRooms(home.Rooms))
defer device.Close()

status, err := device.Status(ctx)
fmt.Println(status.State, status.Battery)

m, err := device.Map(ctx)
err = m.EncodePNG(file, nil)
```

Store `account` and `home` (as JSON, for instance) rather than requesting them
each time, as Roborock limits how often that is possible.

Commands without a method of their own are available through `Call`:

```go
_, err = device.Call(ctx, "app_start", nil) // also app_pause, app_stop, app_charge
```

## Credits

The protocol is not documented by Roborock. This implementation relies on what
[python-roborock](https://github.com/Python-roborock/python-roborock) and
[roborocli](https://github.com/jwmoss/roborocli) found out about it.
This project is not affiliated with Roborock.
