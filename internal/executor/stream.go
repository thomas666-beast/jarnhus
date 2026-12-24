package executor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
)

// StreamRunner copies the output of matching operations to Out while they run.
// Matching is by operation ID prefix; every other operation goes to Next.
type StreamRunner struct {
	Next     Runner
	Out      io.Writer
	Prefixes []string
}

func (s StreamRunner) streams(op Operation) bool {
	if s.Out == nil || len(op.Argv) == 0 {
		return false
	}
	for _, p := range s.Prefixes {
		if strings.HasPrefix(op.ID, p) {
			return true
		}
	}
	return false
}

func (s StreamRunner) Run(ctx context.Context, op Operation) (Result, error) {
	if !s.streams(op) {
		return s.Next.Run(ctx, op)
	}
	start := time.Now()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, op.Argv[0], op.Argv[1:]...)
	cmd.Stdout = io.MultiWriter(&stdout, s.Out)
	cmd.Stderr = io.MultiWriter(&stderr, s.Out)
	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Duration: time.Since(start)}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()
	default:
		return res, err
	}
	return res, nil
}
