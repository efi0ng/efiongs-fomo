// Package harness reads what a headless harness prints: the model's usage from its JSON event stream, the line that
// says why it failed, and a running meter of the model's spend.
package harness

import (
	"encoding/json"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// Usage is one finished assistant message's tokens and the harness's own price for them.
type Usage struct {
	Input, Output int
	Cost          float64
	Tokens        [prices.Kinds]int64 // by kind, for a harness whose cost is priced here
}

type event struct {
	Type    string `json:"type"`
	Message *struct {
		Role  string `json:"role"`
		Usage *struct {
			Input      *int `json:"input"`
			Output     *int `json:"output"`
			CacheRead  int  `json:"cacheRead"`
			CacheWrite int  `json:"cacheWrite"`
			Cost       *struct {
				Total *float64 `json:"total"`
			} `json:"cost"`
		} `json:"usage"`
	} `json:"message"`
}

// UsageOf is the usage of one line of the stream when it ends an assistant message, else false. A message missing any
// field counts for none.
func UsageOf(line string) (Usage, bool) {
	var e event
	if json.Unmarshal([]byte(line), &e) != nil || e.Type != "message_end" || e.Message == nil || e.Message.Role != "assistant" {
		return Usage{}, false
	}
	u := e.Message.Usage
	if u == nil || u.Input == nil || u.Output == nil || u.Cost == nil || u.Cost.Total == nil {
		return Usage{}, false
	}
	return Usage{Input: *u.Input + u.CacheRead + u.CacheWrite, Output: *u.Output, Cost: *u.Cost.Total}, true
}

// FailureLine is the line that says why a command failed: the first line that starts with an error word (a warning
// after it is no cause), else the last line that is not a JSON event, else the last line, else "no output".
func FailureLine(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	pick := ""
	for _, l := range lines {
		if strings.HasPrefix(l, "Error") || strings.HasPrefix(l, "npm error") || strings.HasPrefix(l, "npm ERR") {
			pick = l
			break
		}
	}
	for i := len(lines) - 1; pick == "" && i >= 0; i-- {
		if !strings.HasPrefix(lines[i], "{") {
			pick = lines[i]
		}
	}
	if pick == "" && len(lines) > 0 {
		pick = lines[len(lines)-1]
	}
	if pick == "" {
		pick = "no output"
	}
	return short(pick)
}

// short is a line cut to 300 bytes.
func short(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}

// ErrorCodeIn is whether a line of the stream is an error event (`error` or `response.failed`) that carries code, as
// its own `error.code` or the failed response's. A user or tool message that merely holds the text is no error event.
func ErrorCodeIn(out, code string) bool {
	for _, l := range strings.Split(out, "\n") {
		var e struct {
			Type  string `json:"type"`
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
			Response *struct {
				Error *struct {
					Code string `json:"code"`
				} `json:"error"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(l)), &e) != nil || (e.Type != "error" && e.Type != "response.failed") {
			continue
		}
		if e.Error != nil && e.Error.Code == code || e.Response != nil && e.Response.Error != nil && e.Response.Error.Code == code {
			return true
		}
	}
	return false
}
