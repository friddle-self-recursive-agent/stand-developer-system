package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/friddle-self-recursive-agent/stand-developer-system/connectors/onedev"
)

func TestOneDevRemote(t *testing.T) {
	t.Setenv("STAND_CA_FILE", "")
	t.Setenv("STAND_TOKEN_FILE", "")
	t.Setenv("STAND_TOKEN", "fixture")
	t.Setenv("STAND_REMOTE_OPS", "onedev-project-get")
	t.Setenv("ONEDEV_CHANNEL", "http")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/~api/projects/23" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.Write([]byte("{\"id\":23}"))
	}))
	defer upstream.Close()
	t.Setenv("ONEDEV_URL", upstream.URL)
	t.Setenv("ONEDEV_TOKEN", "test-only")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	peer := httptest.NewServer(handler(cfg))
	defer peer.Close()
	t.Setenv("STAND_ENDPOINT", peer.URL)
	reply, err := onedev.InvokeSimple("onedev-project-get", onedev.Params{ID: 23})
	if err != nil || string(reply) != "{\"id\":23}" {
		t.Fatal(string(reply), err)
	}
	if _, err := onedev.InvokeConfig(context.Background(), "http", "onedev-build-get", onedev.Params{BuildNumber: 1}); err == nil {
		t.Fatal("unlisted operation accepted")
	}
}
