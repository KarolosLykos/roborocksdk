package roborocksdk

import (
	"context"
	"testing"
	"time"
)

// getterTest is a setting, how a real vacuum returned it, and what that means.
type getterTest struct {
	method, reply string
	want          any
	get           func(context.Context, *Device) (any, error)
}

// getter adapts a method returning a specific type.
func getter[T any](f func(*Device, context.Context) (T, error)) func(context.Context, *Device) (any, error) {
	return func(ctx context.Context, d *Device) (any, error) { return f(d, ctx) }
}

func testGetters(t *testing.T, tests []getterTest) {
	t.Helper()
	v, d := newVacuumAndDevice(t)
	for _, test := range tests {
		v.setReplies(test.method, test.reply)
		if got, err := test.get(testContext(t), d); err != nil || got != test.want {
			t.Errorf("%s: %s = %+v, %v; want %+v", test.method, test.reply, got, err, test.want)
		}
		v.setReplies(test.method, `"garbage"`)
		if got, err := test.get(testContext(t), d); err == nil {
			t.Errorf("%s: garbage = %+v", test.method, got)
		}
	}
}

func TestDockCommands(t *testing.T) {
	type c = context.Context
	testCommands(t, []commandTest{
		{`app_start_collect_dust []`, func(ctx c, d *Device) error { return d.StartEmptying(ctx) }},
		{`app_stop_collect_dust []`, func(ctx c, d *Device) error { return d.StopEmptying(ctx) }},
		{`app_start_wash []`, func(ctx c, d *Device) error { return d.StartWashing(ctx) }},
		{`app_stop_wash []`, func(ctx c, d *Device) error { return d.StopWashing(ctx) }},
		{`app_set_dryer_status {"status":1}`, func(ctx c, d *Device) error { return d.StartDrying(ctx) }},
		{`app_set_dryer_status {"status":0}`, func(ctx c, d *Device) error { return d.StopDrying(ctx) }},
		{`set_dust_collection_switch_status {"status":2}`, func(ctx c, d *Device) error {
			return d.SetAutoEmpty(ctx, AutoEmptyFrequent)
		}},
		{`set_dust_collection_mode {"mode":4}`, func(ctx c, d *Device) error { return d.SetEmptyPower(ctx, EmptyMax) }},
		{`set_wash_towel_mode {"wash_mode":2}`, func(ctx c, d *Device) error { return d.SetWashMode(ctx, WashDeep) }},
		{`set_smart_wash_params {"smart_wash":0,"wash_interval":1200}`, func(ctx c, d *Device) error {
			return d.SetWashSchedule(ctx, WashSchedule{Interval: 20 * time.Minute})
		}},
		{`app_set_dryer_setting {"status":1,"on":{"dry_time":14400}}`, func(ctx c, d *Device) error {
			return d.SetAutoDry(ctx, AutoDry{Enabled: true, Duration: 4 * time.Hour})
		}},
		{`app_set_dryer_setting {"status":0}`, func(ctx c, d *Device) error { return d.SetAutoDry(ctx, AutoDry{}) }},
	})
}

func TestDockSettings(t *testing.T) {
	testGetters(t, []getterTest{
		{"get_dust_collection_switch_status", `{"status":1}`, AutoEmptyNormal, getter((*Device).AutoEmpty)},
		{"get_dust_collection_mode", `{"mode":0}`, EmptySmart, getter((*Device).EmptyPower)},
		{"get_wash_towel_mode", `{"wash_mode":1}`, WashBalanced, getter((*Device).WashMode)},
		{"get_smart_wash_params", `{"smart_wash":0,"wash_interval":1500}`, WashSchedule{Interval: 25 * time.Minute}, getter((*Device).WashSchedule)},
		{"app_get_dryer_setting", `{"status":1,"on":{"cliff_on":1000,"dry_time":7200},"off":{"count":10}}`, AutoDry{true, 2 * time.Hour}, getter((*Device).AutoDry)},
	})
}
