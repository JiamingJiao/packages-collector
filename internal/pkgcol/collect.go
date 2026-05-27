package pkgcol

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type CollectOptions struct {
	Manager          string
	File             string
	Output           string
	BaselineManifest string
	Verbose          bool
}

type collectResult struct {
	Packages []Package
	Files    map[string]string
}

func Collect(ctx context.Context, opts CollectOptions, deps Deps) error {
	manager := opts.Manager
	var err error
	if manager == "" {
		manager, err = detectManager(opts.File)
		if err != nil {
			return err
		}
	}
	if err := infof(deps, "包管理器: %s", manager); err != nil {
		return err
	}
	baseline, err := loadBaselineSet(manager, opts, deps)
	if err != nil {
		return err
	}
	staging, err := os.MkdirTemp("", "pkgcol-collect-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	var result collectResult
	switch manager {
	case "npm":
		result, err = collectNPM(ctx, opts.File, staging, baseline, deps, opts.Verbose)
	case "pypi":
		result, err = collectPyPI(ctx, opts.File, staging, baseline, deps)
	case "go":
		result, err = collectGo(ctx, opts.File, staging, baseline, deps)
	case "conda":
		result, err = collectConda(ctx, opts.File, staging, baseline, deps)
	default:
		return fmt.Errorf("未知包管理器: %s", manager)
	}
	if err != nil {
		return err
	}
	manifest := Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: deps.Now().UTC(), Packages: result.Packages}
	absOutput, err := filepath.Abs(opts.Output)
	if err != nil {
		return err
	}
	if err := infof(deps, "写入归档: %s", absOutput); err != nil {
		return err
	}
	return writeArchive(opts.Output, manifest, result.Files)
}

func detectManager(file string) (string, error) {
	if file != "" {
		switch filepath.Base(file) {
		case "package-lock.json", "package.json":
			return "npm", nil
		case "requirements.txt":
			return "pypi", nil
		case "go.mod":
			return "go", nil
		case "environment.yml", "environment.yaml":
			return "conda", nil
		}
		return "", errors.New("无法从文件名识别包管理器")
	}
	candidates := []struct{ file, manager string }{
		{"package-lock.json", "npm"},
		{"requirements.txt", "pypi"},
		{"go.mod", "go"},
		{"environment.yml", "conda"},
	}
	for _, c := range candidates {
		if _, err := os.Stat(c.file); err == nil {
			return c.manager, nil
		}
	}
	return "", errors.New("无法自动识别包管理器")
}
