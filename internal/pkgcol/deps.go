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

func (OSDeps) RunCommand(ctx context.Context, dir string, env []string, output io.Writer, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out strings.Builder
	writer := io.MultiWriter(&out, output)
	cmd.Stdout = writer
	cmd.Stderr = writer
	err := cmd.Run()
	if err != nil {
		return out.String(), CommandError{Command: strings.Join(append([]string{name}, args...), " "), Output: out.String(), Err: err}
	}
	return out.String(), nil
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
