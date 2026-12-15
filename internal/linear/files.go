package linear

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// reason is why a file operation failed, as the system words it with a capital, e.g. "No such file or directory".
func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}

// ReadTextFile is a UTF-8 file's text without its BOM; a missing, empty or non-UTF-8 file is refused.
func ReadTextFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %s", path, reason(err))
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("cannot read %s: not UTF-8 text", path)
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("cannot read %s: empty", path)
	}
	return string(raw), nil
}

// textOrFile is the text given inline or read from its file; nil when neither is given; both is refused.
func textOrFile(inline, path *string, textName, fileName string) (*string, error) {
	if inline != nil && path != nil {
		return nil, fmt.Errorf("give %s or %s, not both", textName, fileName)
	}
	if path == nil {
		return inline, nil
	}
	read, err := ReadTextFile(*path)
	if err != nil {
		return nil, err
	}
	return &read, nil
}

// extraTypes are the types the system tables may lack (Windows has none for text); a name's type is never guessed
// from the content.
var extraTypes = map[string]string{".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv",
	".zip": "application/zip"}

// contentType is the media type of a file name, without parameters; application/octet-stream when unknown.
func contentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if t, ok := extraTypes[ext]; ok {
		return t
	}
	if t, _, err := mime.ParseMediaType(mime.TypeByExtension(ext)); err == nil {
		return t
	}
	return "application/octet-stream"
}

// putFile sends the bytes to the signed upload address, which takes no Authorization header.
func putFile(url string, headers map[string]string, data []byte) error {
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("cannot reach Linear's file store: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	reply, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach Linear's file store: %v", err)
	}
	defer reply.Body.Close()
	io.Copy(io.Discard, reply.Body)
	if reply.StatusCode >= 300 {
		return failf("Linear's file store refused the upload (HTTP %d)", reply.StatusCode)
	}
	return nil
}
