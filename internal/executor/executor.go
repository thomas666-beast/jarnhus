package executor

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

type Executor struct {
	Runner Runner
	Logger *Logger
	DryRun bool
	Out    io.Writer
}

type FailedError struct {
	Op     Operation
	Result Result
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (e *FailedError) Error() string {
	msg := fmt.Sprintf("op %s failed (exit %d): %s",
		e.Op.ID, e.Result.ExitCode, strings.Join(e.Op.Argv, " "))
	out := strings.TrimSpace(e.Result.Stderr)
	if out == "" {
		out = strings.TrimSpace(e.Result.Stdout)
	}
	if out != "" {
		msg += "\n" + tailLines(out, 10)
	}
	return msg
}

// Capture runs op and returns its result. A non-zero exit is not an error here;
// only a failure to start the command is. Read-only ops run even in dry-run.
func (x *Executor) Capture(ctx context.Context, op Operation) (Result, error) {
	if x.DryRun && !op.ReadOnly {
		fmt.Fprintf(x.Out, "[dry-run] %s\n", strings.Join(op.Argv, " "))
		return Result{}, nil
	}
	res, err := x.Runner.Run(ctx, op)
	status := "executed"
	if err != nil || res.ExitCode != 0 {
		status = "failed"
	}
	if x.Logger != nil {
		_ = x.Logger.Write(LogEntry{
			Time: time.Now().UTC(), OpID: op.ID, Kind: op.Kind, Origin: op.Origin,
			Argv: op.Argv, ExitCode: res.ExitCode, Stdout: res.Stdout,
			Stderr: res.Stderr, Duration: res.Duration.String(), Status: status,
		})
	}
	return res, err
}

// Do runs op and turns a non-zero exit into a *FailedError.
func (x *Executor) Do(ctx context.Context, op Operation) error {
	res, err := x.Capture(ctx, op)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 && !(x.DryRun && !op.ReadOnly) {
		return &FailedError{Op: op, Result: res}
	}
	return nil
}
