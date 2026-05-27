package pkgcol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type condaInfo struct {
	PkgsDirs []string `json:"pkgs_dirs"`
}

type condaPackage struct {
	URL      string
	Filename string
	Name     string
	Version  string
	Build    string
	Platform string
	Channel  string
}

// collectConda 从 Conda explicit 清单收集真实包文件, 输入参数为上下文, 清单路径, 临时目录和依赖, 输出收集结果和错误.
func collectConda(ctx context.Context, file string, staging string, baseline baselineSet, deps Deps) (collectResult, error) {
	explicit, err := loadCondaExplicit(ctx, file, staging, deps)
	if err != nil {
		return collectResult{}, err
	}
	packages, err := parseCondaExplicit(explicit)
	if err != nil {
		return collectResult{}, err
	}
	if len(baseline.coordinates) > 0 {
		filtered := make([]condaPackage, 0, len(packages))
		for _, pkg := range packages {
			if baseline.coordinates[condaPackageKey(pkg)] {
				if err := infof(deps, "跳过基线已有包: conda %s %s", pkg.Name, pkg.Version); err != nil {
					return collectResult{}, err
				}
				continue
			}
			filtered = append(filtered, pkg)
		}
		packages = filtered
	}
	if len(packages) == 0 {
		return collectResult{Packages: []Package{}, Files: map[string]string{}}, nil
	}
	info, err := loadCondaInfo(ctx, deps)
	if err != nil {
		return collectResult{}, err
	}
	missing := missingCondaPackages(packages, info.PkgsDirs)
	if len(missing) > 0 {
		spec := filepath.Join(staging, "conda-missing-explicit.txt")
		if err := writeCondaExplicit(spec, missing); err != nil {
			return collectResult{}, err
		}
		if _, err := runCommand(ctx, deps, staging, nil, "conda", "create", "--download-only", "--yes", "--prefix", filepath.Join(staging, "conda-download"), "--file", spec); err != nil {
			return collectResult{}, err
		}
	}
	files := map[string]string{}
	resultPackages := make([]Package, 0, len(packages))
	for _, pkg := range packages {
		src := findCondaPackageFile(pkg.Filename, info.PkgsDirs)
		if src == "" {
			return collectResult{}, fmt.Errorf("conda 包未找到: %s", pkg.Filename)
		}
		archiveName := "conda/" + pkg.Filename
		if err := infof(deps, "纳入归档: conda %s %s %s", pkg.Name, pkg.Version, archiveName); err != nil {
			return collectResult{}, err
		}
		files[archiveName] = src
		resultPackages = append(resultPackages, Package{
			Manager:  "conda",
			Name:     pkg.Name,
			Version:  pkg.Version,
			Filename: archiveName,
			Metadata: map[string]string{"build": pkg.Build, "platform": pkg.Platform, "channel": pkg.Channel},
		})
	}
	sort.Slice(resultPackages, func(i, j int) bool { return resultPackages[i].Filename < resultPackages[j].Filename })
	return collectResult{Packages: resultPackages, Files: files}, nil
}

// loadCondaExplicit 读取 Conda explicit 清单, 输入参数为上下文, 清单路径, 暂存目录和依赖, 输出清单文本和错误.
func loadCondaExplicit(ctx context.Context, file string, staging string, deps Deps) (string, error) {
	if file == "" {
		out, err := runCommand(ctx, deps, staging, nil, "conda", "list", "--explicit")
		if err != nil {
			return "", err
		}
		explicit := filepath.Join(staging, "conda-explicit.txt")
		if err := os.WriteFile(explicit, []byte(out), 0644); err != nil {
			return "", err
		}
		if err := infof(deps, "生成包管理清单: %s", explicit); err != nil {
			return "", err
		}
		return out, nil
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	if err := infof(deps, "读取包管理清单: %s", abs); err != nil {
		return "", err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// loadCondaInfo 读取 Conda package cache 目录, 输入参数为上下文和依赖, 输出 Conda 信息和错误.
func loadCondaInfo(ctx context.Context, deps Deps) (condaInfo, error) {
	out, err := runCommand(ctx, deps, "", nil, "conda", "info", "--json")
	if err != nil {
		return condaInfo{}, err
	}
	var info condaInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return condaInfo{}, err
	}
	if len(info.PkgsDirs) == 0 {
		return condaInfo{}, errors.New("conda info 缺少 pkgs_dirs")
	}
	return info, nil
}

// parseCondaExplicit 解析 Conda explicit 清单, 输入参数为清单文本, 输出包列表和错误.
func parseCondaExplicit(input string) ([]condaPackage, error) {
	var packages []condaPackage
	for _, line := range strings.Split(input, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || line == "@EXPLICIT" {
			continue
		}
		pkg, err := parseCondaPackageURL(line)
		if err != nil {
			return nil, err
		}
		packages = append(packages, pkg)
	}
	if len(packages) == 0 {
		return nil, errors.New("conda explicit 清单没有包")
	}
	return packages, nil
}

// parseCondaPackageURL 解析 Conda 包 URL, 输入参数为 explicit 行, 输出包信息和错误.
func parseCondaPackageURL(line string) (condaPackage, error) {
	rawURL := strings.SplitN(line, "#", 2)[0]
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return condaPackage{}, err
	}
	filename := path.Base(parsed.Path)
	if filename == "." || filename == "/" {
		filename = filepath.Base(rawURL)
	}
	name, version, build, err := parseCondaFilename(filename)
	if err != nil {
		return condaPackage{}, err
	}
	platform := path.Base(path.Dir(parsed.Path))
	channel := condaChannel(parsed)
	if platform == "." || platform == "/" || channel == "" {
		return condaPackage{}, fmt.Errorf("conda 包缺少 channel 或 platform: %s", line)
	}
	return condaPackage{URL: rawURL, Filename: filename, Name: name, Version: version, Build: build, Platform: platform, Channel: channel}, nil
}

// parseCondaFilename 解析 Conda 包文件名, 输入参数为文件名, 输出包名, 版本, build 和错误.
func parseCondaFilename(filename string) (string, string, string, error) {
	base := strings.TrimSuffix(filename, ".conda")
	if base == filename {
		base = strings.TrimSuffix(filename, ".tar.bz2")
	}
	if base == filename {
		return "", "", "", fmt.Errorf("不是 Conda 包文件: %s", filename)
	}
	buildAt := strings.LastIndex(base, "-")
	if buildAt < 0 {
		return "", "", "", fmt.Errorf("无法解析 Conda 包文件名: %s", filename)
	}
	nameVersion := base[:buildAt]
	versionAt := strings.LastIndex(nameVersion, "-")
	if versionAt < 0 {
		return "", "", "", fmt.Errorf("无法解析 Conda 包文件名: %s", filename)
	}
	return nameVersion[:versionAt], nameVersion[versionAt+1:], base[buildAt+1:], nil
}

// condaChannel 从 Conda 包 URL 推断 channel, 输入参数为 URL, 输出 channel 名称.
func condaChannel(parsed *url.URL) string {
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 3 {
		return ""
	}
	if parsed.Host == "conda.anaconda.org" {
		return parts[0]
	}
	if strings.Contains(parsed.Host, "repo.anaconda.com") && parts[0] == "pkgs" {
		return parts[1]
	}
	return strings.Join(parts[:len(parts)-2], "/")
}

// missingCondaPackages 找出 cache 中缺失的 Conda 包, 输入参数为包列表和 cache 目录, 输出缺失包列表.
func missingCondaPackages(packages []condaPackage, pkgsDirs []string) []condaPackage {
	var missing []condaPackage
	for _, pkg := range packages {
		if findCondaPackageFile(pkg.Filename, pkgsDirs) == "" {
			missing = append(missing, pkg)
		}
	}
	return missing
}

// findCondaPackageFile 在 Conda cache 中查找包文件, 输入参数为文件名和 cache 目录, 输出文件路径.
func findCondaPackageFile(filename string, pkgsDirs []string) string {
	for _, dir := range pkgsDirs {
		path := filepath.Join(dir, filename)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return ""
}

// writeCondaExplicit 写入缺失包 explicit 清单, 输入参数为路径和包列表, 输出错误.
func writeCondaExplicit(file string, packages []condaPackage) error {
	var b strings.Builder
	b.WriteString("@EXPLICIT\n")
	for _, pkg := range packages {
		b.WriteString(pkg.URL)
		b.WriteByte('\n')
	}
	return os.WriteFile(file, []byte(b.String()), 0644)
}
