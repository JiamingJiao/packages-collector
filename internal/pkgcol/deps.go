package pkgcol

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

type OSDeps struct{}

func (OSDeps) RunCommand(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), CommandError{Command: strings.Join(append([]string{name}, args...), " "), Output: string(out), Err: err}
	}
	return string(out), nil
}

func (OSDeps) Now() time.Time    { return time.Now().UTC() }
func (OSDeps) Stdin() io.Reader  { return os.Stdin }
func (OSDeps) Stdout() io.Writer { return os.Stdout }

type CommandError struct {
	Command string
	Output  string
	Err     error
}

func (e CommandError) Error() string {
	if e.Output == "" {
		return e.Command + ": " + e.Err.Error()
	}
	return e.Command + ": " + strings.TrimSpace(e.Output)
}
