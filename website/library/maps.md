# Maps and rooms

Vacuums only hand out their map through Roborock's MQTT broker, so `Map` needs
an internet connection.

```go
m, err := device.Map(ctx)
for _, room := range m.Rooms {
	fmt.Println(room.ID, room.Name, room.Area, room.Center)
}

f, err := os.Create("map.png")
err = m.EncodePNG(f, &floormap.ImageOptions{Scale: 6})
```

A `floormap.Map` has the floor plan, rooms, position of the vacuum and its dock,
the path driven, virtual walls and restricted zones. Positions are in
millimetres, with Y pointing up. The dock is usually near (25500, 25500).

`RawMap` returns the data as sent by the vacuum, and `floormap.Parse` decodes it.

## Rooms

If all you need is which rooms there are, `Rooms` works over the LAN:

```go
rooms, err := device.Rooms(ctx)
err = device.CleanRooms(ctx, []int{rooms[0].ID}, 1)
```

Vacuums don't know the names of rooms. They are in the `Home`, so pass
`roborocksdk.WithRooms(home.Rooms)` to `NewDevice` to have them filled in.

## Several floors

```go
floors, err := device.SavedMaps(ctx)
err = device.UseMap(ctx, floors[1].ID)
```

The ID of the map in use is in `Status`.
