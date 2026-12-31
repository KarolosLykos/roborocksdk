package roborocksdk

import (
	"context"
	"testing"
	"time"
)

func TestConsumables(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	v.SetReplies("get_consumable", `[{"main_brush_work_time":72081,"side_brush_work_time":800000,"filter_work_time":0,
		"filter_element_work_time":0,"strainer_work_times":75}]`)
	got, err := d.Consumables(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []Consumable{
		{Part: PartMainBrush, Used: 72081 * time.Second, Life: 300 * time.Hour, Remaining: 94},
		{Part: PartSideBrush, Used: 800000 * time.Second, Life: 200 * time.Hour, Remaining: 0},
		{Part: PartFilter, Life: 150 * time.Hour, Remaining: 100},
		{Part: PartStrainer, Uses: 75, MaxUses: 150, Remaining: 50},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %+v, want %+v", got[i], want[i])
		}
	}
}

func TestResetConsumable(t *testing.T) {
	testCommands(t, []commandTest{
		{`reset_consumable ["filter_work_time"]`, func(ctx context.Context, d *Device) error {
			part, err := ParsePart("Filter")
			if err != nil {
				return err
			}
			return d.ResetConsumable(ctx, part)
		}},
	})
	if part, err := ParsePart("main-brush"); err != nil || part != PartMainBrush {
		t.Errorf("part = %v, %v", part, err)
	}
	if _, err := ParsePart("wheel"); err == nil {
		t.Error("unknown part accepted")
	}
	_, d := newVacuumAndDevice(t)
	if err := d.ResetConsumable(testContext(t), "wheel"); err == nil {
		t.Error("unknown part reset")
	}
}
