package linear

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Object is a JSON object that keeps its keys in the order they were read, so --json prints Linear's order.
type Object struct {
	keys []string
	vals map[string]any
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{vals: map[string]any{}} }

// Set adds a key at the end, or replaces the value of one already there (its place stays, as in a Python dict).
func (o *Object) Set(key string, value any) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
}

// Get returns the value of key, or nil when it is missing or null.
func (o *Object) Get(key string) any {
	if o == nil {
		return nil
	}
	return o.vals[key]
}

// Has reports whether key is present, even as null.
func (o *Object) Has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.vals[key]
	return ok
}

// Len is the number of keys.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Number is a JSON number as written, so an integer stays an integer and a float prints as Python prints it.
type Number string

// Float is the number as a float64 (0 when it cannot be read).
func (n Number) Float() float64 {
	f, _ := strconv.ParseFloat(string(n), 64)
	return f
}

// Decode reads one JSON value, objects as *Object, arrays as []any, numbers as Number.
func Decode(r io.Reader) (any, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("data after the JSON value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			obj := NewObject()
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return nil, err
				}
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				obj.Set(k.(string), v)
			}
			_, err := dec.Token()
			return obj, err
		}
		arr := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		_, err := dec.Token()
		return arr, err
	case json.Number:
		return Number(t), nil
	default:
		return t, nil
	}
}

// Encode writes v as Python's json.dumps(v, indent=2) does: two-space indent, non-ASCII as \uXXXX, no HTML escaping.
func Encode(v any) string {
	var b bytes.Buffer
	encodeValue(&b, v, 0)
	return b.String()
}

func encodeValue(b *bytes.Buffer, v any, level int) {
	pad := func(n int) { b.WriteString(strings.Repeat("  ", n)) }
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		encodeString(b, t)
	case Number:
		b.WriteString(pyNumber(t))
	case int:
		b.WriteString(strconv.Itoa(t))
	case *Object:
		if t.Len() == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range t.keys {
			if i > 0 {
				b.WriteString(",\n")
			}
			pad(level + 1)
			encodeString(b, k)
			b.WriteString(": ")
			encodeValue(b, t.vals[k], level+1)
		}
		b.WriteString("\n")
		pad(level)
		b.WriteString("}")
	case []any:
		if len(t) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range t {
			if i > 0 {
				b.WriteString(",\n")
			}
			pad(level + 1)
			encodeValue(b, e, level+1)
		}
		b.WriteString("\n")
		pad(level)
		b.WriteString("]")
	default:
		panic(fmt.Sprintf("linear: cannot encode %T", v))
	}
}

// encodeString escapes as Python's ensure_ascii does: everything outside space..~ becomes \u (lower-case hex).
func encodeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(b, `\u%04x`, r)
		}
	}
	b.WriteByte('"')
}

// pyNumber prints a JSON number as Python would after reading it: an integer as its digits, a float by repr.
func pyNumber(n Number) string {
	s := string(n)
	if !strings.ContainsAny(s, ".eE") {
		if s == "-0" {
			return "0"
		}
		return s
	}
	f := n.Float()
	if abs(f) < 1e16 && f == float64(int64(f)) {
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	if e := strconv.FormatFloat(f, 'e', -1, 64); strings.Contains(e, "e") {
		exp, _ := strconv.Atoi(e[strings.Index(e, "e")+1:])
		if exp < -4 || exp >= 16 {
			return e
		}
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
