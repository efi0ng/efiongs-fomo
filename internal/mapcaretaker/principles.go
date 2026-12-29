package mapcaretaker

import (
	"fmt"
	"os"
	"path/filepath"
)

// principlesText is the text of the settings' principles file. A relative one is read as the audited head has it, never
// as a pass left it in the clone, so a file git ignores or a pass rewrote says nothing; an absolute one is read from disk.
func principlesText(root string, s Settings) ([]byte, error) {
	var data []byte
	var err error
	if filepath.IsAbs(s.PrinciplesFile) {
		data, err = os.ReadFile(s.PrinciplesFile)
	} else {
		var text string
		text, err = gitOut(root, "cat-file", "blob", "HEAD:"+s.PrinciplesFile)
		data = []byte(text)
	}
	if err != nil {
		return nil, fmt.Errorf("the principles file %s cannot be read: %w", s.PrinciplesFile, err)
	}
	return data, nil
}

// principlesPath is the file map-check is given: the principles file when the settings name one, else the principles
// card. A relative principles file is written out in dir as principlesText reads it.
func principlesPath(root string, s Settings, dir string) (string, error) {
	if s.PrinciplesFile == "" {
		return filepath.Join(root, s.CardPath(s.PrinciplesCard)), nil
	}
	if filepath.IsAbs(s.PrinciplesFile) {
		return s.PrinciplesFile, nil
	}
	data, err := principlesText(root, s)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "principles.md")
	return file, os.WriteFile(file, data, 0o644)
}
