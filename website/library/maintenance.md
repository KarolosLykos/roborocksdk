# Maintenance and history

## Consumables

```go
parts, err := device.Consumables(ctx)
for _, p := range parts {
	fmt.Printf("%s: %d%% left\n", p.Part, p.Remaining)
}
```

Once a part has been cleaned or replaced, tell the vacuum. This can't be undone:

```go
err = device.ResetConsumable(ctx, roborocksdk.PartFilter)
```

## Past cleanings

```go
history, err := device.History(ctx)
fmt.Println(history.Cleanings, "cleanings,", history.Area, "m²")

for _, id := range history.Records { // newest first
	record, err := device.CleanRecord(ctx, id)
	fmt.Println(record.Begin, record.Duration, record.Area, record.Completed)
}
```

Vacuums keep the details of the last 20 cleanings or so. `CleanRecordMap`
returns the map of one of them. Like all maps, it comes from Roborock's cloud.
