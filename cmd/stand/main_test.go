package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/friddle-self-recursive-agent/stand-developer-system/connectors/standclient"
)

func TestStandalone(t *testing.T) {
	h := handler(config{token: "private-value"})
	for path, want := range map[string]string{"/": "stand.js", "/stand.js": "stand.json", "/stand.css": ".cc-app", "/stand.json": systemName, "/healthz": "", "/readyz": ""} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code/100 != 2 || !strings.Contains(rr.Body.String(), want) || strings.Contains(rr.Body.String(), "private-value") {
			t.Fatalf("%s: status=%d missing %q", path, rr.Code, want)
		}
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/version", nil))
	if rr.Code != 503 {
		t.Fatalf("no upstream: %d", rr.Code)
	}
}
func TestPodCalls(t *testing.T) {
	t.Setenv("STAND_CA_FILE", "")
	t.Setenv("STAND_TOKEN_FILE", "")
	t.Setenv("STAND_TOKEN", "test-token")
	var n atomic.Int32
	op := "peer-read"
	srv := httptest.NewServer(handler(config{token: "test-token", remote: []string{op}, invoke: func(_ context.Context, name string, b json.RawMessage, remote bool) ([]byte, error) {
		n.Add(1)
		if !remote || name != op {
			t.Error("incorrect dispatch")
		}
		if string(b) != "{}" {
			return nil, errors.New("private provider detail")
		}
		return []byte("ok"), nil
	}}))
	defer srv.Close()
	t.Setenv("STAND_ENDPOINT", srv.URL)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"invoke"}, strings.NewReader(`{"op":"`+op+`","payload":{}}`), &out); err != nil || out.String() != "{\"ok\":true,\"result\":\"ok\"}\n" {
		t.Fatal(err, out.String())
	}
	for _, tc := range []struct {
		token, op, body string
		code            int
	}{
		{"", op, "{}", 401}, {"Bearer wrong", op, "{}", 401}, {"Bearer test-token", "unlisted", "{}", 403},
		{"Bearer test-token", op, "{}{}", 400}, {"Bearer test-token", op, "null", 400}, {"Bearer test-token", op, `{"fake":1}`, 502},
	} {
		req, _ := http.NewRequest("POST", srv.URL+"/ops/"+tc.op, strings.NewReader(tc.body))
		req.Header.Set("Authorization", tc.token)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.code || bytes.Contains(b, []byte("private provider detail")) {
			t.Fatalf("got %d: %s", resp.StatusCode, b)
		}
	}
	if n.Load() != 2 {
		t.Fatalf("unexpected executions: %d", n.Load())
	}
}
func TestNoReplayOrRedirect(t *testing.T) {
	t.Setenv("STAND_CA_FILE", "")
	t.Setenv("STAND_TOKEN_FILE", "")
	t.Setenv("STAND_TOKEN", "test-token")
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Redirect(w, r, "/repeat", 307)
	}))
	defer srv.Close()
	if _, err := standclient.Call(context.Background(), srv.URL, ops[0], []byte("{}")); err == nil || n.Load() != 1 {
		t.Fatal("redirect followed or operation replayed")
	}
}
func TestCoreAPI(t *testing.T) {
	var n atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.RequestURI() != "/v1/"+apiRoots[0]+"?q=1" || r.Header.Get("Cookie") != "session=test" || r.Header.Get("X-Core-Subject") != "" {
			t.Error("incorrect upstream request")
		}
		w.WriteHeader(409)
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	h := handler(config{core: u, token: "not-an-upstream-token"})
	for _, tc := range []struct {
		path, origin string
		code         int
	}{
		{"/v1/" + apiRoots[0] + "?q=1", "", 409}, {"/v1/not-in-this-domain", "", 404}, {"/v1/" + apiRoots[0], "https://other.example", 403},
	} {
		req := httptest.NewRequest("POST", tc.path, nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Cookie", "session=test")
		req.Header.Set("X-Core-Subject", "untrusted")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != tc.code {
			t.Fatalf("%s: %d", tc.path, rr.Code)
		}
	}
	if n.Load() != 1 {
		t.Fatal("unexpected calls")
	}
}
