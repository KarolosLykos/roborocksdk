package roborocksdk

import (
	"context"
	"testing"
)

func TestSettingCommands(t *testing.T) {
	type c = context.Context
	night := Hours{true, TimeOfDay{22, 0}, TimeOfDay{8, 30}}
	testCommands(t, []commandTest{
		{`change_sound_volume [40]`, func(ctx c, d *Device) error { return d.SetVolume(ctx, 40) }},
		{`test_sound_volume []`, func(ctx c, d *Device) error { return d.TestVolume(ctx) }},
		{`set_child_lock_status {"lock_status":1}`, func(ctx c, d *Device) error { return d.SetChildLock(ctx, true) }},
		{`set_led_status [0]`, func(ctx c, d *Device) error { return d.SetStatusLight(ctx, false) }},
		{`set_collision_avoid_status {"status":1}`, func(ctx c, d *Device) error { return d.SetObstacleAvoidance(ctx, true) }},
		{`set_dnd_timer [22,0,8,30]`, func(ctx c, d *Device) error { return d.SetDoNotDisturb(ctx, night) }},
		{`close_dnd_timer []`, func(ctx c, d *Device) error { return d.SetDoNotDisturb(ctx, Hours{}) }},
		{`set_valley_electricity_timer [22,0,8,30]`, func(ctx c, d *Device) error { return d.SetOffPeakCharging(ctx, night) }},
		{`close_valley_electricity_timer []`, func(ctx c, d *Device) error { return d.SetOffPeakCharging(ctx, Hours{}) }},
	})
}

func TestSettings(t *testing.T) {
	testGetters(t, []getterTest{
		{"get_sound_volume", `[90]`, 90, getter((*Device).Volume)},
		{"get_child_lock_status", `{"lock_status":0}`, false, getter((*Device).ChildLock)},
		{"get_led_status", `[1]`, true, getter((*Device).StatusLight)},
		{"get_collision_avoid_status", `{"status":1}`, true, getter((*Device).ObstacleAvoidance)},
		{"get_dnd_timer", `[{"start_hour":22,"start_minute":0,"end_hour":8,"end_minute":5,"enabled":1,"actions":{"dry":1}}]`,
			Hours{true, TimeOfDay{22, 0}, TimeOfDay{8, 5}}, getter((*Device).DoNotDisturb)},
		{"get_valley_electricity_timer", `[{"start_hour":0,"start_minute":0,"end_hour":0,"end_minute":0,"enabled":0}]`,
			Hours{}, getter((*Device).OffPeakCharging)},
		{"get_network_info", `{"ssid":"wifi","ip":"192.0.2.7","mac":"a","bssid":"b","rssi":-32}`,
			NetworkInfo{"wifi", "192.0.2.7", "a", "b", -32}, getter((*Device).NetworkInfo)},
		{"get_serial_number", `[{"serial_number":"R123"}]`, "R123", getter((*Device).SerialNumber)},
	})
}

func TestTimeZone(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	v.SetReplies("get_timezone", `["Europe/Athens"]`)
	if zone, err := d.TimeZone(testContext(t)); err != nil || zone != "Europe/Athens" {
		t.Errorf("zone = %q, %v", zone, err)
	}
}

func TestInvalidSettings(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	ctx := testContext(t)
	if d.SetVolume(ctx, 101) == nil || d.SetVolume(ctx, -1) == nil {
		t.Error("volume out of range accepted")
	}
	if d.SetDoNotDisturb(ctx, Hours{Enabled: true}) == nil {
		t.Error("empty period accepted")
	}
	if d.SetDoNotDisturb(ctx, Hours{Enabled: true, From: TimeOfDay{24, 0}}) == nil {
		t.Error("invalid hour accepted")
	}
	if requests := v.TakeRequests(); len(requests) > 0 {
		t.Errorf("sent %q", requests)
	}
}

func TestParseTimeOfDay(t *testing.T) {
	for s, want := range map[string]TimeOfDay{"22:30": {22, 30}, "7:05": {7, 5}, "00:00": {}} {
		if got, err := ParseTimeOfDay(s); err != nil || got != want {
			t.Errorf("%s = %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "22", "24:00", "12:60", "12:5", "-1:00", "a:bc"} {
		if got, err := ParseTimeOfDay(s); err == nil {
			t.Errorf("%q = %v", s, got)
		}
	}
}
