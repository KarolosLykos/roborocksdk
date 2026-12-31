package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/karoloslykos/roborocksdk"
	"github.com/karoloslykos/roborocksdk/internal/app"
	"github.com/karoloslykos/roborocksdk/internal/fakevacuum"
)

type fixture struct {
	t      *testing.T
	vacuum *fakevacuum.Vacuum
	ran    []string // routines
}

// setup stores a login for a fake vacuum and cloud.
func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, vacuum: fakevacuum.New(t)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user/scene/device/d1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":[{"id":5,"name":"After dinner","enabled":true}]}`)
	})
	mux.HandleFunc("POST /user/scene/{id}/execute", func(w http.ResponseWriter, r *http.Request) {
		f.ran = append(f.ran, r.PathValue("id"))
		fmt.Fprint(w, `{"success":true}`)
	})
	cloud := httptest.NewServer(mux)
	t.Cleanup(cloud.Close)

	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "state.json"))
	session := app.Session{
		Account: &roborocksdk.Account{RRIOT: roborocksdk.RRIOT{Endpoints: roborocksdk.Endpoints{API: cloud.URL}}},
		Home: &roborocksdk.Home{
			Devices: []roborocksdk.DeviceInfo{{ID: "d1", Name: "Robbie", Product: "Qrevo", LocalKey: fakevacuum.LocalKey, Protocol: "1.0"}},
			Rooms:   []roborocksdk.Room{{ID: 1001, Name: "Kitchen"}, {ID: 1002, Name: "Living room"}},
		},
		Addresses: map[string]string{"d1": f.vacuum.Address()},
	}
	if err := session.Save(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) run(args ...string) (string, error) {
	f.t.Helper()
	root := New("v1.2.3")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs(args)
	err := root.ExecuteContext(f.t.Context())
	return out.String(), err
}

func TestCommandsSent(t *testing.T) {
	f := setup(t)
	for args, want := range map[string]string{
		"start":                       `app_start []`,
		"pause":                       `app_pause []`,
		"resume":                      `app_start []`,
		"stop":                        `app_stop []`,
		"dock":                        `app_charge []`,
		"spot":                        `app_spot []`,
		"locate":                      `find_me []`,
		"goto|25500,24000":            `app_goto_target [25500,24000]`,
		"clean|kitchen|Living Room":   `app_segment_clean [{"segments":[16,17],"repeat":1}]`,
		"clean|17|--repeat|2":         `app_segment_clean [{"segments":[17],"repeat":2}]`,
		"clean|--zone|1,2,30,40":      `app_zoned_clean [[1,2,30,40,1]]`,
		"empty":                       `app_start_collect_dust []`,
		"empty|--stop":                `app_stop_collect_dust []`,
		"wash":                        `app_start_wash []`,
		"dry|--stop":                  `app_set_dryer_status {"status":0}`,
		"set|fan-speed|turbo":         `set_custom_mode [103]`,
		"floors|use|1":                `load_multi_map [1]`,
		"schedules|disable|17":        `upd_timer ["17","off"]`,
		"schedules|delete|17|--yes":   `del_timer ["17"]`,
		"consumables|reset|filter|-y": `reset_consumable ["filter_work_time"]`,
		"call|set_led_status|[0]":     `set_led_status [0]`,
	} {
		out, err := f.run(strings.Split(args, "|")...)
		if got := f.vacuum.TakeCommands(); err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("%s sent %q, %v; want %q\n%s", args, got, err, want, out)
		}
	}
}

func TestInvalidArguments(t *testing.T) {
	f := setup(t)
	for _, args := range []string{
		"clean", "clean|attic", "clean|kitchen|--zone|1,2,3,4", "clean|--zone|1,2,3", "clean|kitchen|--repeat|7", "goto|5",
		"goto|a,b", "set|fan-speed|loud", "set|colour|red", "floors|use|x", "consumables|reset|wheel|-y", "call|x|{",
		"status|-o|xml", "status|-d|other", "start|now", "routines|run|x", "history|map|x",
	} {
		if out, err := f.run(strings.Split(args, "|")...); err == nil {
			t.Errorf("%s: no error\n%s", args, out)
		}
	}
	if got := f.vacuum.TakeCommands(); len(got) > 0 {
		t.Errorf("sent %q", got)
	}
}

func TestOutput(t *testing.T) {
	f := setup(t)
	for args, wants := range map[string][]string{
		"status":      {"Robbie", "cleaning", "87%", "whole floor", "12.3 m² in 13m", "balanced"},
		"settings":    {"fan-speed", "22:00-08:00"},
		"rooms":       {"16", "Kitchen", "Living room"},
		"floors":      {"Home", "yes"},
		"consumables": {"main brush", "94%", "176 uses"},
		"history":     {"78 cleanings", "1797685973", "68.2 m²", "completed"},
		"schedules":   {"1700000000000", "30 9 * * 1", "on"},
		"routines":    {"After dinner"},
		"devices":     {"Robbie", "Qrevo", "d1"},
		"--version":   {"v1.2.3"},
	} {
		out, err := f.run(args)
		if err != nil {
			t.Errorf("%s: %v", args, err)
		}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("%s: no %q in\n%s", args, want, out)
			}
		}
		if args == "--version" {
			continue
		}
		out, err = f.run(args, "-o", "json")
		if err != nil || !json.Valid([]byte(out)) {
			t.Errorf("%s as JSON: %v\n%s", args, err, out)
		}
		if strings.Contains(out, fakevacuum.LocalKey) {
			t.Errorf("%s outputs the key", args)
		}
	}
}

func TestRunRoutine(t *testing.T) {
	f := setup(t)
	if out, err := f.run("routines", "run", "after dinner"); err != nil || !slices.Equal(f.ran, []string{"5"}) {
		t.Errorf("ran %q, %v\n%s", f.ran, err, out)
	}
}

func TestConfirmation(t *testing.T) {
	f := setup(t)
	defer func(old func() bool) { isInteractive = old }(isInteractive)
	isInteractive = func() bool { return false }
	if _, err := f.run("consumables", "reset", "filter"); err == nil || len(f.vacuum.TakeCommands()) > 0 {
		t.Errorf("without a terminal: %v", err)
	}
	isInteractive = func() bool { return true }
	if _, err := f.run("consumables", "reset", "filter"); err != nil || len(f.vacuum.TakeCommands()) != 1 {
		t.Errorf("after answering yes: %v", err)
	}
}

func TestNotLoggedIn(t *testing.T) {
	f := setup(t)
	if _, err := f.run("logout"); err != nil {
		t.Fatal(err)
	}
	_, err := f.run("status")
	if err == nil || !strings.Contains(Explain(err), "roborockctl login") {
		t.Errorf("err = %v", err)
	}
}

func TestLogin(t *testing.T) {
	t.Setenv("ROBOROCK_STATE", filepath.Join(t.TempDir(), "state.json"))
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	for pattern, reply := range map[string]string{
		"POST /api/v1/getUrlByEmail":         `{"code":200,"data":{"url":"` + server.URL + `","country":"GR","countrycode":30}}`,
		"POST /api/v4/email/code/send":       `{"code":200}`,
		"POST /api/v3/key/sign":              `{"code":200,"data":{"k":"signed"}}`,
		"GET /api/v3/app/agreement/latest":   `{"code":200,"data":{"majorVersion":1,"minorVersion":0}}`,
		"POST /api/v4/auth/email/login/code": `{"code":200,"data":{"token":"t","rriot":{"u":"u","s":"s","h":"h","k":"k","r":{"a":"` + server.URL + `"}}}}`,
		"GET /api/v1/getHomeDetail":          `{"code":200,"data":{"rrHomeId":42}}`,
		"GET /v3/user/homes/42":              `{"success":true,"result":{"devices":[{"duid":"d1","name":"Robbie","pv":"1.0"}]}}`,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, reply) })
	}
	root := newRoot("dev", roborocksdk.NewClient(roborocksdk.WithBaseURL(server.URL)))
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader("user@example.com\n123456\n"))
	root.SetArgs([]string{"login"})
	if err := root.ExecuteContext(t.Context()); err != nil || !strings.Contains(out.String(), "Robbie") {
		t.Errorf("login: %v\n%s", err, out.String())
	}
	if s, err := app.Load(); err != nil || s.Account.Token != "t" {
		t.Errorf("stored %v, %v", s, err)
	}
}
