// Command stand serves this workbench and runs the same connector locally or through a Service.
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/friddle-self-recursive-agent/stand-developer-system/connectors/standclient"
)

//go:embed public/*
var ui embed.FS

const maxPayload = 2 << 20

type result = standclient.Result

type invokeFunc func(context.Context, string, json.RawMessage, bool) ([]byte, error)
type config struct {
	listen, token, cert, key string
	core                     *url.URL
	links                    map[string]string
	remote                   []string
	invoke                   invokeFunc
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func failure(w http.ResponseWriter, code int, message string) {
	respond(w, code, result{Error: message})
}

func decode(data []byte, dst any) error {
	if len(data) == 0 || data[0] != '{' {
		return errors.New("expected a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("invalid JSON object")
	}
	return nil
}
func loadConfig() (config, error) {
	var c config
	c.listen = os.Getenv("STAND_LISTEN")
	if c.listen == "" {
		c.listen = defaultListen
	}
	c.links = make(map[string]string)
	for _, name := range []string{"core", "developer", "deploy", "user"} {
		if raw := os.Getenv("STAND_" + strings.ToUpper(name) + "_PUBLIC_URL"); raw != "" {
			u, err := standclient.Endpoint(raw)
			if err != nil {
				return c, fmt.Errorf("%s public URL: %w", name, err)
			}
			c.links[name] = u.String()
		}
	}
	var err error
	if raw := os.Getenv("STAND_CORE_URL"); raw != "" {
		if c.core, err = standclient.Endpoint(raw); err != nil {
			return c, fmt.Errorf("STAND_CORE_URL: %w", err)
		}
	}
	c.cert, c.key = os.Getenv("STAND_TLS_CERT"), os.Getenv("STAND_TLS_KEY")
	if c.token, err = standclient.TokenFromEnv(); err != nil {
		return c, err
	}
	if err = configure(&c); err != nil {
		return c, err
	}
	if (c.cert == "") != (c.key == "") {
		return c, errors.New("configure both TLS certificate and key")
	}
	if list := os.Getenv("STAND_REMOTE_OPS"); list != "" {
		if c.token == "" {
			return c, errors.New("remote operations require a token")
		}
		for _, name := range strings.Split(list, ",") {
			op := strings.TrimSpace(name)
			if !slices.Contains(remoteOps, op) {
				return c, fmt.Errorf("not a remote operation: %q", op)
			}
			if !slices.Contains(c.remote, op) {
				c.remote = append(c.remote, op)
			}
		}
	}
	return c, nil
}

func (c config) operation(w http.ResponseWriter, r *http.Request) {
	if c.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.token)) != 1 {
		failure(w, 401, "authorization required")
		return
	}
	op := r.PathValue("op")
	if !slices.Contains(c.remote, op) {
		failure(w, 403, "operation not enabled")
		return
	}
	payload, err := standclient.ReadBody(r.Body, maxPayload)
	if err != nil || !json.Valid(payload) || payload[0] != '{' {
		failure(w, 400, "invalid request body")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), standclient.Timeout)
	defer cancel()
	out, err := c.invoke(ctx, op, payload, true)
	if errors.Is(err, errParams) {
		failure(w, 400, "invalid operation parameters")
		return
	}
	if err != nil || len(out) > standclient.MaxResult {
		failure(w, 502, "operation failed")
		return
	}
	respond(w, 200, success(out))
}

var errParams = errors.New("invalid operation parameters")

func success(data []byte) result {
	if !json.Valid(data) {
		data, _ = json.Marshal(string(data))
	}
	return result{OK: true, Result: data}
}

// Keep session and authority at the configured Core. RPC tokens never authorize browser traffic.
func coreAPI(target *url.URL) http.Handler {
	if target == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { failure(w, 503, "尚未配置共享 Core 服务") })
	}
	proxy := httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Header = make(http.Header)
			for _, key := range []string{"Cookie", "Authorization", "Content-Type", "Accept", "X-CSRF-Token", "If-Match", "Idempotency-Key"} {
				if value := p.In.Header.Get(key); value != "" {
					p.Out.Header.Set(key, value)
				}
			}
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { failure(w, 502, "shared Core unavailable") },
		ModifyResponse: func(res *http.Response) error {
			if res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != "" {
				return errors.New("upstream redirect blocked")
			}
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		root := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/v1/"), "/", 2)[0]
		parts := strings.Split(r.URL.Path, "/")
		if !slices.Contains(apiRoots, root) || slices.Contains(parts, "..") || slices.Contains(parts, ".") || strings.Contains(r.URL.Path, "\\") {
			failure(w, 404, "not a workbench API")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if !slices.Contains([]string{"POST", "PUT", "PATCH", "DELETE"}, r.Method) {
				failure(w, 405, "unsupported method")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := standclient.Endpoint(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					failure(w, 403, "origin mismatch")
					return
				}
			}
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			failure(w, 403, "cross-site request")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func handler(c config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /stand.json", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"system": systemName, "coreConfigured": c.core != nil, "links": c.links, "ops": ops, "remote": c.remote})
	})
	mux.HandleFunc("POST /ops/{op}", c.operation)
	mux.Handle("/v1/", coreAPI(c.core))
	for _, name := range []string{"index.html", "stand.js", "stand.css"} {
		path := "/" + name
		if name == "index.html" {
			path = "/{$}"
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'self'")
			http.ServeFileFS(w, r, ui, "public/"+name)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func serve(ctx context.Context, c config) error {
	listener, err := net.Listen("tcp", c.listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	if len(c.remote) > 0 && c.cert == "" && !listener.Addr().(*net.TCPAddr).IP.IsLoopback() && os.Getenv("STAND_TRUSTED_HTTP") != "1" {
		return errors.New("remote operations require TLS or a trusted service mesh")
	}
	srv := &http.Server{Handler: handler(c), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: standclient.Timeout + time.Minute, IdleTimeout: 60 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	}()
	protocol := "http"
	if c.cert != "" {
		protocol = "https"
	}
	log.Printf("%s listening at %s://%s", systemName, protocol, listener.Addr())
	if c.cert != "" {
		err = srv.ServeTLS(listener, c.cert, c.key)
	} else {
		err = srv.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		<-done
		return nil
	}
	return err
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		args = []string{"serve"}
	}
	enc := json.NewEncoder(stdout)
	switch args[0] {
	case "help", "--help", "-h":
		_, err := fmt.Fprintln(stdout, systemName+" [serve | ops | invoke [OP]]\nRead a JSON payload or {op,payload} from stdin. STAND_ENDPOINT selects a peer instead of local execution.")
		return err
	case "ops":
		return enc.Encode(map[string]any{"system": systemName, "ops": ops, "remoteSupported": remoteOps})
	case "serve":
		if len(args) > 1 {
			return errors.New("serve takes configuration from environment variables")
		}
		c, err := loadConfig()
		if err != nil {
			return err
		}
		return serve(ctx, c)
	case "invoke":
		data, err := standclient.ReadBody(stdin, maxPayload)
		if err != nil {
			return err
		}
		var input struct {
			Op      string
			Payload json.RawMessage
		}
		if len(args) == 2 {
			input.Op = args[1]
			input.Payload = data
		} else if len(args) != 1 || decode(data, &input) != nil {
			return errParams
		}
		if os.Getenv("STAND_ENDPOINT") == "" && !slices.Contains(ops, input.Op) {
			return errors.New("unknown operation")
		}
		if len(input.Payload) == 0 {
			input.Payload = json.RawMessage("{}")
		}
		if !json.Valid(input.Payload) || input.Payload[0] != '{' {
			return errParams
		}
		if addr := os.Getenv("STAND_ENDPOINT"); addr != "" {
			reply, err := standclient.Call(ctx, addr, input.Op, input.Payload)
			if err != nil {
				return err
			}
			return enc.Encode(reply)
		}
		c, err := loadConfig()
		if err != nil {
			return err
		}
		out, err := c.invoke(ctx, input.Op, input.Payload, false)
		if err != nil {
			return err
		}
		return enc.Encode(success(out))
	default:
		return errors.New("expected serve, ops or invoke")
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if len(os.Args) > 1 && os.Args[1] == "invoke" {
			_ = json.NewEncoder(os.Stdout).Encode(result{Error: err.Error()})
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}
