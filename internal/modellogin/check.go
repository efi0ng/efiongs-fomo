package modellogin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAIURL is the Responses endpoint the ChatGPT token is for.
const OpenAIURL = "https://api.openai.com/v1/responses"

// LimitCode is OpenAI's code for the plan's limit, as a 429's error or a stream's `response.failed`.
const LimitCode = "subscription_sharing_usage_limit_exceeded"

// CheckTimeout bounds the one tiny answer.
const CheckTimeout = 60 * time.Second

// Verdict is OpenAI's answer to the check.
type Verdict int

// The verdicts; any other end of the check is an error that names OpenAI's code and message.
const (
	Working Verdict = iota // the stream ended in response.completed
	Refused                // HTTP 401: the token is not accepted
	Limit                  // the plan's limit: a 429 or a failed stream with LimitCode
)

// Check puts one tiny question to model with the token, as OpenAI's token-sharing page asks: `store` false, `stream`
// true, `input` a list and no `max_output_tokens` (which it refuses with HTTP 400). Only the stream's
// `response.completed` is success. The token is in the request header only; no error carries it.
func Check(ctx context.Context, hc *http.Client, url, model, token string) (Verdict, error) {
	body, err := json.Marshal(map[string]any{"model": model, "input": []map[string]string{{"role": "user", "content": "Reply with: ok"}},
		"store": false, "stream": true})
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return 0, fmt.Errorf("the OpenAI check could not be made (%s)", scrubbed(err.Error(), token))
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return 0, fmt.Errorf("OpenAI did not answer the subscription check (%s)", scrubbed(err.Error(), token))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return readStream(resp.Body, token)
	}
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	code, message := openAIError(string(text), token)
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return Refused, nil
	case resp.StatusCode == http.StatusTooManyRequests && code == LimitCode:
		return Limit, nil
	}
	return 0, fmt.Errorf("OpenAI refused the subscription check with HTTP %d%s", resp.StatusCode, said(code, message))
}

func readStream(body io.Reader, token string) (Verdict, error) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		var ev struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.completed":
			return Working, nil
		case "response.failed", "error":
			code, message := openAIError(data, token)
			if code == LimitCode {
				return Limit, nil
			}
			return 0, fmt.Errorf("OpenAI failed the subscription check%s", said(code, message))
		}
	}
	return 0, fmt.Errorf("OpenAI's answer to the subscription check ended before it completed")
}

// openAIError is the code and message of an error body or a `response.failed` event, the message cut short and any copy
// of the token replaced; either may be "".
func openAIError(text, token string) (code, message string) {
	var v struct {
		Error    *errBody `json:"error"`
		Detail   string   `json:"detail"`
		Response *struct {
			Error *errBody `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(text), &v) != nil {
		return "", ""
	}
	e := v.Error
	if e == nil && v.Response != nil {
		e = v.Response.Error
	}
	message = v.Detail
	if e != nil {
		code = e.Code
		if e.Message != "" {
			message = e.Message
		}
	}
	code, message = scrubbed(code, token), scrubbed(strings.Join(strings.Fields(message), " "), token)
	if len(message) > 300 {
		message = message[:300]
	}
	return code, message
}

type errBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func scrubbed(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "<token>")
}

func said(code, message string) string {
	var words []string
	for _, w := range []string{code, message} {
		if w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return ""
	}
	return " (" + strings.Join(words, ": ") + ")"
}
