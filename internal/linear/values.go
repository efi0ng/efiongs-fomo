package linear

import (
	"fmt"
	"strings"
)

func asObject(v any) *Object { o, _ := v.(*Object); return o }

func asList(v any) []any { l, _ := v.([]any); return l }

// nodes is the `nodes` list of a connection field.
func nodes(v any) []any { return asList(asObject(v).Get("nodes")) }

// truthy follows Python: null, false, zero, "" and an empty list or object are false.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case Number:
		return t.Float() != 0
	case *Object:
		return t.Len() > 0
	case []any:
		return len(t) > 0
	}
	return true
}

// text is how an f-string shows a value: a string as itself, null as None.
func text(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case bool:
		if t {
			return "True"
		}
		return "False"
	case Number:
		return pyNumber(t)
	}
	return fmt.Sprint(v)
}

func names(v any) []string {
	var out []string
	for _, n := range nodes(v) {
		out = append(out, text(asObject(n).Get("name")))
	}
	return out
}

func join(parts []string, sep string) string { return strings.Join(parts, sep) }

// Error is a problem to show the user as one line; it never carries a login value.
type Error string

func (e Error) Error() string { return string(e) }

// failf builds an Error. The Python client's lines are kept as they were, and some begin with the name Linear.
func failf(format string, args ...any) error { return Error(fmt.Sprintf(format, args...)) }
