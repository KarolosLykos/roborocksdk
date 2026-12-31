package roborocksdk

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoutines(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), `Hawk id="rr-user"`) {
			t.Errorf("%s: Authorization = %q", r.URL, r.Header.Get("Authorization"))
		}
		mux.ServeHTTP(w, r)
	}))
	defer server.Close()
	mux.HandleFunc("GET /user/scene/device/d1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":[{"id":5,"name":"After dinner","enabled":true,"type":"WORKFLOW"}]}`)
	})
	mux.HandleFunc("POST /user/scene/5/execute", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":null}`)
	})
	mux.HandleFunc("POST /user/scene/6/execute", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":false,"code":404,"msg":"no such scene"}`)
	})
	account := &Account{RRIOT: testRRIOT}
	account.RRIOT.Endpoints.API = server.URL

	client := NewClient()
	routines, err := client.Routines(t.Context(), account, "d1")
	if err != nil || len(routines) != 1 || routines[0] != (Routine{5, "After dinner", true}) {
		t.Errorf("routines = %+v, %v", routines, err)
	}
	if err := client.RunRoutine(t.Context(), account, 5); err != nil {
		t.Errorf("run: %v", err)
	}
	if e, ok := errors.AsType[*APIError](client.RunRoutine(t.Context(), account, 6)); !ok || e.Message != "no such scene" {
		t.Errorf("run unknown: %v", e)
	}
}
