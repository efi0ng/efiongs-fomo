// Package rotatelog appends timestamped lines to a log that cannot grow without bound: at maxBytes it moves to <name>.1 and the
// older files shift up, keeping backups of them.
package rotatelog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Log is one rotating file. A log that cannot be written never stops the program: Line reports nothing.
type Log struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	backups  int
	now      func() time.Time
}

// Open names the log; nothing is made until the first line.
func Open(path string, maxBytes int64, backups int) *Log {
	return &Log{path: path, maxBytes: maxBytes, backups: backups, now: time.Now}
}

// Line appends "<time> <text>" and a newline, rotating first when the line would take the file past its size.
func (l *Log) Line(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := fmt.Sprintf("%s %s\n", l.now().Format("2006-01-02 15:04:05"), text)
	if os.MkdirAll(filepath.Dir(l.path), 0o700) != nil {
		return
	}
	if info, err := os.Stat(l.path); err == nil && info.Size() > 0 && info.Size()+int64(len(line)) > l.maxBytes {
		l.rotate()
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

func (l *Log) rotate() {
	for i := l.backups; i >= 1; i-- {
		from := l.path
		if i > 1 {
			from = fmt.Sprintf("%s.%d", l.path, i-1)
		}
		_ = os.Remove(fmt.Sprintf("%s.%d", l.path, i)) // a rename onto an existing file fails on some systems
		_ = os.Rename(from, fmt.Sprintf("%s.%d", l.path, i))
	}
}
