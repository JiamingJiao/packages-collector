package pkgcol

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

type baselineSet struct {
	coordinates map[string]bool
	filenames   map[string]bool
}

// loadBaselineSet 读取 collect 的 manifest 基线, 输入参数为包管理器, collect 选项和依赖, 输出包身份集合.
func loadBaselineSet(manager string, opts CollectOptions, deps Deps) (baselineSet, error) {
	set := baselineSet{coordinates: map[string]bool{}, filenames: map[string]bool{}}
	if opts.BaselineManifest == "" {
		return set, nil
	}
	if err := infof(deps, "读取基线 manifest: %s", opts.BaselineManifest); err != nil {
		return baselineSet{}, err
	}
	manifest, err := readManifestFile(opts.BaselineManifest)
	if err != nil {
		return baselineSet{}, err
	}
	for _, pkg := range manifest.Packages {
		if pkg.Manager != manager {
			continue
		}
		if pkg.Filename != "" {
			set.filenames[filenameKey(pkg.Manager, pkg.Filename)] = true
		}
		set.coordinates[packageCoordinateKey(pkg)] = true
	}
	if err := infof(deps, "基线包数量: %d", len(set.coordinates)); err != nil {
		return baselineSet{}, err
	}
	return set, nil
}

// readManifestFile 读取 manifest.json 文件, 输入参数为文件路径, 输出 manifest 和错误.
func readManifestFile(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, err
	}
	if manifest.Schema != 1 {
		return Manifest{}, errors.New("不支持的 manifest schema")
	}
	return manifest, nil
}

// packageCoordinateKey 返回包坐标身份, 输入参数为包记录, 输出比较用字符串.
func packageCoordinateKey(pkg Package) string {
	name := normalizePackageName(pkg.Manager, pkg.Name)
	key := pkg.Manager + "\x00" + name + "\x00" + pkg.Version
	if pkg.Manager == "conda" {
		key += "\x00" + pkg.Metadata["build"] + "\x00" + pkg.Metadata["platform"] + "\x00" + pkg.Metadata["channel"]
	}
	return key
}

// namedVersionKey 返回仅含名称和版本的包身份, 输入参数为包管理器, 包名和版本, 输出比较用字符串.
func namedVersionKey(manager string, name string, version string) string {
	return packageCoordinateKey(Package{Manager: manager, Name: name, Version: version, Metadata: map[string]string{}})
}

// condaPackageKey 返回 Conda 包身份, 输入参数为 Conda 包, 输出比较用字符串.
func condaPackageKey(pkg condaPackage) string {
	return packageCoordinateKey(Package{
		Manager:  "conda",
		Name:     pkg.Name,
		Version:  pkg.Version,
		Filename: "conda/" + pkg.Filename,
		Metadata: map[string]string{"build": pkg.Build, "platform": pkg.Platform, "channel": pkg.Channel},
	})
}

// filenameKey 返回包文件身份, 输入参数为包管理器和归档内文件名, 输出比较用字符串.
func filenameKey(manager string, filename string) string {
	return manager + "\x00" + filename
}

// normalizePackageName 规范化包名, 输入参数为包管理器和包名, 输出用于比较的包名.
func normalizePackageName(manager string, name string) string {
	switch manager {
	case "pypi":
		name = strings.ToLower(name)
		name = strings.ReplaceAll(name, "_", "-")
		name = strings.ReplaceAll(name, ".", "-")
		return name
	case "conda":
		return strings.ToLower(name)
	default:
		return name
	}
}

// filterNamedVersions 排除基线已有包, 输入参数为包管理器, 包列表, 基线集合和依赖, 输出过滤后的包列表.
func filterNamedVersions(manager string, items []namedVersion, baseline baselineSet, deps Deps) ([]namedVersion, error) {
	if len(baseline.coordinates) == 0 {
		return items, nil
	}
	filtered := make([]namedVersion, 0, len(items))
	for _, it := range items {
		if baseline.coordinates[namedVersionKey(manager, it.Name, it.Version)] {
			if err := infof(deps, "跳过基线已有包: %s %s %s", manager, it.Name, it.Version); err != nil {
				return nil, err
			}
			continue
		}
		filtered = append(filtered, it)
	}
	return filtered, nil
}
