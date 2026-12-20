package cloud_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
)

// A create answer with no Droplet id is no usable Droplet: nothing could delete it, so the caller must treat it as a lost answer.
func TestACreateAnswerWithNoDropletIDIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, `{"droplet":{"status":"new"}}`)
	}))
	defer server.Close()
	d := &cloud.DigitalOcean{Key: "k", Base: server.URL}
	if got, err := d.CreateDroplet(t.Context(), map[string]string{}); err == nil {
		t.Errorf("accepted a Droplet with id %d", got.ID)
	}
}

// The calls ask for the right things with the key as a bearer, and a refusal names the operation and the status: neither
// the key nor the reply's text is in an error.
func TestTheDigitalOceanCallsAskForTheRightThingsAndNoErrorHoldsTheKeyOrTheReply(t *testing.T) {
	var seen []string
	var created []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer sentinel-key" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /droplets":
			io.WriteString(w, `{"droplets":[{"id":7,"name":"example-ci","status":"active","size_slug":"s-1vcpu-1gb","created_at":"2026-12-20T10:00:00Z","region":{"slug":"ams3"}}]}`)
		case "GET /tags/example-ci":
			w.WriteHeader(http.StatusNotFound)
		case "POST /tags":
			created, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		case "GET /firewalls":
			io.WriteString(w, `{"firewalls":[{"id":"f1","name":"example-ci"},{"id":"f2","name":"other"}]}`)
		case "GET /sizes":
			io.WriteString(w, `{"sizes":[{"slug":"s-1vcpu-1gb","price_hourly":0.00893}]}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"message":"sentinel-reply-text for sentinel-key"}`)
		}
	}))
	defer server.Close()
	do := &cloud.DigitalOcean{Key: "sentinel-key", Base: server.URL}
	ctx := context.Background()

	droplets, err := do.Droplets(ctx, "example ci")
	if err != nil || len(droplets) != 1 || droplets[0].ID != 7 || droplets[0].Region.Slug != "ams3" {
		t.Fatalf("droplets %+v, %v", droplets, err)
	}
	if seen[0] != "GET /droplets?tag_name=example+ci&per_page=50" {
		t.Errorf("asked %q", seen[0])
	}
	if err := do.EnsureTag(ctx, "example-ci"); err != nil || !strings.Contains(string(created), `"example-ci"`) {
		t.Errorf("a missing tag is made: %v, %q", err, created)
	}
	if fw, err := do.Firewalls(ctx, "example-ci"); err != nil || len(fw) != 1 || fw[0].ID != "f1" {
		t.Errorf("firewalls %+v, %v", fw, err)
	}
	if size, err := do.Size(ctx, "s-1vcpu-1gb"); err != nil || size.PriceHourly != 0.00893 {
		t.Errorf("size %+v, %v", size, err)
	}

	_, err = do.Droplet(ctx, 9)
	var refused *cloud.Error
	if err == nil || !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
		t.Fatalf("a refused call is %v", err)
	}
	for _, leak := range []string{"sentinel-key", "sentinel-reply-text"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error %q holds %q", err, leak)
		}
	}
}
