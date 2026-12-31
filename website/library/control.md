# Cleaning and moving

All of these go over the LAN and return once the vacuum has accepted the
command, not when it has carried it out. Use `Status` to follow its progress.

```go
err = device.Start(ctx)  // clean the whole floor
err = device.Pause(ctx)
err = device.Resume(ctx) // whatever was being cleaned: floor, rooms or zones
err = device.Stop(ctx)   // end the cleaning, stay in place
err = device.Dock(ctx)   // back to the dock
err = device.Locate(ctx) // "Hi, I'm over here"
```

`Dock` tries again for a few seconds if the vacuum is still busy pausing.
`Resume` returns `ErrNothingToResume` if no cleaning is paused.

Commands are never sent twice after an error, such as a timeout: the vacuum may
have received them. Check `Status` before trying again.

## Part of the floor

```go
err = device.CleanRooms(ctx, []int{16, 17}, 2) // each room twice

err = device.CleanZones(ctx, []roborocksdk.Area{{
	From: floormap.Point{X: 25000, Y: 24000},
	To:   floormap.Point{X: 27000, Y: 26000},
}}, 1)

err = device.CleanSpot(ctx)                                   // around the vacuum
err = device.GoTo(ctx, floormap.Point{X: 25500, Y: 25500}) // without cleaning
```

Positions are in millimetres, as in the [map](maps.md).

## Remote control

```go
err = device.StartRemoteControl(ctx)
err = device.Move(ctx, roborocksdk.Move{Velocity: 0.2, Duration: time.Second}) // m/s
err = device.Move(ctx, roborocksdk.Move{Turn: 0.5, Duration: time.Second})     // rad/s, to the left
err = device.StopRemoteControl(ctx)
```

## Anything else

`Call` sends any other command and returns the vacuum's raw JSON answer:

```go
result, err := device.Call(ctx, "get_carpet_mode", nil)
```

Methods the vacuum doesn't know return `ErrUnsupportedMethod`. Errors reported by
the vacuum are of type `*DeviceError`.
