package executor

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Duration time.Duration
}

type Runner interface {
	Run(ctx context.Context, op Operation) (Result, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, op Operation) (Result, error) {
	if len(op.Argv) == 0 {
		return Result{}, errors.New("empty argv")
	}
	cmd := exec.CommandContext(ctx, op.Argv[0], op.Argv[1:]...)
	cmd.Env = op.Env
	if op.Stdin != "" {
		cmd.Stdin = strings.NewReader(op.Stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb

	start := time.Now()
	err := cmd.Run()
	res := Result{Stdout: out.String(), Stderr: errb.String(), Duration: time.Since(start)}

	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.ExitCode = ee.ExitCode()
		return res, nil
	}
	return res, err
}

type FakeRunner struct {
	Calls     []Operation
	Responses map[string]Result
}

func (f *FakeRunner) Run(_ context.Context, op Operation) (Result, error) {
	f.Calls = append(f.Calls, op)
	if r, ok := f.Responses[strings.Join(op.Argv, " ")]; ok {
		return r, nil
	}
	return Result{}, nil
}
