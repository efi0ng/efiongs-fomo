package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

// The link the base image holds where Claude Code will be once install-claude-code ran: it leads nowhere until then.
const (
	claudeLink   = "usr/local/bin/claude"
	claudeTarget = "/opt/agent-tools/bin/claude"
)

// CheckImage reads a `docker save` archive and returns what in any of its layers must not be published: the Claude Code
// package or program, an ssh host key, an npm cache. A later layer that hides a file does not help: the earlier layer still
// holds it. A layer the manifest lists and this could not read is an error, never a pass.
func CheckImage(r io.Reader) ([]string, error) {
	var found []string
	var listed []string
	read := map[string]bool{}
	links := map[string]string{}
	archive := tar.NewReader(r)
	for {
		h, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the image archive: %w", err)
		}
		name := path.Clean(h.Name)
		switch {
		case h.Typeflag == tar.TypeSymlink:
			links[name] = path.Join(path.Dir(name), h.Linkname)
		case h.Typeflag != tar.TypeReg:
		case name == "manifest.json":
			var images []struct{ Layers []string }
			if err := json.NewDecoder(archive).Decode(&images); err != nil {
				return nil, fmt.Errorf("the image's manifest.json: %w", err)
			}
			for _, i := range images {
				listed = append(listed, i.Layers...)
			}
		default:
			bad, ok := checkLayer(archive)
			found, read[name] = append(found, bad...), ok
		}
	}
	if len(listed) == 0 {
		return nil, fmt.Errorf("the image archive lists no layer")
	}
	for _, layer := range listed {
		name := path.Clean(layer)
		if target, ok := links[name]; ok {
			name = target
		}
		if !read[name] {
			return nil, fmt.Errorf("the layer %s could not be read", layer)
		}
	}
	slices.Sort(found)
	return slices.Compact(found), nil
}

// checkLayer reads one blob as a layer; ok is false when it is not a tar that reads to its end.
func checkLayer(r io.Reader) (found []string, ok bool) {
	b := bufio.NewReader(r)
	var body io.Reader = b
	if magic, _ := b.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(b)
		if err != nil {
			return nil, false
		}
		body = z
	}
	layer := tar.NewReader(body)
	for {
		h, err := layer.Next()
		if err == io.EOF {
			return found, true
		}
		if err != nil {
			return found, false
		}
		if why := forbidden(h); why != "" {
			found = append(found, why+": "+path.Clean(h.Name))
		}
	}
}

// forbidden says why an entry of a layer must not be published, or "".
func forbidden(h *tar.Header) string {
	name := strings.TrimPrefix(path.Clean("/"+h.Name), "/")
	base, parts := path.Base(name), strings.Split(name, "/")
	if strings.HasPrefix(base, ".wh.") { // a whiteout holds no file
		return ""
	}
	if strings.Contains(name, "node_modules/@anthropic-ai/claude-code") || strings.Contains(name, "node_modules/@anthropic-ai/claude-agent-sdk") {
		return "the Claude Code package"
	}
	if h.Typeflag == tar.TypeDir {
		return ""
	}
	switch {
	case name == claudeLink && h.Typeflag == tar.TypeSymlink && h.Linkname == claudeTarget:
	case base == "claude" || base == "claude.exe" || strings.Contains(name, "share/claude/versions/"):
		return "the Claude Code program"
	case strings.HasPrefix(name, "etc/ssh/ssh_host_"):
		return "an ssh host key"
	case slices.Contains(parts, "_cacache") || slices.Contains(parts[:len(parts)-1], ".npm"):
		return "an npm cache"
	}
	return ""
}
