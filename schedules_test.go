package roborocksdk

import (
	"context"
	"reflect"
	"testing"
)

func TestSchedules(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	for reply, want := range map[string][]Schedule{
		`[]`: {},
		`[["1700000000000","on",["30 9 * * 1,3",["start_clean",{"repeat":1}]]],[1700000000001,"off",["0 8 * * *",["start_clean",102]]]]`: {
			{"1700000000000", true, "30 9 * * 1,3", []byte(`["start_clean",{"repeat":1}]`)},
			{"1700000000001", false, "0 8 * * *", []byte(`["start_clean",102]`)},
		},
	} {
		v.SetReplies("get_timer", reply)
		if got, err := d.Schedules(testContext(t)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v", reply, got, err)
		}
	}
	for _, reply := range []string{`"ok"`, `[["1"]]`, `[["1","on",[5]]]`, `[["1","on",5]]`} {
		v.SetReplies("get_timer", reply)
		if got, err := d.Schedules(testContext(t)); err == nil {
			t.Errorf("%s = %+v", reply, got)
		}
	}
	testCommands(t, []commandTest{
		{`upd_timer ["17","off"]`, func(ctx context.Context, d *Device) error { return d.EnableSchedule(ctx, "17", false) }},
		{`upd_timer ["17","on"]`, func(ctx context.Context, d *Device) error { return d.EnableSchedule(ctx, "17", true) }},
		{`del_timer ["17"]`, func(ctx context.Context, d *Device) error { return d.DeleteSchedule(ctx, "17") }},
	})
}
