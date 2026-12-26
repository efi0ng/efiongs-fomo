package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
)

// get, list and put-dir with --token-file: a host that holds a job's token and no bucket key (a product box) reaches the
// job's own folder straight through the broker, with no session and no tailnet join of its own.

// tokenBroker connects with the token of the job file at path.
func tokenBroker(path string) (jobBroker, error) {
	var jf jobFile
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &jf) != nil || jf.Token == "" || jf.Broker == "" {
		return jobBroker{}, errors.New("the token file cannot be used")
	}
	job, _, _, err := jobOf(jf.Token)
	if err != nil {
		return jobBroker{}, err
	}
	nc, err := nats.Connect(jf.Broker, nats.Token(jf.Token), nats.CustomInboxPrefix("_INBOX_"+job), nats.Name("cistore-job"), nats.Timeout(jobtoken.ConnectLimit))
	if err != nil {
		return jobBroker{}, errors.New("the broker refused or did not answer the connection")
	}
	return jobBroker{job: job, nc: nc}, nil
}

func (a *app) getWithToken(tokenFile, key, dest, want string) error {
	b, err := tokenBroker(tokenFile)
	if err != nil {
		return err
	}
	defer b.nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), callLimit)
	defer cancel()
	r, err := b.call(ctx, "link", keyRequest{Method: linkGet, Key: key})
	if err != nil {
		return fmt.Errorf("get %s: %w", key, err)
	}
	return a.fetch(linkDownload(key, r.URL), key, dest, want)
}

// linkDownload is download through a signed link, which is never printed: an error holds no more than the status.
func linkDownload(key, url string) download {
	return func(ctx context.Context, w io.Writer) (string, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", "", errors.New("the link cannot be used")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", "", fmt.Errorf("get %s: no answer", key)
		}
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return "", "", fmt.Errorf("get %s: not found", key)
		case resp.StatusCode/100 != 2:
			return "", "", fmt.Errorf("get %s: refused (%d)", key, resp.StatusCode)
		}
		h := sha256.New()
		if _, err := io.Copy(io.MultiWriter(w, h), resp.Body); err != nil {
			return "", "", fmt.Errorf("get %s: the download broke off", key)
		}
		return hex.EncodeToString(h.Sum(nil)), resp.Header.Get("X-Amz-Meta-Sha256"), nil
	}
}

func (a *app) listWithToken(tokenFile, prefix string) error {
	b, err := tokenBroker(tokenFile)
	if err != nil {
		return err
	}
	defer b.nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), callLimit)
	defer cancel()
	r, err := b.call(ctx, "link", keyRequest{Method: linkList, Key: prefix})
	if err != nil {
		return fmt.Errorf("list %s: %w", prefix, err)
	}
	for _, o := range r.Objects {
		fmt.Fprintf(a.out, "%s\t%d\n", o.Key, o.Size)
	}
	return nil
}

func (a *app) putDirWithToken(tokenFile, prefix, folder string) error {
	b, err := tokenBroker(tokenFile)
	if err != nil {
		return err
	}
	defer b.nc.Close()
	return a.putEach(prefix, folder, func(key, file string) error {
		ctx, cancel := context.WithTimeout(context.Background(), callLimit)
		defer cancel()
		return b.put(ctx, http.DefaultClient, key, file)
	})
}
