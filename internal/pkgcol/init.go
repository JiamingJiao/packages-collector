package pkgcol

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
)

func Init(ctx context.Context, manager string, rawURL string, cfg Config, deps Deps) error {
	if rawURL != "" {
		cfg.GiteaURL = strings.TrimRight(rawURL, "/")
	}
	if cfg.GiteaURL == "" {
		return errors.New("缺少 Gitea URL")
	}
	if cfg.Owner == "" {
		cfg.Owner = defaultOwner
	}
	fmt.Fprintln(deps.Stdout(), "警告: pkgcol init 会修改用户级 registry 配置.")
	fmt.Fprint(deps.Stdout(), "输入 yes 继续: ")
	line, err := bufio.NewReader(deps.Stdin()).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return err
	}
	if strings.TrimSpace(line) != "yes" {
		return errors.New("用户取消")
	}
	managers := []string{manager}
	if manager == "" {
		managers = []string{"npm", "pypi", "go", "conda"}
	}
	for _, m := range managers {
		if err := initManager(ctx, m, cfg, deps); err != nil {
			return err
		}
	}
	return nil
}

func initManager(ctx context.Context, manager string, cfg Config, deps Deps) error {
	switch manager {
	case "npm":
		_, err := runCommand(ctx, deps, "", nil, "npm", "config", "set", "registry", registryURL(cfg, "npm"))
		return err
	case "pypi":
		_, err := runCommand(ctx, deps, "", nil, "python", "-m", "pip", "config", "set", "global.index-url", strings.TrimSuffix(registryURL(cfg, "pypi"), "/upload")+"/simple")
		return err
	case "go":
		_, err := runCommand(ctx, deps, "", nil, "go", "env", "-w", "GOPROXY="+strings.TrimSuffix(registryURL(cfg, "go"), "/upload"))
		return err
	case "conda":
		_, err := runCommand(ctx, deps, "", nil, "conda", "config", "--add", "channels", registryURL(cfg, "conda"))
		return err
	default:
		return fmt.Errorf("未知包管理器: %s", manager)
	}
}
