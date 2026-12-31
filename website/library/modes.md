# Suction and mopping

```go
err = device.SetFanSpeed(ctx, roborocksdk.FanTurbo)
err = device.SetWaterFlow(ctx, roborocksdk.WaterLow)
err = device.SetMopRoute(ctx, roborocksdk.RouteDeep)
```

To switch between vacuuming, mopping and both, set all three at once:

```go
err = device.SetCleanMode(ctx, roborocksdk.VacuumOnly.Mode())
```

| Setting | Names |
| --- | --- |
| Fan speed | `off`, `quiet`, `balanced`, `turbo`, `max`, `max+`, `custom`, `smart` |
| Water flow | `off`, `low`, `medium`, `high`, `extreme`, `manual`, `custom`, `smart` |
| Mop route | `fast`, `standard`, `deep`, `deep+`, `custom`, `smart` |

`custom` means the settings made for each room in the Roborock app.

Which of these a vacuum supports depends on the model, and this library doesn't
know. A vacuum may accept a value and ignore it, so check `Status` if in doubt.
Models with a slider for the water flow use the values 221 to 250, for instance
`roborocksdk.WaterFlow(235)`.

`ParseFanSpeed`, `ParseWaterFlow`, `ParseMopRoute` and `ParseCleanType` turn a
name into a value.
