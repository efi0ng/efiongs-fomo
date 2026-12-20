package tsauth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

// A key is single-use, ephemeral, pre-approved and tagged, expiring when asked, and made with the token the client's
// login gave; the client's one tag is read from the token's reply, and no error holds a secret or the reply's text.
func TestAKeyIsSingleUseEphemeralAndTaggedAndNoErrorHoldsASecret(t *testing.T) {
	var keyBody map[string]any
	refuse := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/oauth/token":
			r.ParseForm()
			if r.Form.Get("client_id") != "id" || r.Form.Get("client_secret") != "sentinel-secret" || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("token form %v", r.Form)
			}
			if refuse {
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, "sentinel-reply-text sentinel-secret")
				return
			}
			io.WriteString(w, `{"access_token":"tok","tags":"tag:box"}`)
		case "/api/v2/tailnet/-/keys":
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("authorization %q", r.Header.Get("Authorization"))
			}
			json.NewDecoder(r.Body).Decode(&keyBody)
			io.WriteString(w, `{"key":"tskey-new"}`)
		}
	}))
	defer server.Close()
	api := &tsauth.API{Base: server.URL, HTTP: server.Client(), Creds: func() (string, string, error) { return "id", "sentinel-secret", nil }}
	key, err := api.NewKey(context.Background(), "tag:box", "example box", 10*time.Minute)
	if err != nil || key != "tskey-new" {
		t.Fatalf("key %q, %v", key, err)
	}
	create := keyBody["capabilities"].(map[string]any)["devices"].(map[string]any)["create"].(map[string]any)
	if create["reusable"] != false || create["ephemeral"] != true || create["preauthorized"] != true || create["tags"].([]any)[0] != "tag:box" || keyBody["expirySeconds"] != float64(600) {
		t.Errorf("the key request is %v", keyBody)
	}
	tok, _ := api.Token(context.Background())
	if tag, err := tok.OneTag(); err != nil || tag != "tag:box" {
		t.Errorf("the one tag is %q, %v", tag, err)
	}
	if _, err := (tsauth.Token{Tags: []string{"tag:a", "tag:b"}}).OneTag(); err == nil {
		t.Error("two tags are accepted as one")
	}
	refuse = true
	if _, err := api.NewKey(context.Background(), "tag:box", "x", time.Minute); err == nil || strings.Contains(err.Error(), "sentinel") {
		t.Errorf("a refused token is %v", err)
	}
}
