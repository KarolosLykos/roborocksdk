package roborocksdk

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/karoloslykos/roborocksdk/floormap"
	"github.com/karoloslykos/roborocksdk/internal/wire"
)

// newVacuumAndDevice returns a fake vacuum and a Device connected to it.
func newVacuumAndDevice(t *testing.T) (*fakeVacuum, *Device) {
	t.Helper()
	v := newFakeVacuum(t, wire.V1)
	return v, newTestDevice(t, Account{}, WithAddress(v.listener.Addr().String()))
}

// commandTest is a command and the request it must send.
type commandTest struct {
	want string // "method params"
	run  func(context.Context, *Device) error
}

func testCommands(t *testing.T, tests []commandTest) {
	t.Helper()
	v, d := newVacuumAndDevice(t)
	ctx := testContext(t)
	for _, test := range tests {
		method, _, _ := strings.Cut(test.want, " ")
		v.setReplies(method, `["ok"]`)
		if err := test.run(ctx, d); err != nil {
			t.Errorf("%s: %v", test.want, err)
		}
		if got := v.takeRequests(); !reflect.DeepEqual(got, []string{test.want}) {
			t.Errorf("sent %q, want %q", got, test.want)
		}
	}
}

func TestControl(t *testing.T) {
	type c = context.Context
	testCommands(t, []commandTest{
		{`app_start []`, func(ctx c, d *Device) error { return d.Start(ctx) }},
		{`app_pause []`, func(ctx c, d *Device) error { return d.Pause(ctx) }},
		{`app_stop []`, func(ctx c, d *Device) error { return d.Stop(ctx) }},
		{`app_charge []`, func(ctx c, d *Device) error { return d.Dock(ctx) }},
		{`find_me []`, func(ctx c, d *Device) error { return d.Locate(ctx) }},
		{`app_spot []`, func(ctx c, d *Device) error { return d.CleanSpot(ctx) }},
		{`app_segment_clean [{"segments":[16,17],"repeat":2}]`, func(ctx c, d *Device) error {
			return d.CleanRooms(ctx, []int{16, 17}, 2)
		}},
		{`app_zoned_clean [[100,200,300,400,1]]`, func(ctx c, d *Device) error {
			return d.CleanZones(ctx, []Area{{floormap.Point{X: 300, Y: 200}, floormap.Point{X: 100, Y: 400}}}, 1)
		}},
		{`app_goto_target [25500,24000]`, func(ctx c, d *Device) error {
			return d.GoTo(ctx, floormap.Point{X: 25500, Y: 24000})
		}},
		{`app_rc_start []`, func(ctx c, d *Device) error { return d.StartRemoteControl(ctx) }},
		{`app_rc_move [{"velocity":0.2,"omega":-0.5,"duration":1500,"seqnum":1}]`, func(ctx c, d *Device) error {
			return d.Move(ctx, Move{Velocity: 0.2, Turn: -0.5, Duration: 1500 * time.Millisecond})
		}},
		{`app_rc_end []`, func(ctx c, d *Device) error { return d.StopRemoteControl(ctx) }},
	})
}

func TestInvalidCommandsAreNotSent(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	ctx := testContext(t)
	for name, err := range map[string]error{
		"no rooms":        d.CleanRooms(ctx, nil, 1),
		"no repeat":       d.CleanRooms(ctx, []int{1}, 0),
		"too many":        d.CleanRooms(ctx, []int{1}, 4),
		"no zones":        d.CleanZones(ctx, nil, 1),
		"zone repeat":     d.CleanZones(ctx, []Area{{To: floormap.Point{X: 1, Y: 1}}}, 9),
		"empty zone":      d.CleanZones(ctx, []Area{{To: floormap.Point{X: 5}}}, 1),
		"too fast":        d.Move(ctx, Move{Velocity: 1, Duration: time.Second}),
		"not a number":    d.Move(ctx, Move{Turn: math.NaN(), Duration: time.Second}),
		"without an end":  d.Move(ctx, Move{Velocity: 0.1}),
		"for a long time": d.Move(ctx, Move{Velocity: 0.1, Duration: time.Hour}),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if requests := v.takeRequests(); len(requests) > 0 {
		t.Errorf("sent %q", requests)
	}
}

func TestResume(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	for job, want := range map[string]string{
		"1": "app_start []", "2": "resume_zoned_clean []", "3": "resume_segment_clean []", "0": "",
	} {
		v.setReplies("get_status", `[{"state":10,"in_cleaning":`+job+`}]`)
		v.setReplies("resume_zoned_clean", `["ok"]`)
		v.setReplies("resume_segment_clean", `["ok"]`)
		err := d.Resume(testContext(t))
		requests := v.takeRequests()
		if want == "" {
			if !errors.Is(err, ErrNothingToResume) || len(requests) != 1 {
				t.Errorf("job %s: %q, %v", job, requests, err)
			}
		} else if err != nil || len(requests) != 2 || requests[1] != want {
			t.Errorf("job %s: %q, %v", job, requests, err)
		}
	}
}

func TestDockWaitsUntilStopped(t *testing.T) {
	defer func(delay time.Duration) { dockRetryDelay = delay }(dockRetryDelay)
	dockRetryDelay = time.Millisecond
	v, d := newVacuumAndDevice(t)

	const locked = `"error":{"code":-10003,"message":"action locked"}`
	v.setReplies("app_charge", locked, locked, `["ok"]`)
	if err := d.Dock(testContext(t)); err != nil || len(v.takeRequests()) != 3 {
		t.Errorf("err = %v", err)
	}
	v.setReplies("app_charge", locked)
	if err := d.Dock(testContext(t)); err == nil || len(v.takeRequests()) != 5 {
		t.Errorf("always locked: err = %v", err)
	}
	v.setReplies("app_charge", `"error":{"code":-1,"message":"other"}`)
	if err := d.Dock(testContext(t)); err == nil || len(v.takeRequests()) != 1 {
		t.Errorf("other error: err = %v", err)
	}
}

func TestRefusedCommand(t *testing.T) {
	v, d := newVacuumAndDevice(t)
	v.setReplies("app_stop", `["error"]`)
	if err := d.Stop(testContext(t)); err == nil || !strings.Contains(err.Error(), `answered "error"`) {
		t.Errorf("err = %v", err)
	}
	v.setReplies("app_stop", `[0]`) // some firmware
	if err := d.Stop(testContext(t)); err != nil {
		t.Errorf("err = %v", err)
	}
}
