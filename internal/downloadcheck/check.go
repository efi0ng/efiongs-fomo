// downloadcheck asks whether what the Factory downloads is still there: each download the pin file names, npm packages
// asked of the npm registry, and each file of the newest suite release. The daily full check runs it
// (.github/workflows/full.yml). Only an answer that a file is gone (404 or 410) fails it: no answer, or any other, is
// said and no more.
//
//	go run ./internal/downloadcheck
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/toolrelease"
)

const npmRegistry = "https://registry.npmjs.org"

// requestLimit is how long one question may take.
const requestLimit = time.Minute

// scripts are the files a release publishes beside its manifest and the binaries the manifest names.
var scripts = []string{"first-download.sh", "first-download.ps1"}

func main() {
	tools, err := pins.Image() // every tool of the file, the image-only ones too
	if err != nil {
		fmt.Fprintln(os.Stderr, "downloadcheck:", err)
		os.Exit(1)
	}
	c := checker{client: &http.Client{Timeout: requestLimit}, out: os.Stdout}
	c.pins(tools, npmRegistry)
	c.release(toolrelease.DefaultReleases)
	os.Exit(c.end())
}

// checker asks for downloads one at a time and counts what was gone.
type checker struct {
	client      *http.Client
	out         io.Writer
	asked, gone int
}

func (c *checker) pins(tools []pins.Tool, registry string) {
	for _, t := range tools {
		if t.Npm != "" {
			c.ask(t.Name+" "+t.Version, registry+"/"+t.Npm+"/"+t.Version)
			continue
		}
		var urls []string
		for _, platform := range []string{pins.LinuxAMD64, pins.WindowsAMD64} {
			if d, ok := t.Download(platform); ok && d.URL != "" && !slices.Contains(urls, d.URL) {
				urls = append(urls, d.URL)
				c.ask(t.Name+" "+t.Version+" "+platform, d.URL)
			}
		}
	}
}

// release asks for every file the newest release should have: its manifest, the binaries the manifest names and the
// first-download scripts, whose addresses products write down.
func (c *checker) release(releases string) {
	latest := releases + "/latest/download/"
	response := c.ask("manifest.json of the newest release", latest+"manifest.json")
	for _, script := range scripts {
		c.ask(script+" of the newest release", latest+script)
	}
	if response == nil {
		return
	}
	m, err := manifest.Read(strings.NewReader(string(response)))
	if err != nil {
		fmt.Fprintf(c.out, "not checked: the newest release's files: its manifest could not be read: %v\n", err)
		return
	}
	var files []string
	for _, tool := range m.Tools {
		for _, file := range tool.Files {
			files = append(files, file.Name)
		}
	}
	slices.Sort(files)
	for _, file := range files {
		c.ask(file+" of "+m.Suite, releases+"/download/"+m.Suite+"/"+file)
	}
}

// ask asks for the file at url and returns its bytes when it is the manifest, nil when it did not come. Of any other
// file only the first byte is asked for.
func (c *checker) ask(name, url string) []byte {
	c.asked++
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		fmt.Fprintf(c.out, "not checked: %s: %v\n", name, err)
		return nil
	}
	whole := strings.HasSuffix(url, "/manifest.json")
	if !whole {
		request.Header.Set("Range", "bytes=0-0")
	}
	response, err := c.client.Do(request)
	if err != nil {
		fmt.Fprintf(c.out, "no answer: %s: %v\n", name, err)
		return nil
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		c.gone++
		fmt.Fprintf(c.out, "gone: %s: %s (%s)\n", name, url, response.Status)
		return nil
	case response.StatusCode/100 != 2:
		fmt.Fprintf(c.out, "not checked: %s: %s (%s)\n", name, url, response.Status)
		return nil
	case !whole:
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		fmt.Fprintf(c.out, "no answer: %s: %v\n", name, err)
		return nil
	}
	return body
}

// end says the total and gives the exit status.
func (c *checker) end() int {
	fmt.Fprintf(c.out, "asked for %d downloads: %d gone\n", c.asked, c.gone)
	if c.gone > 0 {
		return 1
	}
	return 0
}
