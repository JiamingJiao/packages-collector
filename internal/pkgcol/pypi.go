package pkgcol

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func collectPyPI(ctx context.Context, file string, staging string, baseline baselineSet, deps Deps) (collectResult, error) {
	req, err := preparePyPIRequirements(ctx, file, staging, deps)
	if err != nil {
		return collectResult{}, err
	}
	downloadDir := filepath.Join(staging, "pypi-download")
	if err := os.MkdirAll(downloadDir, 0755); err != nil {
		return collectResult{}, err
	}
	if _, err := runCommand(ctx, deps, staging, nil, "python", "-m", "pip", "download", "--dest", downloadDir, "-r", req); err != nil {
		return collectResult{}, err
	}
	matches, err := packageFiles(downloadDir, []string{".whl", ".tar.gz", ".zip"})
	if err != nil {
		return collectResult{}, err
	}
	files := map[string]string{}
	packages := make([]Package, 0, len(matches))
	for _, src := range matches {
		base := filepath.Base(src)
		name, version := parsePythonFilename(base)
		archiveName := "pypi/" + base
		if baseline.filenames[filenameKey("pypi", archiveName)] {
			if err := infof(deps, "跳过基线已有包: pypi %s %s", name, version); err != nil {
				return collectResult{}, err
			}
			continue
		}
		if err := infof(deps, "纳入归档: pypi %s %s %s", name, version, archiveName); err != nil {
			return collectResult{}, err
		}
		files[archiveName] = src
		packages = append(packages, Package{Manager: "pypi", Name: name, Version: version, Filename: archiveName, Metadata: map[string]string{}})
	}
	return collectResult{Packages: packages, Files: files}, nil
}

// preparePyPIRequirements 准备 pip download 使用的 requirements, 输入参数为上下文, 文件路径, 暂存目录和依赖, 输出 requirements 绝对路径.
func preparePyPIRequirements(ctx context.Context, file string, staging string, deps Deps) (string, error) {
	if file == "" {
		req := filepath.Join(staging, "requirements-freeze.txt")
		out, err := runCommand(ctx, deps, staging, nil, "python", "-m", "pip", "freeze")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(req, []byte(out), 0644); err != nil {
			return "", err
		}
		if err := infof(deps, "生成包管理清单: %s", req); err != nil {
			return "", err
		}
		return req, nil
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	if err := infof(deps, "读取包管理清单: %s", abs); err != nil {
		return "", err
	}
	return abs, nil
}

func packageFiles(dir string, suffixes []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, s := range suffixes {
			if strings.HasSuffix(e.Name(), s) {
				out = append(out, filepath.Join(dir, e.Name()))
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func parsePythonFilename(filename string) (string, string) {
	base := filename
	for _, suffix := range []string{".tar.gz", ".whl", ".zip"} {
		base = strings.TrimSuffix(base, suffix)
	}
	parts := strings.Split(base, "-")
	if len(parts) < 2 {
		return base, ""
	}
	return normalizePackageName("pypi", strings.ReplaceAll(parts[0], "_", "-")), parts[1]
}
