package executor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type LogEntry struct {
	Time     time.Time `json:"time"`
	OpID     string    `json:"op_id"`
	Kind     Kind      `json:"kind"`
	Origin   string    `json:"origin,omitempty"`
	Argv     []string  `json:"argv"`
	ExitCode int       `json:"exit_code"`
	Stdout   string    `json:"stdout,omitempty"`
	Stderr   string    `json:"stderr,omitempty"`
	Duration string    `json:"duration"`
	Status   string    `json:"status"`
}

type Logger struct {
	mu   sync.Mutex
	path string
}

func NewLogger(dir, name string) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &Logger{path: filepath.Join(dir, name+".log")}, nil
}

func (l *Logger) Write(e LogEntry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(e)
}
