package linear

import (
	"strings"
	"testing"
)

// The expected text is what Python's json.dumps(json.loads(raw), indent=2) printed for this input.
func TestEncodeMatchesPython(t *testing.T) {
	raw := `{"z":1,"a":{"n":-0,"f":1000.0,"g":0.1,"h":1e16,"i":1.5e-7,"j":-2.50,"k":[],"l":{}},` +
		`"s":"é<>&\u007f\u0001 😀 \"q\" \\ \n\t","t":true,"u":null,"arr":[1,[2,3.25]]}`
	want := `{
  "z": 1,
  "a": {
    "n": 0,
    "f": 1000.0,
    "g": 0.1,
    "h": 1e+16,
    "i": 1.5e-07,
    "j": -2.5,
    "k": [],
    "l": {}
  },
  "s": "\u00e9<>&\u007f\u0001 \ud83d\ude00 \"q\" \\ \n\t",
  "t": true,
  "u": null,
  "arr": [
    1,
    [
      2,
      3.25
    ]
  ]
}`
	v, err := Decode(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := Encode(v); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
