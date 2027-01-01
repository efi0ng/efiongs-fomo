package sops

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

var (
	value = `ENC\[AES256_GCM,data:[A-Za-z0-9+/=]*,iv:[A-Za-z0-9+/=]+,tag:[A-Za-z0-9+/=]+,type:[a-z]+\]`

	sealedValue   = regexp.MustCompile(`^` + value + `$`)
	sealedLine    = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(` + value + `)?$`)
	sealedComment = regexp.MustCompile(`^#` + value + `$`)
	metadataLine  = regexp.MustCompile(`^sops_(age__list_\d+__map_(enc=-----BEGIN AGE ENCRYPTED FILE-----.*|recipient=age1[a-z0-9]+)|lastmodified=[0-9TZ:+.-]+|mac=` + value + `|unencrypted_suffix=_unencrypted|version=[0-9.]+)$`)
	recipientLine = regexp.MustCompile(`(?m)^sops_age__list_\d+__map_recipient=(age1[a-z0-9]+)\r?$`)
)

const clearSuffix = "_unencrypted"

// metadata is what sops writes beside the data of a whole file.
type metadata struct {
	Age []struct {
		Enc       string `json:"enc"`
		Recipient string `json:"recipient"`
	} `json:"age"`
	LastModified      string `json:"lastmodified"`
	MAC               string `json:"mac"`
	UnencryptedSuffix string `json:"unencrypted_suffix"`
	Version           string `json:"version"`
}

// Check says why text is not a wholly encrypted file of the form; nil when it is. No error holds any of the text.
func Check(text []byte, f Form) error {
	if f == Whole {
		return checkWhole(text)
	}
	var mac bool
	for _, line := range strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") {
		switch {
		case line == "" || sealedComment.MatchString(line):
		case strings.HasPrefix(line, "sops_"):
			if !metadataLine.MatchString(line) {
				return errors.New("a sops_ line is not one sops writes")
			}
			mac = mac || strings.HasPrefix(line, "sops_mac=")
		default:
			m := sealedLine.FindStringSubmatch(line)
			if m == nil {
				return errors.New("a line is not encrypted")
			}
			if strings.HasSuffix(m[1], clearSuffix) {
				return errors.New("a name ends in " + clearSuffix + ", which sops leaves readable")
			}
		}
	}
	if !mac {
		return errors.New("it was not encrypted with sops")
	}
	return nil
}

func checkWhole(text []byte) error {
	var doc struct {
		Data *string   `json:"data"`
		Sops *metadata `json:"sops"`
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if repeatsKey(text) {
		return errors.New("a key is in it twice: only one of the two is what sops wrote")
	}
	if err := d.Decode(&doc); err != nil || !ends(d) || doc.Data == nil || doc.Sops == nil || !sealedValue.MatchString(doc.Sops.MAC) {
		return errors.New("it was not encrypted whole with sops")
	}
	if *doc.Data != "" && !sealedValue.MatchString(*doc.Data) {
		return errors.New("its data is not encrypted")
	}
	return nil
}

func ends(d *json.Decoder) bool {
	_, err := d.Token()
	return err == io.EOF
}

// repeatsKey says whether an object of the text has a key twice, in any case: a reader takes one of the two, and the
// other is never looked at.
func repeatsKey(text []byte) bool {
	d := json.NewDecoder(bytes.NewReader(text))
	var repeated func() bool
	repeated = func() bool {
		open, err := d.Token()
		if err != nil || open != json.Delim('{') && open != json.Delim('[') {
			return false
		}
		seen := map[string]bool{}
		for d.More() {
			if open == json.Delim('{') {
				key, err := d.Token()
				name, ok := key.(string)
				if err != nil || !ok {
					return false
				}
				if seen[strings.ToLower(name)] {
					return true
				}
				seen[strings.ToLower(name)] = true
			}
			if repeated() {
				return true
			}
		}
		_, _ = d.Token()
		return false
	}
	return repeated()
}

// Recipients are the public age keys an encrypted file can be opened with.
func Recipients(text []byte, f Form) []string {
	var all []string
	if f == Whole {
		var doc struct {
			Sops metadata `json:"sops"`
		}
		if json.Unmarshal(text, &doc) == nil {
			for _, a := range doc.Sops.Age {
				all = append(all, a.Recipient)
			}
		}
		return all
	}
	for _, m := range recipientLine.FindAllSubmatch(text, -1) {
		all = append(all, string(m[1]))
	}
	return all
}
