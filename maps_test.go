package roborocksdk

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/karoloslykos/roborocksdk/internal/wire"
)

func TestRooms(t *testing.T) {
	v := newFakeVacuum(t, wire.V1)
	d := newTestDevice(t, Account{}, WithAddress(v.listener.Addr().String()), WithRooms([]Room{{ID: 1001, Name: "Kitchen"}}))
	v.setReplies("get_room_mapping", `[[16,"1002",8],[17,"1001",14]]`)
	got, err := d.Rooms(testContext(t))
	if want := []FloorRoom{{16, ""}, {17, "Kitchen"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("rooms = %+v, %v", got, err)
	}
}

func TestSavedMaps(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	v.setReplies("get_multi_maps_list", `[{"max_multi_map":4,"map_info":[
		{"mapFlag":0,"add_time":1797691111,"length":4,"name":"Home","bak_maps":[{"mapFlag":4}]},
		{"mapFlag":1,"add_time":1797691112,"name":""}]}]`)
	got, err := d.SavedMaps(testContext(t))
	want := []SavedMap{{0, "Home", time.Unix(1797691111, 0)}, {1, "Map 1", time.Unix(1797691112, 0)}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("maps = %+v, %v", got, err)
	}
	testCommands(t, []commandTest{
		{`load_multi_map [1]`, func(ctx context.Context, d *Device) error { return d.UseMap(ctx, 1) }},
	})
}
