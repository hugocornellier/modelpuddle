package main

import (
	"context"
	"io"
	"os/exec"
)

// Every external process launched by the server goes through this interface.
type commandRunner interface {
	LookPath(string) error
	Run(context.Context, string, []string, io.Reader, io.Writer, io.Writer) error
}

type osCommandRunner struct{}

func (osCommandRunner) LookPath(name string) error { _, err := exec.LookPath(name); return err }
func (osCommandRunner) Run(ctx context.Context, name string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}
