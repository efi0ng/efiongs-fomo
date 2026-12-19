package githubapp

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const stubToken = "ghs_stubtoken0123456789"

// seen is one request the stub received.
type seen struct {
	Method, Target, Auth, IfNoneMatch string
	Body                              map[string]any
}

// stub is a local GitHub: it records every request and answers the ones the tests route.
type stub struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	log    []seen
	routes map[string]func(w http.ResponseWriter, body map[string]any)
}

func newStub(t *testing.T) *stub {
	s := &stub{t: t, routes: map[string]func(http.ResponseWriter, map[string]any){}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			json.Unmarshal(raw, &body)
		}
		s.mu.Lock()
		s.log = append(s.log, seen{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("If-None-Match"), body})
		route := s.routes[r.Method+" "+r.URL.Path]
		s.mu.Unlock()
		if route == nil {
			http.Error(w, "no route "+r.Method+" "+r.URL.Path, 404)
			return
		}
		route(w, body)
	}))
	t.Cleanup(s.srv.Close)
	s.json("GET /repos/o/r/installation", 200, map[string]any{"id": 7})
	s.route("POST /app/installations/7/access_tokens", func(w http.ResponseWriter, _ map[string]any) {
		json.NewEncoder(w).Encode(map[string]any{"token": stubToken, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	})
	return s
}

func (s *stub) route(key string, f func(http.ResponseWriter, map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[key] = f
}

func (s *stub) json(key string, status int, v any) {
	s.route(key, func(w http.ResponseWriter, _ map[string]any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	})
}

// requests are those after the token handshake, as "METHOD target".
func (s *stub) requests() []seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []seen
	for _, r := range s.log {
		if r.Target != "/repos/o/r/installation" && r.Target != "/app/installations/7/access_tokens" {
			out = append(out, r)
		}
	}
	return out
}

func (s *stub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.log)
}

// writeKey makes an RSA key file (PKCS#1, or PKCS#8 when pkcs8) and returns its path and public key.
func writeKey(t *testing.T, pkcs8 bool) (string, *rsa.PublicKey) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}
	if pkcs8 {
		der, _ := x509.MarshalPKCS8PrivateKey(key)
		block = &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	}
	path := filepath.Join(t.TempDir(), "app.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, &key.PublicKey
}

func (s *stub) client(t *testing.T, perms Permissions) *Client {
	keyFile, _ := writeKey(t, false)
	return &Client{ClientID: "Iv1.fake", KeyFile: keyFile, Repo: "o/r", Permissions: perms, BaseURL: s.srv.URL}
}
