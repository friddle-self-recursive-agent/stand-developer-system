// Package standclient sends a single authenticated connector request to another Stand.
package standclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const MaxResult = 16 << 20
const Timeout = 11 * time.Minute

type Result struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func ReadBody(r io.Reader, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit+1)))
	if err != nil || len(b) > limit {
		return nil, errors.New("invalid or oversized body")
	}
	return bytes.TrimSpace(b), nil
}

func Endpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("expected an HTTP(S) origin without credentials, query or path")
	}
	u.Path = ""
	return u, nil
}

func TokenFromEnv() (string, error) {
	if f := os.Getenv("STAND_TOKEN_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", errors.New("cannot read STAND_TOKEN_FILE")
		}
		if len(bytes.TrimSpace(b)) == 0 {
			return "", errors.New("empty STAND_TOKEN_FILE")
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(os.Getenv("STAND_TOKEN")), nil
}

var opName = regexp.MustCompile("^[a-z][a-z0-9-]{0,99}$")

// Call sends at most one request. A timeout never replays a write or falls back to local execution.
func Call(ctx context.Context, rawURL, op string, payload []byte) (Result, error) {
	if !opName.MatchString(op) {
		return Result{}, errors.New("invalid operation name")
	}
	u, err := Endpoint(rawURL)
	if err != nil {
		return Result{}, err
	}
	if u.Scheme != "https" && u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() && os.Getenv("STAND_TRUSTED_HTTP") != "1" {
		return Result{}, errors.New("remote calls require HTTPS or a trusted service mesh")
	}
	token, err := TokenFromEnv()
	if err != nil || token == "" {
		return Result{}, errors.New("remote calls require STAND_TOKEN_FILE or STAND_TOKEN")
	}
	u.Path = "/ops/" + op
	req, err := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Trust the peer's private CA without installing it globally or disabling DNS verification.
	if path := os.Getenv("STAND_CA_FILE"); path != "" {
		if u.Scheme != "https" {
			return Result{}, errors.New("STAND_CA_FILE requires HTTPS")
		}
		roots := x509.NewCertPool()
		certs, err := os.ReadFile(path)
		if err != nil || !roots.AppendCertsFromPEM(certs) {
			return Result{}, errors.New("cannot load STAND_CA_FILE")
		}
		transport := &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		}
		defer transport.CloseIdleConnections()
		client.Transport = transport
	}
	res, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return Result{}, fmt.Errorf("remote operation returned HTTP %d", res.StatusCode)
	}
	b, err := ReadBody(res.Body, MaxResult+1024)
	if err != nil {
		return Result{}, err
	}
	var reply Result
	if json.Unmarshal(b, &reply) != nil || !reply.OK || len(reply.Result) == 0 {
		return Result{}, errors.New("invalid or unsuccessful response")
	}
	return reply, nil
}

// Invoke is the adapter for connectors with a typed parameter struct.
func Invoke(ctx context.Context, op string, params any) ([]byte, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	reply, err := Call(ctx, os.Getenv("STAND_ENDPOINT"), op, b)
	if err != nil {
		return nil, err
	}
	if reply.Result[0] == '"' {
		var text string
		if err := json.Unmarshal(reply.Result, &text); err != nil {
			return nil, err
		}
		return []byte(text), nil
	}
	return reply.Result, nil
}
