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
