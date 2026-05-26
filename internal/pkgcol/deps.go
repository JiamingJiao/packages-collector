package pkgcol

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type OSDeps struct{}

func (OSDeps) RunCommand(ctx context.Context, dir string, env []string, output io.Writer, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = mergeEnv(os.Environ(), env)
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

// mergeEnv 合并基础环境变量和覆盖变量, 输入参数为 KEY=value 列表, 输出合并后的环境变量列表.
func mergeEnv(base []string, overrides []string) []string {
	result := append([]string{}, base...)
	index := map[string]int{}
	for i, item := range result {
		key := envKey(item)
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		index[key] = i
	}
	for _, item := range overrides {
		key := envKey(item)
		lookup := key
		if runtime.GOOS == "windows" {
			lookup = strings.ToUpper(lookup)
		}
		if i, ok := index[lookup]; ok {
			result[i] = item
			continue
		}
		index[lookup] = len(result)
		result = append(result, item)
	}
	return result
}

// envKey 返回 KEY=value 形式中的 KEY, 输入参数为环境变量文本, 输出变量名.
func envKey(item string) string {
	if i := strings.Index(item, "="); i >= 0 {
		return item[:i]
	}
	return item
}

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
