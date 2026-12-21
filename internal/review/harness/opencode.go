package harness

import (
	"encoding/json"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// openCodeLimit is the `error.type` OpenCode gives the ChatGPT plan's limit.
const openCodeLimit = "provider.chatgpt-limit"

type openCodeReader struct{}

func (openCodeReader) Name() string          { return OpenCode }
func (openCodeReader) Strict() bool          { return true }
func (openCodeReader) Limit(out string) bool { return openCodeErrorType(out, openCodeLimit) }
func (openCodeReader) Failure(out string) string {
	msg := ""
	for _, l := range strings.Split(out, "\n") {
		if e, ok := openCodeError(l); ok && e.Message != "" {
			msg = e.Message
		}
	}
	if msg == "" {
		return FailureLine(out)
	}
	return short(msg)
}

type openCodeErr struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// openCodeError is the error of a line that is an `error` event, and false for anything else: a `retry` event, a tool's
// output or a message that holds the same text is no error event.
func openCodeError(line string) (openCodeErr, bool) {
	var e struct {
		Type  string       `json:"type"`
		Error *openCodeErr `json:"error"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &e) != nil || e.Type != "error" || e.Error == nil {
		return openCodeErr{}, false
	}
	return *e.Error, true
}

func openCodeErrorType(out, typ string) bool {
	for _, l := range strings.Split(out, "\n") {
		if e, ok := openCodeError(l); ok && e.Type == typ {
			return true
		}
	}
	return false
}

// Step reads a `step_finish` line: its tokens, and OpenCode's own cost (0 on a ChatGPT login). A line with a token count
// missing or not a whole number is unreadable, never counted as none.
func (openCodeReader) Step(line string) (Usage, Step) {
	var e struct {
		Type string `json:"type"`
		Part *struct {
			Cost   *float64 `json:"cost"`
			Tokens *struct {
				Input     *int `json:"input"`
				Output    *int `json:"output"`
				Reasoning *int `json:"reasoning"`
				Cache     *struct {
					Read  *int `json:"read"`
					Write *int `json:"write"`
				} `json:"cache"`
			} `json:"tokens"`
		} `json:"part"`
	}
	trimmed := strings.TrimSpace(line)
	if json.Unmarshal([]byte(trimmed), &e) != nil {
		// a step line cut short or damaged would drop its spend silently
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(trimmed), &head) == nil && head.Type == "step_finish" ||
			strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, `"type":"step_finish"`) {
			return Usage{}, StepUnreadable
		}
		return Usage{}, NotStep
	}
	if e.Type != "step_finish" {
		return Usage{}, NotStep
	}
	p := e.Part
	if p == nil || p.Cost == nil || p.Tokens == nil || p.Tokens.Input == nil || p.Tokens.Output == nil || p.Tokens.Reasoning == nil ||
		p.Tokens.Cache == nil || p.Tokens.Cache.Read == nil || p.Tokens.Cache.Write == nil ||
		*p.Tokens.Input < 0 || *p.Tokens.Output < 0 || *p.Tokens.Reasoning < 0 || *p.Tokens.Cache.Read < 0 || *p.Tokens.Cache.Write < 0 || *p.Cost < 0 {
		return Usage{}, StepUnreadable
	}
	t := p.Tokens
	u := Usage{Input: *t.Input + *t.Cache.Read + *t.Cache.Write, Output: *t.Output + *t.Reasoning, Cost: *p.Cost}
	u.Tokens[prices.KindInput], u.Tokens[prices.KindOutput] = int64(*t.Input), int64(*t.Output+*t.Reasoning)
	u.Tokens[prices.KindCacheRead], u.Tokens[prices.KindCacheWrite5m] = int64(*t.Cache.Read), int64(*t.Cache.Write)
	return u, StepRead
}

// OpenCodeFinal is the final message of an OpenCode pass's stream: the text parts of its last step, in order, when that
// step ended. Text from earlier steps is the model's commentary beside its tool calls. False when the stream has no text
// in a finished last step (a pass that was cut, or ended on a tool call or an error).
func OpenCodeFinal(out string) (string, bool) {
	var texts []string
	finished := false
	for _, l := range strings.Split(out, "\n") {
		var e struct {
			Type string `json:"type"`
			Part *struct {
				Text   string `json:"text"`
				Reason string `json:"reason"`
			} `json:"part"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(l)), &e) != nil {
			continue
		}
		switch e.Type {
		case "step_start":
			texts, finished = nil, false
		case "text":
			if e.Part != nil && strings.TrimSpace(e.Part.Text) != "" {
				texts = append(texts, e.Part.Text)
			}
		case "step_finish":
			// a step that ended on a tool call has more to come (its text is commentary); one cut at its length limit is unfinished
			finished = e.Part == nil || (e.Part.Reason != "tool-calls" && e.Part.Reason != "length")
		case "error":
			texts, finished = nil, false
		}
	}
	if !finished || len(texts) == 0 {
		return "", false
	}
	return strings.Join(texts, "\n\n"), true
}
