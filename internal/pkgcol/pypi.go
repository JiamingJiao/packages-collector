package pkgcol

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func collectPyPI(ctx context.Context, file string, staging string, baseline baselineSet, deps Deps) (collectResult, error) {
	if file == "" {
		file = "requirements.txt"
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return collectResult{}, err
	}
	if err := infof(deps, "读取配置文件: %s", abs); err != nil {
		return collectResult{}, err
	}
	if _, err := runCommand(ctx, deps, filepath.Dir(abs), nil, "python", "-m", "pip", "download", "--dest", staging, "-r", abs); err != nil {
		return collectResult{}, err
	}
	matches, err := packageFiles(staging, []string{".whl", ".tar.gz", ".zip"})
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
