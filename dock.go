package roborocksdk

import (
	"context"
	"errors"
	"time"
)

// StartEmptying empties the vacuum's dustbin into the dock.
func (d *Device) StartEmptying(ctx context.Context) error {
	return d.command(ctx, "app_start_collect_dust", nil)
}

// StopEmptying stops emptying the dustbin.
func (d *Device) StopEmptying(ctx context.Context) error {
	return d.command(ctx, "app_stop_collect_dust", nil)
}

// StartWashing washes the mop in the dock.
func (d *Device) StartWashing(ctx context.Context) error {
	return d.command(ctx, "app_start_wash", nil)
}

// StopWashing stops washing the mop.
func (d *Device) StopWashing(ctx context.Context) error { return d.command(ctx, "app_stop_wash", nil) }

// StartDrying dries the mop in the dock.
func (d *Device) StartDrying(ctx context.Context) error {
	return d.command(ctx, "app_set_dryer_status", statusParam{1})
}

// StopDrying stops drying the mop.
func (d *Device) StopDrying(ctx context.Context) error {
	return d.command(ctx, "app_set_dryer_status", statusParam{0})
}

type statusParam struct {
	Status int `json:"status"`
}

func onOff(on bool) int {
	if on {
		return 1
	}
	return 0
}

// AutoEmpty is how often the dock empties the dustbin by itself.
type AutoEmpty int

// The frequencies of emptying. Docks without a choice only know off and normal.
const (
	AutoEmptyOff      AutoEmpty = 0
	AutoEmptyNormal   AutoEmpty = 1
	AutoEmptyFrequent AutoEmpty = 2
)

var autoEmptyNames = map[AutoEmpty]string{
	AutoEmptyOff: "off", AutoEmptyNormal: "normal", AutoEmptyFrequent: "frequent",
}

func (a AutoEmpty) String() string { return nameOf(autoEmptyNames, a, "frequency") }

// AutoEmpties returns the known frequencies.
func AutoEmpties() []AutoEmpty {
	return []AutoEmpty{AutoEmptyOff, AutoEmptyNormal, AutoEmptyFrequent}
}

// ParseAutoEmpty returns the frequency with the given name or number.
func ParseAutoEmpty(name string) (AutoEmpty, error) {
	return parseName(AutoEmpties(), name, "auto-empty frequency")
}

// AutoEmpty returns how often the dock empties the dustbin.
func (d *Device) AutoEmpty(ctx context.Context) (AutoEmpty, error) {
	s, err := query[statusParam](ctx, d, "get_dust_collection_switch_status", nil)
	return AutoEmpty(s.Status), err
}

// SetAutoEmpty sets how often the dock empties the dustbin.
func (d *Device) SetAutoEmpty(ctx context.Context, frequency AutoEmpty) error {
	return d.command(ctx, "set_dust_collection_switch_status", statusParam{int(frequency)})
}

// EmptyPower is how strongly the dock empties the dustbin.
type EmptyPower int

// The strengths of emptying.
const (
	EmptySmart    EmptyPower = 0
	EmptyLight    EmptyPower = 1
	EmptyBalanced EmptyPower = 2
	EmptyMax      EmptyPower = 4
)

var emptyPowerNames = map[EmptyPower]string{
	EmptySmart: "smart", EmptyLight: "light", EmptyBalanced: "balanced", EmptyMax: "max",
}

func (p EmptyPower) String() string { return nameOf(emptyPowerNames, p, "power") }

// EmptyPowers returns the known strengths.
func EmptyPowers() []EmptyPower {
	return []EmptyPower{EmptySmart, EmptyLight, EmptyBalanced, EmptyMax}
}

// ParseEmptyPower returns the strength with the given name or number.
func ParseEmptyPower(name string) (EmptyPower, error) {
	return parseName(EmptyPowers(), name, "emptying power")
}

type modeParam struct {
	Mode int `json:"mode"`
}

// EmptyPower returns how strongly the dock empties the dustbin.
func (d *Device) EmptyPower(ctx context.Context) (EmptyPower, error) {
	m, err := query[modeParam](ctx, d, "get_dust_collection_mode", nil)
	return EmptyPower(m.Mode), err
}

// SetEmptyPower sets how strongly the dock empties the dustbin.
func (d *Device) SetEmptyPower(ctx context.Context, power EmptyPower) error {
	return d.command(ctx, "set_dust_collection_mode", modeParam{int(power)})
}

// WashMode is how thoroughly the dock washes the mop.
type WashMode int

// The modes of washing. Not every dock supports all of them.
const (
	WashLight     WashMode = 0
	WashBalanced  WashMode = 1
	WashDeep      WashMode = 2
	WashSuperDeep WashMode = 8
	WashSmart     WashMode = 10
)

var washModeNames = map[WashMode]string{
	WashLight: "light", WashBalanced: "balanced", WashDeep: "deep", WashSuperDeep: "deep+", WashSmart: "smart",
}

func (m WashMode) String() string { return nameOf(washModeNames, m, "mode") }

// WashModes returns the known modes.
func WashModes() []WashMode {
	return []WashMode{WashLight, WashBalanced, WashDeep, WashSuperDeep, WashSmart}
}

// ParseWashMode returns the mode with the given name or number.
func ParseWashMode(name string) (WashMode, error) { return parseName(WashModes(), name, "wash mode") }

type washParam struct {
	Mode int `json:"wash_mode"`
}

// WashMode returns how thoroughly the dock washes the mop.
func (d *Device) WashMode(ctx context.Context) (WashMode, error) {
	m, err := query[washParam](ctx, d, "get_wash_towel_mode", nil)
	return WashMode(m.Mode), err
}

// SetWashMode sets how thoroughly the dock washes the mop.
func (d *Device) SetWashMode(ctx context.Context, mode WashMode) error {
	return d.command(ctx, "set_wash_towel_mode", washParam{int(mode)})
}

// WashSchedule is when the mop is washed during a cleaning.
type WashSchedule struct {
	// Smart lets the vacuum decide, rather than using the interval.
	Smart    bool
	Interval time.Duration
}

type washScheduleParam struct {
	Smart    int   `json:"smart_wash"`
	Interval int64 `json:"wash_interval"` // seconds
}

// WashSchedule returns when the mop is washed during a cleaning.
func (d *Device) WashSchedule(ctx context.Context) (WashSchedule, error) {
	p, err := query[washScheduleParam](ctx, d, "get_smart_wash_params", nil)
	return WashSchedule{p.Smart != 0, time.Duration(p.Interval) * time.Second}, err
}

// SetWashSchedule sets when the mop is washed during a cleaning.
func (d *Device) SetWashSchedule(ctx context.Context, s WashSchedule) error {
	if s.Interval < time.Minute {
		return errors.New("roborocksdk: washing interval is too short")
	}
	return d.command(ctx, "set_smart_wash_params", washScheduleParam{onOff(s.Smart), int64(s.Interval.Seconds())})
}

// AutoDry is whether the dock dries the mop after washing it, and how long.
type AutoDry struct {
	Enabled  bool
	Duration time.Duration
}

type dryerParam struct {
	Status int `json:"status"`
	On     *struct {
		Time int64 `json:"dry_time"` // seconds
	} `json:"on,omitempty"`
}

// AutoDry returns whether the dock dries the mop after washing it.
func (d *Device) AutoDry(ctx context.Context) (AutoDry, error) {
	p, err := query[dryerParam](ctx, d, "app_get_dryer_setting", nil)
	dry := AutoDry{Enabled: p.Status != 0}
	if p.On != nil {
		dry.Duration = time.Duration(p.On.Time) * time.Second
	}
	return dry, err
}

// SetAutoDry sets whether the dock dries the mop after washing it. The
// duration is left as it is if 0.
func (d *Device) SetAutoDry(ctx context.Context, dry AutoDry) error {
	if dry.Duration < 0 {
		return errors.New("roborocksdk: negative drying time")
	}
	p := dryerParam{Status: onOff(dry.Enabled)}
	if dry.Duration > 0 {
		p.On = &struct {
			Time int64 `json:"dry_time"`
		}{int64(dry.Duration.Seconds())}
	}
	return d.command(ctx, "app_set_dryer_setting", p)
}
