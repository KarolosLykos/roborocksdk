# Settings and information

| Methods | Setting |
| --- | --- |
| `Volume`, `SetVolume`, `TestVolume` | the vacuum's voice, in percent |
| `ChildLock`, `SetChildLock` | disables the buttons |
| `StatusLight`, `SetStatusLight` | the indicator light |
| `ObstacleAvoidance`, `SetObstacleAvoidance` | whether to stay clear of obstacles |
| `DoNotDisturb`, `SetDoNotDisturb` | hours in which the vacuum keeps quiet |
| `OffPeakCharging`, `SetOffPeakCharging` | hours to which charging is limited |

```go
err = device.SetDoNotDisturb(ctx, roborocksdk.Hours{
	Enabled: true,
	From:    roborocksdk.TimeOfDay{Hour: 22},
	To:      roborocksdk.TimeOfDay{Hour: 8},
})
err = device.SetDoNotDisturb(ctx, roborocksdk.Hours{}) // off
```

Times are in the vacuum's own time zone, which `TimeZone` returns.
`NetworkInfo` and `SerialNumber` return just that.
