// Package tomlstrict reads a TOML file into a struct strictly: a key the struct does not have is refused, and so is a
// required key the file lacks, each by its name as the file spells it. A field is required unless it is tagged
// `optional:"true"`; a pointer to a struct is an optional table, whose own keys are required when it is there.
package tomlstrict

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
)

// Decode reads text, which source names in a refusal, into v, a pointer to a struct.
func Decode(text, source string, v any) error {
	_, err := DecodeMeta(text, source, v)
	return err
}

// DecodeMeta is Decode that also gives the file's metadata, so a caller can tell a key that was left out from one
// written empty (md.IsDefined).
func DecodeMeta(text, source string, v any) (toml.MetaData, error) {
	md, err := toml.Decode(text, v)
	if err != nil {
		return md, fmt.Errorf("%s: %w", source, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return md, fmt.Errorf("%s: unknown key %s", source, undecoded[0])
	}
	if name := missing(md, nil, reflect.TypeOf(v).Elem()); name != "" {
		return md, fmt.Errorf("%s: %s is missing", source, name)
	}
	return md, nil
}

// missing is the first required key of typ not defined under path, as the file spells it; "" when none is.
func missing(md toml.MetaData, path []string, typ reflect.Type) string {
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		if name == "" || name == "-" {
			continue
		}
		key := append(append([]string{}, path...), name)
		optional := field.Tag.Get("optional") == "true"
		sub := field.Type
		if sub.Kind() == reflect.Pointer {
			sub, optional = sub.Elem(), true
		}
		if !md.IsDefined(key...) {
			if !optional {
				return strings.Join(key, ".")
			}
			continue
		}
		if sub.Kind() == reflect.Struct {
			if inner := missing(md, key, sub); inner != "" {
				return inner
			}
		}
	}
	return ""
}
