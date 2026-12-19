package githubapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// perPage is GitHub's largest page.
const perPage = 100

// cachedReply is what a conditional read keeps: the ETag GitHub gave and the body it went with.
type cachedReply struct {
	etag string
	data []byte
}

// getCached reads path into out. It sends the kept ETag, and on a 304 (which GitHub does not count against the rate
// limit) decodes the kept body: a daemon that polls every half minute pays only for what changed. A token that rotated
// only loses the saving. out is decoded afresh each time, so a caller may change what it got.
func (c *Client) getCached(ctx context.Context, path string, out any) error {
	token, err := c.Token(ctx)
	if err != nil {
		return err
	}
	c.cacheMu.Lock()
	kept := c.cache[path]
	c.cacheMu.Unlock()
	r, err := c.exchange(ctx, "GET", path, token, kept.etag, nil)
	if err != nil {
		return err
	}
	data := r.data
	switch {
	case r.status == 304 && kept.data != nil:
		data = kept.data
	case r.status >= 300:
		return c.failure("GET", path, token, r)
	default:
		c.cacheMu.Lock()
		if c.cache == nil {
			c.cache = map[string]cachedReply{}
		}
		if r.etag != "" {
			c.cache[path] = cachedReply{etag: r.etag, data: data}
		} else {
			delete(c.cache, path)
		}
		c.cacheMu.Unlock()
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &APIError{Message: "GET " + strings.SplitN(path, "?", 2)[0] + ": the reply is not JSON", Malformed: true}
	}
	return nil
}

// getAll reads every page of a list, oldest page first, until one is not full.
func getAll[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	joiner := "?"
	if strings.Contains(path, "?") {
		joiner = "&"
	}
	var all []T
	for page := 1; ; page++ {
		var got []T
		if err := c.getCached(ctx, fmt.Sprintf("%s%sper_page=%d&page=%d", path, joiner, perPage, page), &got); err != nil {
			return nil, err
		}
		all = append(all, got...)
		if len(got) < perPage {
			return all, nil
		}
	}
}
