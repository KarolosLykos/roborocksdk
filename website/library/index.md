# The library

```sh
go get github.com/karoloslykos/roborocksdk
```

It only uses Go's standard library.

- [Cleaning and moving](control.md)
- [Suction and mopping](modes.md)
- [The dock](dock.md)
- [Maps and rooms](maps.md)
- [Settings and information](settings.md)
- [Maintenance and history](maintenance.md)
- [Schedules and routines](schedules.md)

## Logging in

Each vacuum encrypts its traffic with a key that Roborock's cloud issues, so
you have to log in once:

```go
client := roborocksdk.NewClient()
challenge, err := client.RequestCode(ctx, "you@example.com")
account, err := client.Login(ctx, challenge, code) // the code from the email
home, err := client.Home(ctx, account)
```

Store `account` and `home`, as JSON for instance, and keep them secret. Roborock
limits how often they can be requested to a few times per hour.

## Connecting

```go
device, err := roborocksdk.NewDevice(account, home.Devices[0],
	roborocksdk.WithRooms(home.Rooms),
	roborocksdk.WithAddress("192.168.1.10")) // optional
defer device.Close()

status, err := device.Status(ctx)
fmt.Println(status.State, status.Battery)
```

A `Device` connects when needed, reconnects when it has lost the connection, and
can be used by several goroutines. Without `WithAddress` it finds the vacuum on
the network, which takes a few seconds. Store what `Address` returns to avoid
that the next time.

If you already know a vacuum's ID, key and address, you don't have to log in:

```go
device, err := roborocksdk.NewDevice(&roborocksdk.Account{}, roborocksdk.DeviceInfo{
	ID: "...", LocalKey: "...", Protocol: "1.0",
}, roborocksdk.WithAddress("192.168.1.10"))
```

Everything but the map then works.

## Errors

Use `errors.Is` with `ErrUnauthorized` (log in again), `ErrInvalidCode`,
`ErrAccountNotFound`, `ErrRateLimited`, `ErrUnsupportedMethod` (the vacuum
doesn't know the command) and `ErrNothingToResume`. For the details, use
`errors.As` with `*DeviceError`, returned by the vacuum, or `*APIError`, returned
by the cloud.

Without a deadline in the context, commands time out after 10 seconds, and maps
after 30.
