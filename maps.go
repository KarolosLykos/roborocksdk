package roborocksdk

import (
	"context"
	"fmt"
	"time"
)

// FloorRoom is a room as known to the vacuum.
type FloorRoom struct {
	// ID identifies the room to the vacuum, for use with [Device.CleanRooms].
	ID int
	// Name is empty if the Device wasn't given the user's rooms. See [WithRooms].
	Name string
}

// Rooms returns the rooms on the current map. Unlike the map, they are
// available over the LAN.
func (d *Device) Rooms(ctx context.Context) ([]FloorRoom, error) {
	result, err := d.Call(ctx, "get_room_mapping", nil)
	if err != nil {
		return nil, err
	}
	mapping, err := decodeRoomMapping(result)
	if err != nil {
		return nil, err
	}
	rooms := make([]FloorRoom, len(mapping))
	for i, room := range mapping {
		rooms[i] = FloorRoom{ID: room.id, Name: d.rooms[room.cloudID]}
	}
	return rooms, nil
}

// SavedMap is one of the floors the vacuum knows.
type SavedMap struct {
	ID    int
	Name  string
	Saved time.Time
}

// SavedMaps returns the floors the vacuum knows. [Status] tells which of them is in use.
func (d *Device) SavedMaps(ctx context.Context) ([]SavedMap, error) {
	list, err := query[struct {
		Maps []struct {
			ID    int    `json:"mapFlag"`
			Name  string `json:"name"`
			Saved int64  `json:"add_time"`
		} `json:"map_info"`
	}](ctx, d, "get_multi_maps_list", nil)
	if err != nil {
		return nil, err
	}
	maps := make([]SavedMap, len(list.Maps))
	for i, m := range list.Maps {
		if m.Name == "" {
			m.Name = fmt.Sprintf("Map %d", m.ID)
		}
		maps[i] = SavedMap{ID: m.ID, Name: m.Name, Saved: time.Unix(m.Saved, 0)}
	}
	return maps, nil
}

// UseMap switches to another saved map, after the vacuum was carried to
// another floor for instance.
func (d *Device) UseMap(ctx context.Context, id int) error {
	return d.command(ctx, "load_multi_map", []int{id})
}
