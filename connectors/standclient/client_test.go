package standclient

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivatePeerCA(t *testing.T) {
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Header.Get("Authorization") != "Bearer from-file" || r.URL.Path != "/ops/test" {
			t.Error("unexpected peer request")
		}
		io.WriteString(w, `{"ok":true,"result":42}`)
	}))
	defer peer.Close()
	dir := t.TempDir()
	tokenFile, caFile := filepath.Join(dir, "token"), filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(tokenFile, []byte("from-file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAND_TOKEN_FILE", tokenFile)
	t.Setenv("STAND_TOKEN", "unused")
	t.Setenv("STAND_CA_FILE", caFile)
	call := func() (Result, error) { return Call(context.Background(), peer.URL, "test", []byte("{}")) }
	if _, err := call(); err == nil {
		t.Fatal("missing CA must prevent the request")
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: peer.Certificate().Raw})
	if err := os.WriteFile(caFile, ca, 0600); err != nil {
		t.Fatal(err)
	}
	if reply, err := call(); err != nil || string(reply.Result) != "42" {
		t.Fatal("could not verify peer", err)
	}
}
