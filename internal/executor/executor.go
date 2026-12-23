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

func (e *FailedError) Error() string {
	return fmt.Sprintf("op %s failed (exit %d): %s",
		e.Op.ID, e.Result.ExitCode, strings.Join(e.Op.Argv, " "))
}

func (x *Executor) Do(ctx context.Context, op Operation) error {
	if x.DryRun {
		fmt.Fprintf(x.Out, "[dry-run] %s\n", strings.Join(op.Argv, " "))
		return nil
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
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return &FailedError{Op: op, Result: res}
	}
	return nil
}
