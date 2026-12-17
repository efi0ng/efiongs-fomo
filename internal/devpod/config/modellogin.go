package config

import (
	"errors"
	"strings"
)

// ModelLogin is the machine's model logins: the ChatGPT login is asked of the Monitor over the broker and checked against
// OpenAI with Model before a pod is rented; Claude's token is read from a local JSON file. Absent: `up` delivers no model
// login.
type ModelLogin struct {
	Model            string `toml:"model"`              // the OpenAI model the one tiny check question goes to
	ClaudeTokenFile  string `toml:"claude_token_file"`  // optional: a local JSON file holding Claude's token (a path, or a key of [files])
	ClaudeTokenField string `toml:"claude_token_field"` // its field in that file; DefaultClaudeTokenField when empty
}

// DefaultClaudeTokenField is the field of Claude's token file when the machine file names none.
const DefaultClaudeTokenField = "token"

// Field is the field of Claude's token file.
func (m ModelLogin) Field() string {
	if m.ClaudeTokenField == "" {
		return DefaultClaudeTokenField
	}
	return m.ClaudeTokenField
}

// Session is what the project's file says of the pod's session.
type Session struct {
	ModelFile string `toml:"model_file"` // a path on the pod: where Claude's token (and the paid key) goes, mode 600, as KEY=VALUE lines
}

func (c Config) validateLogins() error {
	if c.Session != nil && c.Session.ModelFile != "" && (!pathRe.MatchString(c.Session.ModelFile) || strings.Contains(c.Session.ModelFile, "..")) {
		return errors.New("session.model_file is an absolute plain path on the pod (letters, digits, . _ - and /, no ..)")
	}
	m := c.ModelLogin
	if m == nil {
		return nil
	}
	switch {
	case m.Model == "":
		return errors.New("model_login.model is needed")
	case c.FeedDir == "":
		return errors.New("feed_dir is needed with [model_login]: the folder of the feed records the Monitor's renewals read")
	case c.KnownHostsFile == "":
		return errors.New("known_hosts_file is needed with [model_login]: the pods' host keys are pinned there")
	case m.ClaudeTokenField != "" && m.ClaudeTokenFile == "":
		return errors.New("model_login.claude_token_field needs model_login.claude_token_file")
	}
	if m.ClaudeTokenFile != "" {
		if _, err := c.LocalPath(m.ClaudeTokenFile); err != nil {
			return errors.New("model_login.claude_token_file: " + err.Error())
		}
	}
	return nil
}
