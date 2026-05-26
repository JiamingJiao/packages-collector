package pkgcol

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
)

// Run 根据命令行参数执行 pkgcol 子命令, args 是不含程序名的参数, deps 提供系统依赖.
func Run(args []string, deps Deps) error {
	if len(args) == 0 {
		return errors.New("usage: pkgcol <collect|upload|init> ...")
	}
	switch args[0] {
	case "--help", "-h", "help":
		printUsage(deps.Stdout())
		return nil
	case "collect":
		return ignoreHelp(runCollect(args[1:], deps))
	case "upload":
		return ignoreHelp(runUpload(args[1:], deps))
	case "init":
		return ignoreHelp(runInit(args[1:], deps))
	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
}

// printUsage 将顶层帮助信息写入 output, output 是帮助信息输出目标.
func printUsage(output io.Writer) {
	fmt.Fprint(output, `Usage: pkgcol <command> [args]

pkgcol collects dependency package files into an archive and uploads that archive to an internal Gitea Package Registry.

Commands:
  collect [manager] [file] --output deps.pkgcol.tar.gz
      Collect real package files from a project dependency file.
      Example: pkgcol collect npm package-lock.json --output deps.pkgcol.tar.gz
  upload <deps.pkgcol.tar.gz>
      Upload packages from a pkgcol archive to Gitea Package Registry.
      Example: pkgcol upload deps.pkgcol.tar.gz
  init [manager] [url]
      Configure user-level package registry settings for intranet use.
      Example: pkgcol init npm https://gitea.local

Managers:
  npm, pypi, go, conda
`)
}

// ignoreHelp 将 flag.ErrHelp 转为成功结果, err 是子命令解析参数时返回的错误.
func ignoreHelp(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

// runCollect 解析 collect 参数并执行依赖收集, args 是 collect 后面的命令行参数.
func runCollect(args []string, deps Deps) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	fs.SetOutput(deps.Stdout())
	output := fs.String("output", "deps.pkgcol.tar.gz", "output archive path")
	baselineManifest := fs.String("baseline-manifest", "", "baseline manifest.json path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pos := fs.Args()
	manager := ""
	file := ""
	if len(pos) > 0 {
		manager = pos[0]
	}
	if len(pos) > 1 {
		file = pos[1]
	}
	if len(pos) > 2 {
		return errors.New("too many collect arguments")
	}
	return Collect(context.Background(), CollectOptions{
		Manager:          manager,
		File:             file,
		Output:           *output,
		BaselineManifest: *baselineManifest,
	}, deps)
}

// runUpload 解析 upload 参数并执行归档上传, args 是 upload 后面的命令行参数.
func runUpload(args []string, deps Deps) error {
	fs := flag.NewFlagSet("upload", flag.ContinueOnError)
	fs.SetOutput(deps.Stdout())
	if err := fs.Parse(args); err != nil {
		return err
	}
	pos := fs.Args()
	if len(pos) != 1 {
		return errors.New("usage: pkgcol upload <deps.pkgcol.tar.gz>")
	}
	archive, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	return Upload(context.Background(), archive, LoadConfig(), deps)
}

// runInit 解析 init 参数并执行 registry 初始化, args 是 init 后面的命令行参数.
func runInit(args []string, deps Deps) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(deps.Stdout())
	if err := fs.Parse(args); err != nil {
		return err
	}
	pos := fs.Args()
	manager := ""
	url := ""
	if len(pos) > 0 {
		manager = pos[0]
	}
	if len(pos) > 1 {
		url = pos[1]
	}
	if len(pos) > 2 {
		return errors.New("too many init arguments")
	}
	return Init(context.Background(), manager, url, LoadConfig(), deps)
}
