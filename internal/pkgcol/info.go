package pkgcol

import (
	"context"
	"fmt"
	"strings"
)

// infof 输出用户可见的运行信息, 输入参数为依赖, 格式和参数, 输出写入错误.
func infof(deps Deps, format string, args ...any) error {
	_, err := fmt.Fprintf(deps.Stdout(), format+"\n", args...)
	return err
}

// runCommand 输出并执行外部命令, 输入参数为上下文, 依赖, 工作目录, 环境变量, 命令和参数, 输出命令输出和错误.
func runCommand(ctx context.Context, deps Deps, dir string, env []string, name string, args ...string) (string, error) {
	if err := infof(deps, "执行命令: %s", strings.Join(append([]string{name}, args...), " ")); err != nil {
		return "", err
	}
	return deps.RunCommand(ctx, dir, env, deps.Stdout(), name, args...)
}
