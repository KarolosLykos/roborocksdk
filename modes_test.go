package roborocksdk

import (
	"context"
	"testing"
)

func TestModes(t *testing.T) {
	type c = context.Context
	testCommands(t, []commandTest{
		{`set_custom_mode [103]`, func(ctx c, d *Device) error { return d.SetFanSpeed(ctx, FanTurbo) }},
		{`set_water_box_custom_mode [201]`, func(ctx c, d *Device) error { return d.SetWaterFlow(ctx, WaterLow) }},
		{`set_mop_mode [303]`, func(ctx c, d *Device) error { return d.SetMopRoute(ctx, RouteDeepPlus) }},
		{`set_clean_motor_mode [{"fan_power":105,"water_box_mode":202,"mop_mode":300}]`, func(ctx c, d *Device) error {
			return d.SetCleanMode(ctx, MopOnly.Mode())
		}},
	})
}

func TestModeNames(t *testing.T) {
	for _, v := range FanSpeeds() {
		if got, err := ParseFanSpeed(v.String()); err != nil || got != v {
			t.Errorf("fan %s = %v, %v", v, got, err)
		}
	}
	for _, v := range WaterFlows() {
		if got, err := ParseWaterFlow(v.String()); err != nil || got != v {
			t.Errorf("water %s = %v, %v", v, got, err)
		}
	}
	for _, v := range MopRoutes() {
		if got, err := ParseMopRoute(v.String()); err != nil || got != v {
			t.Errorf("route %s = %v, %v", v, got, err)
		}
	}
	for _, v := range CleanTypes() {
		if got, err := ParseCleanType(v.String()); err != nil || got != v {
			t.Errorf("type %s = %v, %v", v, got, err)
		}
	}
	if got, err := ParseWaterFlow("235"); err != nil || got != 235 || got.String() != "level 235" {
		t.Errorf("slider = %v, %v", got, err)
	}
	if _, err := ParseFanSpeed("loud"); err == nil {
		t.Error("no error for an unknown name")
	}
	if _, err := ParseCleanType("7"); err == nil {
		t.Error("no error for an unknown type")
	}
}
