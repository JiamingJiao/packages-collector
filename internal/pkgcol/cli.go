package pkgcol

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
)

func Run(args []string, deps Deps) error {
	if len(args) == 0 {
		return errors.New("用法: pkgcol <collect|upload|init> ...")
	}
	switch args[0] {
	case "collect":
		return runCollect(args[1:], deps)
	case "upload":
		return runUpload(args[1:], deps)
	case "init":
		return runInit(args[1:], deps)
	default:
		return fmt.Errorf("未知命令: %s", args[0])
	}
}

func runCollect(args []string, deps Deps) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	output := fs.String("output", "deps.pkgcol.tar.gz", "输出压缩包路径")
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
		return errors.New("collect 参数过多")
	}
	return Collect(context.Background(), CollectOptions{Manager: manager, File: file, Output: *output}, deps)
}

func runUpload(args []string, deps Deps) error {
	fs := flag.NewFlagSet("upload", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	pos := fs.Args()
	if len(pos) != 1 {
		return errors.New("用法: pkgcol upload <deps.pkgcol.tar.gz>")
	}
	archive, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	return Upload(context.Background(), archive, LoadConfig(), deps)
}

func runInit(args []string, deps Deps) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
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
		return errors.New("init 参数过多")
	}
	return Init(context.Background(), manager, url, LoadConfig(), deps)
}
