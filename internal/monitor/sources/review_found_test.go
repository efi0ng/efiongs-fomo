package sources_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The review of the branch found these (VRL-1285); each held a bug this branch fixed.


type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRepeatedProviderCursorStopsTheReading(t *testing.T) {
	calls := 0
	d := sources.ProviderDeps{
		Now: time.Now,
		Secrets: func() (map[string]string, error) {
			return map[string]string{"RUNPOD_KEY": "fixture"}, nil
		},
		HTTP: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls++
			if calls > 3 {
				return nil, errors.New("fixture request limit")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(
				`{"pods":[],"pagination":{"hasNextPage":true,"nextCursor":"same"}}`))}, nil
		})},
	}
	if _, err := sources.ReadMachines(d, "runpod"); err == nil || calls > 3 {
		t.Errorf("repeated cursor did not stop the reading: requests=%d error=%v", calls, err)
	}
}
