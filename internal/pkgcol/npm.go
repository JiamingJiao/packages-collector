package pkgcol

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type npmLock struct {
	Packages     map[string]npmPackage `json:"packages"`
	Dependencies map[string]npmDep     `json:"dependencies"`
}

type npmPackage struct {
	Version              string            `json:"version"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

type npmDep struct {
	Version      string            `json:"version"`
	Dependencies map[string]npmDep `json:"dependencies"`
}

func collectNPM(ctx context.Context, file string, staging string, baseline baselineSet, deps Deps, verbose bool) (collectResult, error) {
	abs, err := prepareNPMLock(ctx, file, staging, deps)
	if err != nil {
		return collectResult{}, err
	}
	items, err := parseNPMLock(abs)
	if err != nil {
		return collectResult{}, err
	}
	items, err = filterNamedVersions("npm", items, baseline, deps)
	if err != nil {
		return collectResult{}, err
	}
	assetIndexes, assetFiles, err := collectNPMAssets(ctx, abs, staging, items, deps, verbose)
	if err != nil {
		return collectResult{}, err
	}
	files := map[string]string{}
	for name, path := range assetFiles {
		files[name] = path
	}
	packages := make([]Package, 0, len(items))
	for _, it := range items {
		before, _ := filepath.Glob(filepath.Join(staging, "*.tgz"))
		if _, err := runCommand(ctx, deps, staging, nil, "npm", "pack", it.Name+"@"+it.Version, "--prefer-offline"); err != nil {
			return collectResult{}, err
		}
		tgz, err := newestTGZ(staging, before)
		if err != nil {
			return collectResult{}, err
		}
		name := "npm/" + filepath.Base(tgz)
		if err := infof(deps, "纳入归档: npm %s %s %s", it.Name, it.Version, name); err != nil {
			return collectResult{}, err
		}
		files[name] = tgz
		packages = append(packages, Package{Manager: "npm", Name: it.Name, Version: it.Version, Filename: name, AssetsFilename: assetIndexes[npmCoordinateKey(it.Name, it.Version)], Metadata: map[string]string{}})
	}
	return collectResult{Packages: packages, Files: files}, nil
}

// prepareNPMLock 准备 npm lockfile, 输入参数为上下文, 配置文件路径, 暂存目录和依赖, 输出 lockfile 绝对路径.
func prepareNPMLock(ctx context.Context, file string, staging string, deps Deps) (string, error) {
	if file == "" {
		file = "package-lock.json"
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	if filepath.Base(abs) == "package.json" {
		if err := infof(deps, "读取包管理清单: %s", abs); err != nil {
			return "", err
		}
		solveDir := filepath.Join(staging, "npm-solve")
		if err := os.MkdirAll(solveDir, 0755); err != nil {
			return "", err
		}
		if err := copyFile(filepath.Join(solveDir, "package.json"), abs); err != nil {
			return "", err
		}
		if _, err := runCommand(ctx, deps, solveDir, nil, "npm", "install", "--package-lock-only", "--ignore-scripts", "--prefer-offline"); err != nil {
			return "", err
		}
		abs = filepath.Join(solveDir, "package-lock.json")
		if err := infof(deps, "生成包管理清单: %s", abs); err != nil {
			return "", err
		}
		return abs, nil
	}
	if err := infof(deps, "读取包管理清单: %s", abs); err != nil {
		return "", err
	}
	return abs, nil
}

type namedVersion struct{ Name, Version string }

func parseNPMLock(path string) ([]namedVersion, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lock npmLock
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, err
	}
	seen := map[string]namedVersion{}
	for p, pkg := range lock.Packages {
		if p == "" || pkg.Version == "" {
			continue
		}
		name := strings.TrimPrefix(p, "node_modules/")
		if i := strings.LastIndex(name, "node_modules/"); i >= 0 {
			name = name[i+len("node_modules/"):]
		}
		seen[name+"@"+pkg.Version] = namedVersion{name, pkg.Version}
	}
	walkNPMDeps(lock.Dependencies, seen)
	out := make([]namedVersion, 0, len(seen))
	for _, it := range seen {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name+out[i].Version < out[j].Name+out[j].Version })
	return out, nil
}

func walkNPMDeps(deps map[string]npmDep, seen map[string]namedVersion) {
	for name, pkg := range deps {
		if pkg.Version != "" {
			seen[name+"@"+pkg.Version] = namedVersion{name, pkg.Version}
		}
		walkNPMDeps(pkg.Dependencies, seen)
	}
}

func newestTGZ(dir string, before []string) (string, error) {
	all, err := filepath.Glob(filepath.Join(dir, "*.tgz"))
	if err != nil {
		return "", err
	}
	old := map[string]bool{}
	for _, p := range before {
		old[p] = true
	}
	for _, p := range all {
		if !old[p] {
			return p, nil
		}
	}
	if len(all) == 1 {
		return all[0], nil
	}
	return "", errors.New("npm pack 未生成 tgz 文件")
}
