package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The output matches the Python reader's byte for byte where it can: keys in the order first written, floats with a
// ".0", non-ASCII escaped. Readers parse it as JSON, so only the values are the contract.

// pyFloat prints as Python's repr does for the ranges used here (dollars, epoch seconds): `4.0`, not `4`.
type pyFloat float64

func (f pyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return []byte("null"), nil
	}
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return []byte(text), nil
}

func floatPtr(v *float64) *pyFloat {
	if v == nil {
		return nil
	}
	f := pyFloat(*v)
	return &f
}

// orderedMap is a JSON object that keeps the order its keys were first set in.
type orderedMap[V any] struct {
	keys []string
	vals map[string]V
}

func (o *orderedMap[V]) get(key string) (V, bool) {
	v, ok := o.vals[key]
	return v, ok
}

func (o *orderedMap[V]) set(key string, v V) {
	if o.vals == nil {
		o.vals = map[string]V{}
	}
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
}

func (o orderedMap[V]) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		name, _ := json.Marshal(key)
		value, err := json.Marshal(o.vals[key])
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// encodeLine is the compact JSON of v with non-ASCII escaped as `\uXXXX`, so its length in bytes is its length in characters.
func encodeLine(v any) (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return "", err
	}
	var out strings.Builder
	for _, r := range strings.TrimSuffix(buf.String(), "\n") {
		switch {
		case r < 0x80:
			out.WriteRune(r)
		case r > 0xFFFF:
			r -= 0x10000
			fmt.Fprintf(&out, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		default:
			fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	return out.String(), nil
}
