package pkgcol

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type npmAssetSnapshot struct {
	Path   string
	SHA256 string
	Size   int64
}

type npmPackagePath struct {
	Name       string
	Version    string
	PackageRel string
}

type npmAssetProgress struct {
	deps    Deps
	verbose bool
}

// collectNPMAssets 通过隔离 npm ci 捕获 npm 额外资产, 输入参数为上下文, lockfile, 暂存目录, 包列表和依赖, 输出索引文件和实体文件.
func collectNPMAssets(ctx context.Context, lockfile string, staging string, items []namedVersion, deps Deps, verbose bool) (map[string]string, map[string]string, error) {
	indexFiles := map[string]string{}
	files := map[string]string{}
	if len(items) == 0 {
		return indexFiles, files, nil
	}
	progress := npmAssetProgress{deps: deps, verbose: verbose}
	if err := progress.stage("准备隔离安装目录"); err != nil {
		return nil, nil, err
	}
	ignoreDir, err := os.MkdirTemp("", "pkgcol-npm-ignore-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(ignoreDir)
	realDir, err := os.MkdirTemp("", "pkgcol-npm-real-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(realDir)
	ignoreCache := filepath.Join(ignoreDir, ".npm-cache")
	realCache := filepath.Join(realDir, ".npm-cache")
	if err := prepareNPMInstallProject(lockfile, ignoreDir); err != nil {
		return nil, nil, err
	}
	if err := prepareNPMInstallProject(lockfile, realDir); err != nil {
		return nil, nil, err
	}
	if err := progress.stage("执行基准安装"); err != nil {
		return nil, nil, err
	}
	if _, err := runCommand(ctx, deps, ignoreDir, []string{"NPM_CONFIG_CACHE=" + ignoreCache}, "npm", "ci", "--ignore-scripts", "--prefer-offline"); err != nil {
		return nil, nil, err
	}
	if err := progress.stage("执行真实安装"); err != nil {
		return nil, nil, err
	}
	if _, err := runCommand(ctx, deps, realDir, []string{"NPM_CONFIG_CACHE=" + realCache}, "npm", "ci", "--foreground-scripts", "--prefer-offline"); err != nil {
		return nil, nil, err
	}
	if err := progress.stage("扫描 node_modules"); err != nil {
		return nil, nil, err
	}
	ignoreNodeModules, err := snapshotDir(filepath.Join(ignoreDir, "node_modules"), progress)
	if err != nil {
		return nil, nil, err
	}
	realNodeModules, err := snapshotDir(filepath.Join(realDir, "node_modules"), progress)
	if err != nil {
		return nil, nil, err
	}
	if err := progress.stage("扫描 npm cache"); err != nil {
		return nil, nil, err
	}
	ignoreCacheFiles, err := snapshotDir(ignoreCache, progress)
	if err != nil {
		return nil, nil, err
	}
	realCacheFiles, err := snapshotDir(realCache, progress)
	if err != nil {
		return nil, nil, err
	}
	lock, err := readNPMLock(lockfile)
	if err != nil {
		return nil, nil, err
	}
	indexes := emptyNPMAssetIndexes(items)
	packagePaths := npmPackagePaths(lock)
	if err := progress.stage("比较 node_modules"); err != nil {
		return nil, nil, err
	}
	changedNodeModules, err := changedSnapshotPaths(ignoreNodeModules, realNodeModules, progress)
	if err != nil {
		return nil, nil, err
	}
	for _, rel := range changedNodeModules {
		pkg, assetPath, ok := matchNPMAssetPackage(rel, packagePaths)
		if !ok {
			continue
		}
		key := npmCoordinateKey(pkg.Name, pkg.Version)
		index, ok := indexes[key]
		if !ok {
			continue
		}
		asset, err := addNPMAssetBlob(filepath.Join(realDir, "node_modules", filepath.FromSlash(rel)), "package-overlay", assetPath, staging, files, progress)
		if err != nil {
			return nil, nil, err
		}
		index.Assets = append(index.Assets, asset)
	}
	if err := progress.stage("比较 npm cache"); err != nil {
		return nil, nil, err
	}
	changedCacheFiles, err := changedSnapshotPaths(ignoreCacheFiles, realCacheFiles, progress)
	if err != nil {
		return nil, nil, err
	}
	for _, rel := range changedCacheFiles {
		asset, err := addNPMAssetBlob(filepath.Join(realCache, filepath.FromSlash(rel)), "cache-overlay", rel, staging, files, progress)
		if err != nil {
			return nil, nil, err
		}
		for _, index := range indexes {
			index.Assets = append(index.Assets, asset)
		}
	}
	if err := progress.stage("写入 asset 索引"); err != nil {
		return nil, nil, err
	}
	for key, index := range indexes {
		sort.Slice(index.Assets, func(i, j int) bool {
			return index.Assets[i].Kind+index.Assets[i].Path < index.Assets[j].Kind+index.Assets[j].Path
		})
		name := filepath.ToSlash(filepath.Join("npm-assets", "indexes", npmSafeFilePart(key)+".json"))
		path := filepath.Join(staging, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, nil, err
		}
		data, err := json.MarshalIndent(index, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		if err := progress.detail("正在写入文件: %s", name); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return nil, nil, err
		}
		indexFiles[key] = name
		files[name] = path
	}
	return indexFiles, files, nil
}

// stage 输出 npm assets 捕获阶段进度, 输入参数为阶段格式和参数, 输出写入错误.
func (p npmAssetProgress) stage(format string, args ...any) error {
	return infof(p.deps, "捕获 npm assets: "+format, args...)
}

// detail 在 verbose 模式输出 npm assets 文件级进度, 输入参数为格式和参数, 输出写入错误.
func (p npmAssetProgress) detail(format string, args ...any) error {
	if !p.verbose {
		return nil
	}
	return infof(p.deps, format, args...)
}

// prepareNPMInstallProject 准备隔离 npm ci 项目, 输入参数为 lockfile 和目标目录, 无输出值.
func prepareNPMInstallProject(lockfile string, dir string) error {
	if err := copyFile(filepath.Join(dir, "package-lock.json"), lockfile); err != nil {
		return err
	}
	packageJSON := filepath.Join(filepath.Dir(lockfile), "package.json")
	if _, err := os.Stat(packageJSON); err == nil {
		return copyFile(filepath.Join(dir, "package.json"), packageJSON)
	}
	lock, err := readNPMLock(lockfile)
	if err != nil {
		return err
	}
	root := lock.Packages[""]
	packageJSONData := map[string]any{"private": true}
	if root.Dependencies != nil {
		packageJSONData["dependencies"] = root.Dependencies
	}
	if root.DevDependencies != nil {
		packageJSONData["devDependencies"] = root.DevDependencies
	}
	if root.OptionalDependencies != nil {
		packageJSONData["optionalDependencies"] = root.OptionalDependencies
	}
	data, err := json.MarshalIndent(packageJSONData, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "package.json"), data, 0644)
}

// readNPMLock 读取 npm lockfile, 输入参数为路径, 输出 lock 结构.
func readNPMLock(path string) (npmLock, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return npmLock{}, err
	}
	var lock npmLock
	if err := json.Unmarshal(data, &lock); err != nil {
		return npmLock{}, err
	}
	return lock, nil
}

// emptyNPMAssetIndexes 为包列表创建空资产索引, 输入参数为包列表, 输出按包坐标索引的资产索引.
func emptyNPMAssetIndexes(items []namedVersion) map[string]*NPMAssetIndex {
	indexes := map[string]*NPMAssetIndex{}
	for _, it := range items {
		key := npmCoordinateKey(it.Name, it.Version)
		indexes[key] = &NPMAssetIndex{Schema: 1, Manager: "npm", Name: it.Name, Version: it.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Assets: []NPMAsset{}}
	}
	return indexes
}

// npmPackagePaths 返回 lockfile 中的包路径映射, 输入参数为 lock 结构, 输出包路径列表.
func npmPackagePaths(lock npmLock) []npmPackagePath {
	var paths []npmPackagePath
	for p, pkg := range lock.Packages {
		if p == "" || pkg.Version == "" {
			continue
		}
		rel := strings.TrimPrefix(filepath.ToSlash(p), "node_modules/")
		name := rel
		if i := strings.LastIndex(name, "node_modules/"); i >= 0 {
			name = name[i+len("node_modules/"):]
		}
		paths = append(paths, npmPackagePath{Name: name, Version: pkg.Version, PackageRel: rel})
	}
	sort.Slice(paths, func(i, j int) bool { return len(paths[i].PackageRel) > len(paths[j].PackageRel) })
	return paths
}

// matchNPMAssetPackage 将 node_modules 相对路径归属到 npm 包, 输入参数为文件路径和包路径列表, 输出包信息和包内路径.
func matchNPMAssetPackage(rel string, paths []npmPackagePath) (npmPackagePath, string, bool) {
	rel = filepath.ToSlash(rel)
	for _, pkg := range paths {
		if rel == pkg.PackageRel {
			return pkg, "", true
		}
		prefix := pkg.PackageRel + "/"
		if strings.HasPrefix(rel, prefix) {
			return pkg, strings.TrimPrefix(rel, prefix), true
		}
	}
	return npmPackagePath{}, "", false
}

// snapshotDir 计算目录内普通文件快照, 输入参数为目录, 输出相对路径到文件快照的映射.
func snapshotDir(root string, progress npmAssetProgress) (map[string]npmAssetSnapshot, error) {
	out := map[string]npmAssetSnapshot{}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return out, nil
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if err := progress.detail("正在扫描文件: %s", rel); err != nil {
			return err
		}
		hash, err := fileSHA256(path)
		if err != nil {
			return err
		}
		out[rel] = npmAssetSnapshot{Path: rel, SHA256: hash, Size: info.Size()}
		return nil
	})
	return out, err
}

// changedSnapshotPaths 返回新增或内容变化的路径, 输入参数为基线和目标快照, 输出排序后的相对路径.
func changedSnapshotPaths(base map[string]npmAssetSnapshot, target map[string]npmAssetSnapshot, progress npmAssetProgress) ([]string, error) {
	var paths []string
	for rel, item := range target {
		if err := progress.detail("正在比较文件: %s", rel); err != nil {
			return nil, err
		}
		if old, ok := base[rel]; !ok || old.SHA256 != item.SHA256 {
			paths = append(paths, rel)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// addNPMAssetBlob 将资产实体加入归档文件表, 输入参数为源文件, 类型, 路径, 暂存目录和文件表, 输出资产记录.
func addNPMAssetBlob(src string, kind string, assetPath string, staging string, files map[string]string, progress npmAssetProgress) (NPMAsset, error) {
	hash, err := fileSHA256(src)
	if err != nil {
		return NPMAsset{}, err
	}
	info, err := os.Stat(src)
	if err != nil {
		return NPMAsset{}, err
	}
	name := filepath.ToSlash(filepath.Join("npm-assets", "blobs", "sha256", hash))
	dst := filepath.Join(staging, filepath.FromSlash(name))
	if _, ok := files[name]; !ok {
		if err := progress.detail("正在写入文件: %s", name); err != nil {
			return NPMAsset{}, err
		}
		if err := copyFile(dst, src); err != nil {
			return NPMAsset{}, err
		}
	}
	files[name] = dst
	return NPMAsset{Kind: kind, Path: filepath.ToSlash(assetPath), SHA256: hash, Filename: name, Size: info.Size()}, nil
}

// fileSHA256 计算文件 sha256, 输入参数为文件路径, 输出 hex 编码摘要.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// npmCoordinateKey 返回 npm 包坐标键, 输入参数为包名和版本, 输出字符串键.
func npmCoordinateKey(name string, version string) string {
	return name + "@" + version
}

// npmSafeFilePart 将任意文本转为安全文件名片段, 输入参数为文本, 输出安全文件名.
func npmSafeFilePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
			continue
		}
		b.WriteString(fmt.Sprintf("_%x_", r))
	}
	return b.String()
}
