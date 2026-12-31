package roborocksdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testEmail = "user@example.com"

var testRRIOT = RRIOT{User: "rr-user", Secret: "rr-secret", HMACKey: "rr-hmac", Key: "rr-key"}

// fakeCloud serves the login and device APIs.
func fakeCloud(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	reply := func(w http.ResponseWriter, code int, data any) {
		json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": "message", "data": data})
	}
	var clientID string
	mux.HandleFunc("POST /api/v1/getUrlByEmail", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("email") != testEmail {
			reply(w, 200, map[string]any{"url": server.URL, "country": nil, "countrycode": nil})
			return
		}
		reply(w, 200, map[string]any{"url": server.URL, "country": "GR", "countrycode": 30})
	})
	mux.HandleFunc("POST /api/v4/email/code/send", func(w http.ResponseWriter, r *http.Request) {
		clientID = r.Header.Get("header_clientid")
		if clientID == "" || r.PostFormValue("email") != testEmail || r.PostFormValue("type") != "login" {
			t.Errorf("unexpected code request: %v %v", r.Header, r.PostForm)
		}
		reply(w, 200, nil)
	})
	mux.HandleFunc("POST /api/v3/key/sign", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]string{"k": "signed " + r.FormValue("s")})
	})
	mux.HandleFunc("GET /api/v3/app/agreement/latest", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]int{"majorVersion": 15, "minorVersion": 2})
	})
	mux.HandleFunc("POST /api/v4/auth/email/login/code", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("code") != "123456" {
			reply(w, 2018, nil)
			return
		}
		if r.Header.Get("x-mercy-k") != "signed "+r.Header.Get("x-mercy-ks") || r.Header.Get("header_clientid") != clientID ||
			r.PostFormValue("country") != "GR" || r.PostFormValue("countryCode") != "30" || r.PostFormValue("majorVersion") != "15" {
			t.Errorf("unexpected login: %v %v", r.Header, r.PostForm)
		}
		rriot := testRRIOT
		rriot.Endpoints = Endpoints{API: server.URL, MQTT: "ssl://mqtt.example.com:8883"}
		reply(w, 200, map[string]any{"token": "the-token", "rriot": rriot})
	})
	mux.HandleFunc("GET /api/v1/getHomeDetail", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "the-token" {
			reply(w, 2010, nil)
			return
		}
		reply(w, 200, map[string]any{"rrHomeId": 42})
	})
	mux.HandleFunc("GET /v3/user/homes/42", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), `Hawk id="rr-user",s="rr-secret",ts="`) {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"success":true,"result":{"id":42,"name":"Home",
			"products":[{"id":"p1","name":"Roborock S7","model":"roborock.vacuum.a15"}],
			"devices":[{"duid":"d1","name":"Robbie","localKey":"0123456789abcdef","productId":"p1","pv":"1.0","fv":"02.1","online":true}],
			"receivedDevices":[{"duid":"d2","name":"Shared","localKey":"k","productId":"?","pv":"B01"}],
			"rooms":[{"id":1001,"name":"Kitchen"}]}}`)
	})
	return server
}

func TestLoginAndHome(t *testing.T) {
	ctx := context.Background()
	client := NewClient(WithBaseURL(fakeCloud(t).URL))
	challenge, err := client.RequestCode(ctx, testEmail)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Login(ctx, challenge, "000000"); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("wrong code: err = %v, want ErrInvalidCode", err)
	}
	account, err := client.Login(ctx, challenge, " 123456\n")
	if err != nil {
		t.Fatal(err)
	}

	// Accounts must survive being stored.
	data, err := json.Marshal(account)
	if err != nil {
		t.Fatal(err)
	}
	var stored Account
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	home, err := client.Home(ctx, &stored)
	if err != nil {
		t.Fatal(err)
	}
	if home.ID != 42 || len(home.Devices) != 2 || len(home.Rooms) != 1 {
		t.Fatalf("home = %+v", home)
	}
	want := DeviceInfo{
		ID: "d1", Name: "Robbie", Model: "roborock.vacuum.a15", Product: "Roborock S7",
		LocalKey: "0123456789abcdef", Protocol: "1.0", Firmware: "02.1", Online: true,
	}
	if home.Devices[0] != want {
		t.Errorf("device = %#v", home.Devices[0])
	}
	if home.Devices[1].Supported() {
		t.Error("B01 device is reported as supported")
	}
	if _, err := NewDevice(account, home.Devices[1]); !errors.Is(err, ErrUnsupportedDevice) {
		t.Errorf("NewDevice: err = %v, want ErrUnsupportedDevice", err)
	}

	stored.Token = "expired"
	if _, err := client.Home(ctx, &stored); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expired token: err = %v, want ErrUnauthorized", err)
	}
}

func TestRequestCodeUnknownAccount(t *testing.T) {
	client := NewClient(WithBaseURL(fakeCloud(t).URL))
	if _, err := client.RequestCode(context.Background(), "other@example.com"); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("err = %v, want ErrAccountNotFound", err)
	}
}

func TestErrorsDoNotContainEmail(t *testing.T) {
	client := NewClient(WithBaseURL("http://127.0.0.1:1"))
	_, err := client.RequestCode(context.Background(), testEmail)
	if err == nil || strings.Contains(err.Error(), "example.com") {
		t.Errorf("err = %v", err)
	}
}

func TestSecretsAreNotPrinted(t *testing.T) {
	account := Account{Email: testEmail, Token: "the-token", RRIOT: testRRIOT}
	device := DeviceInfo{Name: "Robbie", LocalKey: "the-key"}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		out := fmt.Sprintf(format+format+format+format, account, &account, account.RRIOT, device)
		for _, secret := range []string{"the-token", "rr-secret", "rr-hmac", "the-key"} {
			if strings.Contains(out, secret) {
				t.Errorf("%s prints %q: %s", format, secret, out)
			}
		}
	}
}
