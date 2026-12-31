# The dock

What works depends on the dock. Commands it doesn't have return
`ErrUnsupportedMethod` or a `*DeviceError`.

```go
err = device.StartEmptying(ctx) // and StopEmptying
err = device.StartWashing(ctx)  // and StopWashing
err = device.StartDrying(ctx)   // and StopDrying
```

## Settings

Each has a method to read it and one to change it.

| Methods | Setting |
| --- | --- |
| `AutoEmpty`, `SetAutoEmpty` | how often the dustbin is emptied: `off`, `normal`, `frequent` |
| `EmptyPower`, `SetEmptyPower` | how strongly: `smart`, `light`, `balanced`, `max` |
| `WashMode`, `SetWashMode` | how thoroughly the mop is washed: `light`, `balanced`, `deep`, `deep+`, `smart` |
| `WashSchedule`, `SetWashSchedule` | how often the mop is washed during a cleaning |
| `AutoDry`, `SetAutoDry` | whether, and how long, the mop is dried after washing |

```go
err = device.SetAutoDry(ctx, roborocksdk.AutoDry{Enabled: true, Duration: 3 * time.Hour})
```

`Status` reports problems with the dock, such as an empty water tank, in
`DockError`, and whether the mop is being dried in `DryingMop`.
