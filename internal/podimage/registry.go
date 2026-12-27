package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The choices for a tag the workflow is about to build.
const (
	Push = "push" // the registry does not hold the tag
	Skip = "skip" // it does: a tag is never overwritten
)

const manifestTypes = "application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json, " +
	"application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json"

// Registry is the container registry the images are pushed to.
type Registry struct {
	Base, User, Token string
	Client            *http.Client
}

// Choose asks for the tag. Only a clear "it is there" or "it is not" decides; everything else is an error, so that nothing is
// pushed over a tag the answer hid.
func (r Registry) Choose(ctx context.Context, repo, tag string) (string, error) {
	status, body, err := r.manifest(ctx, repo, tag)
	if err != nil {
		return "", err
	}
	if status == http.StatusOK {
		return Skip, nil
	}
	var said struct{ Errors []struct{ Code string } }
	unknown := json.Unmarshal(body, &said) == nil && slices.ContainsFunc(said.Errors, func(e struct{ Code string }) bool {
		return e.Code == "MANIFEST_UNKNOWN" || e.Code == "NAME_UNKNOWN"
	})
	if status == http.StatusNotFound && unknown {
		return Push, nil
	}
	return "", fmt.Errorf("the registry's answer for %s:%s is unclear: status %d: %.200s", repo, tag, status, strings.TrimSpace(string(body)))
}

// Size is the bytes a pull of the tag fetches: the config and the compressed layers its manifest lists.
func (r Registry) Size(ctx context.Context, repo, tag string) (int64, error) {
	status, body, err := r.manifest(ctx, repo, tag)
	if err != nil {
		return 0, err
	}
	var m struct {
		Config struct{ Size int64 }
		Layers []struct{ Size int64 }
	}
	if status != http.StatusOK || json.Unmarshal(body, &m) != nil || len(m.Layers) == 0 {
		return 0, fmt.Errorf("no image manifest for %s:%s: status %d", repo, tag, status)
	}
	n := m.Config.Size
	for _, l := range m.Layers {
		n += l.Size
	}
	return n, nil
}

func (r Registry) manifest(ctx context.Context, repo, tag string) (int, []byte, error) {
	query := url.Values{"service": {"ghcr.io"}, "scope": {"repository:" + repo + ":pull"}}
	status, body, err := r.get(ctx, "/token?"+query.Encode(), func(q *http.Request) { q.SetBasicAuth(r.User, r.Token) })
	if err != nil {
		return 0, nil, err
	}
	var t struct{ Token string }
	if status != http.StatusOK || json.Unmarshal(body, &t) != nil || t.Token == "" {
		return 0, nil, fmt.Errorf("the registry gave no token for %s: status %d: %.200s", repo, status, strings.TrimSpace(string(body)))
	}
	return r.get(ctx, "/v2/"+repo+"/manifests/"+tag, func(q *http.Request) {
		q.Header.Set("Authorization", "Bearer "+t.Token)
		q.Header.Set("Accept", manifestTypes)
	})
}

func (r Registry) get(ctx context.Context, path string, sign func(*http.Request)) (int, []byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Base+path, nil)
	if err != nil {
		return 0, nil, err
	}
	sign(q)
	a, err := r.Client.Do(q)
	if err != nil {
		return 0, nil, err
	}
	defer a.Body.Close()
	body, err := io.ReadAll(io.LimitReader(a.Body, 1<<20))
	return a.StatusCode, body, err
}
