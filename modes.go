package roborocksdk

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// FanSpeed is a suction level. Not every vacuum supports all of them.
type FanSpeed int

// The suction levels.
const (
	FanQuiet    FanSpeed = 101
	FanBalanced FanSpeed = 102
	FanTurbo    FanSpeed = 103
	FanMax      FanSpeed = 104
	// FanOff is for mopping only. Vacuums that can't do that use it for their
	// gentlest suction.
	FanOff FanSpeed = 105
	// FanCustom uses the level set for each room in the Roborock app.
	FanCustom  FanSpeed = 106
	FanMaxPlus FanSpeed = 108
	// FanSmart lets the vacuum decide.
	FanSmart FanSpeed = 110
)

var fanSpeedNames = map[FanSpeed]string{
	FanQuiet: "quiet", FanBalanced: "balanced", FanTurbo: "turbo", FanMax: "max",
	FanOff: "off", FanCustom: "custom", FanMaxPlus: "max+", FanSmart: "smart",
}

func (s FanSpeed) String() string { return nameOf(fanSpeedNames, s, "level") }

// FanSpeeds returns the known levels, from weak to strong.
func FanSpeeds() []FanSpeed {
	return []FanSpeed{FanOff, FanQuiet, FanBalanced, FanTurbo, FanMax, FanMaxPlus, FanCustom, FanSmart}
}

// ParseFanSpeed returns the level with the given name, as returned by its
// String method, or number.
func ParseFanSpeed(name string) (FanSpeed, error) { return parseName(FanSpeeds(), name, "fan speed") }

// WaterFlow is how wet the vacuum mops. Not every vacuum supports all levels.
// Some have a slider instead, with the values 221 to 250.
type WaterFlow int

// The water levels.
const (
	WaterOff    WaterFlow = 200
	WaterLow    WaterFlow = 201
	WaterMedium WaterFlow = 202
	WaterHigh   WaterFlow = 203
	// WaterCustom uses the level set for each room in the Roborock app.
	WaterCustom WaterFlow = 204
	// WaterManual is for a flow set as a percentage in the Roborock app.
	WaterManual  WaterFlow = 207
	WaterExtreme WaterFlow = 208
	// WaterSmart lets the vacuum decide.
	WaterSmart WaterFlow = 209
)

var waterFlowNames = map[WaterFlow]string{
	WaterOff: "off", WaterLow: "low", WaterMedium: "medium", WaterHigh: "high",
	WaterCustom: "custom", WaterManual: "manual", WaterExtreme: "extreme", WaterSmart: "smart",
}

func (f WaterFlow) String() string { return nameOf(waterFlowNames, f, "level") }

// WaterFlows returns the known levels, from dry to wet.
func WaterFlows() []WaterFlow {
	return []WaterFlow{WaterOff, WaterLow, WaterMedium, WaterHigh, WaterExtreme, WaterManual, WaterCustom, WaterSmart}
}

// ParseWaterFlow returns the level with the given name, as returned by its
// String method, or number.
func ParseWaterFlow(name string) (WaterFlow, error) {
	return parseName(WaterFlows(), name, "water flow")
}

// MopRoute is how closely the vacuum mops. Not every vacuum supports all of them.
type MopRoute int

// The mopping routes.
const (
	RouteStandard MopRoute = 300
	RouteDeep     MopRoute = 301
	// RouteCustom uses the route set for each room in the Roborock app.
	RouteCustom   MopRoute = 302
	RouteDeepPlus MopRoute = 303
	RouteFast     MopRoute = 304
	// RouteSmart lets the vacuum decide.
	RouteSmart MopRoute = 306
)

var mopRouteNames = map[MopRoute]string{
	RouteFast: "fast", RouteStandard: "standard", RouteDeep: "deep", RouteDeepPlus: "deep+",
	RouteCustom: "custom", RouteSmart: "smart",
}

func (r MopRoute) String() string { return nameOf(mopRouteNames, r, "route") }

// MopRoutes returns the known routes, from fast to thorough.
func MopRoutes() []MopRoute {
	return []MopRoute{RouteFast, RouteStandard, RouteDeep, RouteDeepPlus, RouteCustom, RouteSmart}
}

// ParseMopRoute returns the route with the given name, as returned by its
// String method, or number.
func ParseMopRoute(name string) (MopRoute, error) { return parseName(MopRoutes(), name, "mop route") }

// SetFanSpeed sets the suction level.
func (d *Device) SetFanSpeed(ctx context.Context, speed FanSpeed) error {
	return d.command(ctx, "set_custom_mode", []FanSpeed{speed})
}

// SetWaterFlow sets how wet to mop.
func (d *Device) SetWaterFlow(ctx context.Context, flow WaterFlow) error {
	return d.command(ctx, "set_water_box_custom_mode", []WaterFlow{flow})
}

// SetMopRoute sets how closely to mop.
func (d *Device) SetMopRoute(ctx context.Context, route MopRoute) error {
	return d.command(ctx, "set_mop_mode", []MopRoute{route})
}

// CleanMode is a combination of settings to clean with.
type CleanMode struct {
	Fan   FanSpeed
	Water WaterFlow
	Route MopRoute
}

// SetCleanMode changes all three settings at once.
func (d *Device) SetCleanMode(ctx context.Context, mode CleanMode) error {
	type motors struct {
		Fan   FanSpeed  `json:"fan_power"`
		Water WaterFlow `json:"water_box_mode"`
		Route MopRoute  `json:"mop_mode"`
	}
	return d.command(ctx, "set_clean_motor_mode", []motors{{mode.Fan, mode.Water, mode.Route}})
}

// CleanType is whether to vacuum, to mop, or both.
type CleanType int

// The types of cleaning.
const (
	VacuumAndMop CleanType = iota
	VacuumOnly
	MopOnly
)

var cleanTypeNames = map[CleanType]string{VacuumAndMop: "vacuum-and-mop", VacuumOnly: "vacuum", MopOnly: "mop"}

func (t CleanType) String() string { return nameOf(cleanTypeNames, t, "type") }

// CleanTypes returns the types of cleaning.
func CleanTypes() []CleanType { return []CleanType{VacuumOnly, VacuumAndMop, MopOnly} }

// ParseCleanType returns the type with the given name, as returned by its
// String method.
func ParseCleanType(name string) (CleanType, error) {
	for _, t := range CleanTypes() {
		if strings.EqualFold(name, t.String()) {
			return t, nil
		}
	}
	return 0, unknownName(CleanTypes(), name, "type of cleaning")
}

// Mode returns average settings for the type of cleaning.
func (t CleanType) Mode() CleanMode {
	switch t {
	case VacuumOnly:
		return CleanMode{FanBalanced, WaterOff, RouteStandard}
	case MopOnly:
		return CleanMode{FanOff, WaterMedium, RouteStandard}
	default:
		return CleanMode{FanBalanced, WaterMedium, RouteStandard}
	}
}

func parseName[T interface {
	~int
	fmt.Stringer
}](values []T, name, kind string) (T, error) {
	i := slices.IndexFunc(values, func(v T) bool { return strings.EqualFold(v.String(), name) })
	if i >= 0 {
		return values[i], nil
	}
	if n, err := strconv.Atoi(name); err == nil {
		return T(n), nil
	}
	return 0, unknownName(values, name, kind)
}

func unknownName[T fmt.Stringer](values []T, name, kind string) error {
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.String()
	}
	return fmt.Errorf("roborocksdk: unknown %s %q; known are %s", kind, name, strings.Join(names, ", "))
}
