package linear

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	fileUploadQuery = `mutation($contentType: String!, $filename: String!, $size: Int!) {
  fileUpload(contentType: $contentType, filename: $filename, size: $size) {
    success uploadFile { uploadUrl assetUrl headers { key value } } } }`
	attachQuery = `mutation($input: AttachmentCreateInput!) { attachmentCreate(input: $input) {
  success attachment { id title url } } }`
	attachmentsQuery = `query($id: String!) { issue(id: $id) { attachments { nodes { id title url } } } }`
	unlinkQuery      = `mutation($id: String!) { attachmentDelete(id: $id) { success } }`
)

func (c *Client) createAttachment(issue, title, url string) (*Object, error) {
	data, err := c.Query(attachQuery, map[string]any{"input": map[string]any{"issueId": issue, "title": title, "url": url}})
	if err != nil {
		return nil, err
	}
	made := asObject(data.Get("attachmentCreate"))
	if !truthy(made) || made.Get("success") == false || !truthy(made.Get("attachment")) {
		return nil, failf("Linear refused to attach '%s' to %s", title, issue)
	}
	return asObject(made.Get("attachment")), nil
}

// Attach uploads a file and adds it to the issue's attachments, titled by title or else the file name.
func (c *Client) Attach(issue, path, title string) (*Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %s", path, reason(err))
	}
	name := filepath.Base(path)
	kind := contentType(name)
	data, err := c.Query(fileUploadQuery, map[string]any{"contentType": kind, "filename": name, "size": len(raw)})
	if err != nil {
		return nil, err
	}
	slot := asObject(asObject(data.Get("fileUpload")).Get("uploadFile"))
	if !truthy(slot) {
		return nil, failf("Linear's reply was not understood")
	}
	headers := map[string]string{"Content-Type": kind}
	for _, h := range asList(slot.Get("headers")) {
		headers[text(asObject(h).Get("key"))] = text(asObject(h).Get("value"))
	}
	if err := putFile(text(slot.Get("uploadUrl")), headers, raw); err != nil {
		return nil, err
	}
	if title == "" {
		title = name
	}
	a, err := c.createAttachment(issue, title, text(slot.Get("assetUrl")))
	if err != nil {
		return nil, err
	}
	return &Result{a, fmt.Sprintf("Attached '%s' to %s\n%s", text(a.Get("title")), issue, text(a.Get("url")))}, nil
}

// Link adds a link to the issue's attachments. Linear keeps one attachment per issue and address: a second call
// with the same address updates the title.
func (c *Client) Link(issue, url, title string) (*Result, error) {
	a, err := c.createAttachment(issue, title, url)
	if err != nil {
		return nil, err
	}
	return &Result{a, fmt.Sprintf("Linked '%s' to %s\n%s", text(a.Get("title")), issue, text(a.Get("url")))}, nil
}

// Unlink removes the attachment at an address from the issue.
func (c *Client) Unlink(issue, url string) (*Result, error) {
	data, err := c.Query(attachmentsQuery, map[string]any{"id": issue})
	if err != nil {
		return nil, err
	}
	node := asObject(data.Get("issue"))
	if node == nil {
		return nil, fmt.Errorf("unknown issue: %s", issue)
	}
	var found *Object
	for _, a := range nodes(node.Get("attachments")) {
		if a := asObject(a); found == nil && a.Get("url") == url {
			found = a
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%s has no attachment at %s", issue, url)
	}
	data, err = c.Query(unlinkQuery, map[string]any{"id": found.Get("id")})
	if err != nil {
		return nil, err
	}
	if done := asObject(data.Get("attachmentDelete")); !truthy(done) || !truthy(done.Get("success")) {
		return nil, failf("Linear refused to remove '%s' from %s", text(found.Get("title")), issue)
	}
	return &Result{found, fmt.Sprintf("Removed '%s' from %s\n%s", text(found.Get("title")), issue, text(found.Get("url")))}, nil
}
