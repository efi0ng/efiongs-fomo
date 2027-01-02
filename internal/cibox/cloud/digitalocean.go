// Package cloud is the calls to DigitalOcean, and nothing else: no decisions. An error names the operation and the
// status, never the key or the reply's text.
package cloud

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// DefaultBase is DigitalOcean's API address.
const DefaultBase = "https://api.digitalocean.com/v2"

// Droplet is the part of a Droplet the commands read.
type Droplet struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	SizeSlug  string `json:"size_slug"`
	CreatedAt string `json:"created_at"`
	Region    struct {
		Slug string `json:"slug"`
	} `json:"region"`
}

// Firewall is a firewall by id and name.
type Firewall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Size is a Droplet size with its hourly price.
type Size struct {
	Slug        string   `json:"slug"`
	PriceHourly float64  `json:"price_hourly"`
	Regions     []string `json:"regions"`
}

// Region is a place a Droplet may be made in.
type Region struct {
	Slug      string `json:"slug"`
	Available bool   `json:"available"`
}

// DigitalOcean is the API with an admin key.
type DigitalOcean struct {
	Key  string
	Base string // DefaultBase when empty
	HTTP *http.Client
}

// Error is a refused or failed call: the operation and the status, never the reply.
type Error struct {
	Op     string
	Status int // 0: no answer
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("digitalocean %s: no answer", e.Op)
	}
	return fmt.Sprintf("digitalocean %s: status %d", e.Op, e.Status)
}

func (d *DigitalOcean) do(ctx context.Context, method, path string, body, out any) error {
	op := method + " " + path
	if i := strings.IndexByte(op, '?'); i >= 0 {
		op = op[:i]
	}
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return &Error{Op: op}
		}
	}
	base := d.Base
	if base == "" {
		base = DefaultBase
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, &payload)
	if err != nil {
		return &Error{Op: op}
	}
	req.Header.Set("Authorization", "Bearer "+d.Key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := d.HTTP
	if client == nil {
		client = &http.Client{Timeout: time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return &Error{Op: op}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return &Error{Op: op, Status: resp.StatusCode}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return &Error{Op: op + " (unreadable reply)", Status: resp.StatusCode}
	}
	return nil
}

// Droplets are the Droplets with the tag.
func (d *DigitalOcean) Droplets(ctx context.Context, tag string) ([]Droplet, error) {
	var out struct {
		Droplets []Droplet `json:"droplets"`
	}
	err := d.do(ctx, http.MethodGet, "/droplets?tag_name="+url.QueryEscape(tag)+"&per_page=50", nil, &out)
	return out.Droplets, err
}

// Droplet is one Droplet by id.
func (d *DigitalOcean) Droplet(ctx context.Context, id int64) (Droplet, error) {
	var out struct {
		Droplet Droplet `json:"droplet"`
	}
	err := d.do(ctx, http.MethodGet, fmt.Sprintf("/droplets/%d", id), nil, &out)
	return out.Droplet, err
}

// CreateDroplet makes a Droplet from a request body.
func (d *DigitalOcean) CreateDroplet(ctx context.Context, body any) (Droplet, error) {
	var out struct {
		Droplet Droplet `json:"droplet"`
	}
	err := d.do(ctx, http.MethodPost, "/droplets", body, &out)
	if err == nil && out.Droplet.ID == 0 { // a Droplet may exist that nothing can name: the caller treats it as a lost answer
		err = errors.New("DigitalOcean's answer to the create call has no Droplet id")
	}
	return out.Droplet, err
}

// KeyName is the account's name for the ssh key EnsureKey registers.
const KeyName = "fomo-no-private-half"

// EnsureKey is the id of the account's ssh key that every new Droplet names: a Droplet made with no key gets a root password, which
// DigitalOcean emails. Nothing signs in with it (Tailscale SSH does), so its private half is dropped here, unwritten.
func (d *DigitalOcean) EnsureKey(ctx context.Context) (int64, error) {
	type key struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var have struct {
		Keys []key `json:"ssh_keys"`
	}
	if err := d.do(ctx, http.MethodGet, "/account/keys?per_page=200", nil, &have); err != nil {
		return 0, err
	}
	for _, k := range have.Keys {
		if k.Name == KeyName {
			return k.ID, nil
		}
	}
	public, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		return 0, err
	}
	line, err := ssh.NewPublicKey(public)
	if err != nil {
		return 0, err
	}
	var made struct {
		Key key `json:"ssh_key"`
	}
	err = d.do(ctx, http.MethodPost, "/account/keys", map[string]string{"name": KeyName, "public_key": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(line)))}, &made)
	if err == nil && made.Key.ID == 0 {
		err = errors.New("DigitalOcean's answer to the new ssh key has no id")
	}
	return made.Key.ID, err
}

// DeleteDroplet deletes one Droplet by id.
func (d *DigitalOcean) DeleteDroplet(ctx context.Context, id int64) error {
	return d.do(ctx, http.MethodDelete, fmt.Sprintf("/droplets/%d", id), nil, nil)
}

// EnsureTag makes the tag when it is not there: a firewall can only follow a tag that exists, and must be there before the Droplet boots.
func (d *DigitalOcean) EnsureTag(ctx context.Context, name string) error {
	err := d.do(ctx, http.MethodGet, "/tags/"+url.PathEscape(name), nil, nil)
	var refused *Error
	if err == nil || !errors.As(err, &refused) || refused.Status != http.StatusNotFound {
		return err
	}
	return d.do(ctx, http.MethodPost, "/tags", map[string]string{"name": name}, nil)
}

// Firewalls are the firewalls with the name.
func (d *DigitalOcean) Firewalls(ctx context.Context, name string) ([]Firewall, error) {
	var out struct {
		Firewalls []Firewall `json:"firewalls"`
	}
	if err := d.do(ctx, http.MethodGet, "/firewalls?per_page=200", nil, &out); err != nil {
		return nil, err
	}
	var found []Firewall
	for _, f := range out.Firewalls {
		if f.Name == name {
			found = append(found, f)
		}
	}
	return found, nil
}

// CreateFirewall makes a firewall from a request body.
func (d *DigitalOcean) CreateFirewall(ctx context.Context, body any) (Firewall, error) {
	var out struct {
		Firewall Firewall `json:"firewall"`
	}
	err := d.do(ctx, http.MethodPost, "/firewalls", body, &out)
	return out.Firewall, err
}

// DeleteFirewall deletes a firewall by id.
func (d *DigitalOcean) DeleteFirewall(ctx context.Context, id string) error {
	return d.do(ctx, http.MethodDelete, "/firewalls/"+url.PathEscape(id), nil, nil)
}

// Size is the size with the slug.
func (d *DigitalOcean) Size(ctx context.Context, slug string) (Size, error) {
	var out struct {
		Sizes []Size `json:"sizes"`
	}
	if err := d.do(ctx, http.MethodGet, "/sizes?per_page=200", nil, &out); err != nil {
		return Size{}, err
	}
	for _, s := range out.Sizes {
		if s.Slug == slug {
			return s, nil
		}
	}
	return Size{}, fmt.Errorf("digitalocean has no size %q", slug)
}

// Regions are the regions.
func (d *DigitalOcean) Regions(ctx context.Context) ([]Region, error) {
	var out struct {
		Regions []Region `json:"regions"`
	}
	err := d.do(ctx, http.MethodGet, "/regions?per_page=200", nil, &out)
	return out.Regions, err
}
