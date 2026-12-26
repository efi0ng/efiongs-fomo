package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/nats-io/nats.go"
)

// jobBroker is one job's own connection to the broker: what it asks goes on the job's subjects, and serve answers for
// the job's folder only.
type jobBroker struct {
	job string
	nc  *nats.Conn
}

// call asks one question on the job's subject and returns serve's reply.
func (b jobBroker) call(ctx context.Context, what string, body any) (reply, error) {
	var r reply
	data, _ := json.Marshal(body)
	msg, err := b.nc.RequestWithContext(ctx, "cistore.job."+b.job+"."+what, data)
	if err != nil {
		return r, errors.New("the broker did not answer the " + what + " request in time")
	}
	if json.Unmarshal(msg.Data, &r) != nil {
		return r, errors.New("the broker's answer is not usable")
	}
	if !r.OK {
		return r, refusedError{"refused: " + r.Error}
	}
	return r, nil
}

// put uploads one file through a link serve signs for it, then announces it. The link is never printed or logged.
func (b jobBroker) put(ctx context.Context, client *http.Client, key, file string) error {
	f, err := openRegular(file)
	if err != nil {
		return err
	}
	defer f.Close()
	sha, err := f.sha256()
	if err != nil {
		return err
	}
	r, err := b.call(ctx, "link", keyRequest{Key: key, SHA256: sha, MD5: f.md5})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, r.URL, f)
	if err != nil {
		return errors.New("the link cannot be used")
	}
	req.ContentLength = f.size
	req.Header.Set("X-Amz-Meta-Sha256", sha) // both headers are signed into the link: the object is what the job declared
	req.Header.Set("Content-MD5", f.md5)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the upload took longer than %s", callLimit)
		}
		return errors.New("the upload failed: no answer")
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the upload was refused (%d)", resp.StatusCode)
	}
	if _, err := b.call(ctx, "written", writtenEvent{Key: key, SHA256: sha, Size: f.size}); err != nil {
		return errors.New("uploaded, but the written event failed: " + err.Error())
	}
	return nil
}
