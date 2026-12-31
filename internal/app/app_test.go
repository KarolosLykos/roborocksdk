package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/fakevacuum"
)

func testSession(t *testing.T) (*fakevacuum.Vacuum, *Session) {
	t.Helper()
	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "sub", "state.json"))
	v := fakevacuum.New(t)
	s := &Session{
		Account: &roborocksdk.Account{Token: "secret"},
		Home: &roborocksdk.Home{
			Devices: []roborocksdk.DeviceInfo{
				{ID: "d1", Name: "Robbie", LocalKey: fakevacuum.LocalKey, Protocol: "1.0"},
				{ID: "d2", Name: "Washer", Protocol: "A01"},
			},
			Rooms: []roborocksdk.Room{{ID: 1001, Name: "Kitchen"}, {ID: 1002, Name: "Hall"}},
		},
		Addresses: map[string]string{"d1": v.Address()},
	}
	return v, s
}

func open(t *testing.T, s *Session) *roborocksdk.Device {
	t.Helper()
	info, err := s.Find("")
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Open(info)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestSession(t *testing.T) {
	_, s := testSession(t)
	if _, err := Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("load without a login: %v", err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	path, _ := StatePath()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("state file: %v, %v", info.Mode(), err)
	}
	loaded, err := Load()
	if err != nil || loaded.Account.Token != "secret" || len(loaded.Home.Devices) != 2 {
		t.Errorf("loaded %+v, %v", loaded, err)
	}

	// The address is added to what is stored now, not to what was loaded.
	stale := *s
	stale.Addresses = nil
	stale.Account = &roborocksdk.Account{Token: "old"}
	d := open(t, s)
	if err := stale.RememberAddress(d); err != nil {
		t.Fatal(err)
	}
	if loaded, _ = Load(); loaded.Account.Token != "secret" || loaded.Addresses["d1"] != s.Addresses["d1"] {
		t.Errorf("after remembering the address: %+v", loaded)
	}

	if err := errors.Join(Clear(), Clear()); err != nil {
		t.Error(err)
	}
	if _, err := Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("load after clearing: %v", err)
	}
}

func TestFind(t *testing.T) {
	_, s := testSession(t)
	for _, name := range []string{"", "d1", "robbie"} {
		if d, err := s.Find(name); err != nil || d.ID != "d1" {
			t.Errorf("%q = %v, %v", name, d, err)
		}
	}
	if _, err := s.Find("washer"); err == nil {
		t.Error("found an unsupported device")
	}
	s.Home.Devices[1].Protocol = "1.0"
	if _, err := s.Find(""); err == nil || !strings.Contains(err.Error(), "Robbie, Washer") {
		t.Errorf("several: %v", err)
	}
	s.Home = nil
	if _, err := s.Find(""); err == nil {
		t.Error("found a device without a home")
	}
}

func TestMatchRooms(t *testing.T) {
	rooms := []roborocksdk.FloorRoom{{ID: 16, Name: "Kitchen"}, {ID: 17, Name: "Hall"}, {ID: 18, Name: "hall"}}
	if ids, err := MatchRooms(rooms, []string{"kitchen", "18"}); err != nil || !slices.Equal(ids, []int{16, 18}) {
		t.Errorf("ids = %v, %v", ids, err)
	}
	for _, name := range []string{"hall", "attic", ""} {
		if ids, err := MatchRooms(rooms, []string{name}); err == nil {
			t.Errorf("%q = %v", name, ids)
		}
	}
}

func TestSettings(t *testing.T) {
	v, s := testSession(t)
	d := open(t, s)
	values, err := ReadSettings(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, value := range values {
		got = append(got, value.Name+"="+value.Value)
	}
	want := strings.Fields(`clean-type=vacuum-and-mop fan-speed=balanced water-flow=high volume=90 child-lock=off
		status-light=on obstacle-avoidance=on do-not-disturb=22:00-08:00 off-peak-charging=off auto-empty=normal
		empty-power=smart wash-mode=balanced wash-interval=25m auto-dry=2h`)
	if !slices.Equal(got, want) { // the status has no mop route
		t.Errorf("settings =\n%s\nwant\n%s", got, want)
	}

	v.TakeRequests()
	for change, want := range map[string]string{
		"clean-type vacuum":          `set_clean_motor_mode [{"fan_power":102,"water_box_mode":200,"mop_mode":300}]`,
		"fan-speed Max+":             `set_custom_mode [108]`,
		"water-flow 235":             `set_water_box_custom_mode [235]`,
		"mop-route deep":             `set_mop_mode [301]`,
		"volume 40%":                 `change_sound_volume [40]`,
		"child-lock on":              `set_child_lock_status {"lock_status":1}`,
		"do-not-disturb 23:00-07:30": `set_dnd_timer [23,0,7,30]`,
		"do-not-disturb off":         `close_dnd_timer []`,
		"auto-empty frequent":        `set_dust_collection_switch_status {"status":2}`,
		"wash-interval smart":        `set_smart_wash_params {"smart_wash":1,"wash_interval":1500}`,
		"wash-interval 15m":          `set_smart_wash_params {"smart_wash":0,"wash_interval":900}`,
		"auto-dry off":               `app_set_dryer_setting {"status":0}`,
		"auto-dry on":                `app_set_dryer_setting {"status":1}`,
		"auto-dry 3h":                `app_set_dryer_setting {"status":1,"on":{"dry_time":10800}}`,
	} {
		name, value, _ := strings.Cut(change, " ")
		setting, err := FindSetting(name)
		if err == nil {
			err = setting.Set(t.Context(), d, value)
		}
		if got := v.TakeCommands(); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("%s sent %q, %v; want %q", change, got, err, want)
		}
	}
	for _, setting := range Settings() {
		if err := setting.Set(t.Context(), d, "nonsense"); err == nil {
			t.Errorf("%s accepts nonsense", setting.Name)
		}
	}
	if got := v.TakeCommands(); len(got) > 0 {
		t.Errorf("nonsense sent %q", got)
	}
	if _, err := FindSetting("colour"); err == nil {
		t.Error("found an unknown setting")
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0m", 25 * time.Minute: "25m", 2 * time.Hour: "2h", 74*time.Minute + 12*time.Second: "1h14m", 59*time.Minute + 45*time.Second: "1h",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
}
