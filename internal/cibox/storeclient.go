package cibox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// TomlLine is `name = "value"`, as the log store's config is laid out.
func TomlLine(name, value string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
	return fmt.Sprintf("%s = %s", name, strings.TrimRight(b.String(), "\n"))
}

// StoreClient is the part of the log store's config every user of it has: the [keys] table, the broker at url and the
// driver login's path. Paths and key names only, no value.
func StoreClient(keys, url, driver string) string {
	return strings.TrimRight(keys, " \t\r\n") + "\n\n[broker]\n" + TomlLine("url", url) + "\n" + TomlLine("driver_credentials", driver) + "\n"
}
