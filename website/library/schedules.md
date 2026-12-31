# Schedules and routines

## Schedules

Schedules are planned cleanings that are stored on the vacuum:

```go
schedules, err := device.Schedules(ctx)
err = device.EnableSchedule(ctx, schedules[0].ID, false)
err = device.DeleteSchedule(ctx, schedules[0].ID)
```

`Cron` is when a cleaning starts, in the vacuum's time zone. `"30 9 * * 1"` is
every Monday at 9:30.

There is no method to add a schedule, as the format differs between models and
has only been observed on one. Use the Roborock app for that. Vacuums that keep
their schedules in Roborock's cloud return none.

## Routines

Routines, made in the Roborock app, are kept in the cloud:

```go
routines, err := client.Routines(ctx, account, device.Info().ID)
err = client.RunRoutine(ctx, account, routines[0].ID)
```
