package pkgcol

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallNPMAssets 按 lockfile 下载并还原 npm assets, 输入参数为上下文, lockfile, 配置和依赖, 无输出值.
func InstallNPMAssets(ctx context.Context, lockfile string, cfg Config, deps Deps) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	lock, err := readNPMLock(lockfile)
	if err != nil {
		return err
	}
	items, err := parseNPMLock(lockfile)
	if err != nil {
		return err
	}
	packageDirs := npmPackageDirsByCoordinate(lock)
	cacheDir := ""
	for _, it := range items {
		index, err := downloadNPMAssetIndex(ctx, cfg, it.Name, it.Version)
		if err != nil {
			return err
		}
		if err := validateNPMAssetIndex(index, it.Name, it.Version); err != nil {
			return err
		}
		if len(index.Assets) == 0 {
			continue
		}
		if err := infof(deps, "安装 npm assets: %s %s %d 个", it.Name, it.Version, len(index.Assets)); err != nil {
			return err
		}
		dirs := packageDirs[npmCoordinateKey(it.Name, it.Version)]
		if err := installNPMAssetIndex(ctx, index, dirs, filepath.Dir(lockfile), &cacheDir, cfg, deps); err != nil {
			return err
		}
	}
	return nil
}

// NPMInstall 执行离线 npm 安装并还原 npm assets, 输入参数为上下文, 配置和依赖, 无输出值.
func NPMInstall(ctx context.Context, cfg Config, deps Deps) error {
	lockfile, err := filepath.Abs("package-lock.json")
	if err != nil {
		return err
	}
	if _, err := runCommand(ctx, deps, filepath.Dir(lockfile), nil, "npm", "ci", "--ignore-scripts"); err != nil {
		return err
	}
	return InstallNPMAssets(ctx, lockfile, cfg, deps)
}

// npmPackageDirsByCoordinate 返回 lockfile 中每个包坐标对应的安装目录, 输入参数为 lock 结构, 输出包坐标到目录列表的映射.
func npmPackageDirsByCoordinate(lock npmLock) map[string][]string {
	out := map[string][]string{}
	for _, item := range npmPackagePaths(lock) {
		key := npmCoordinateKey(item.Name, item.Version)
		out[key] = append(out[key], filepath.FromSlash(item.PackageRel))
	}
	return out
}

// downloadNPMAssetIndex 下载 npm asset 索引, 输入参数为上下文, 配置, 包名和版本, 输出索引.
func downloadNPMAssetIndex(ctx context.Context, cfg Config, name string, version string) (NPMAssetIndex, error) {
	rawURL := genericPackageURL(cfg, npmAssetIndexPackageName(name), version+"+"+runtime.GOOS+"."+runtime.GOARCH, "assets.json")
	data, err := downloadHTTP(ctx, rawURL, cfg)
	if err != nil {
		if errors.Is(err, errHTTPNotFound) {
			return NPMAssetIndex{}, fmt.Errorf("npm 包缺少 asset 索引: %s %s %s %s", name, version, runtime.GOOS, runtime.GOARCH)
		}
		return NPMAssetIndex{}, err
	}
	var index NPMAssetIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return NPMAssetIndex{}, err
	}
	return index, nil
}

// validateNPMAssetIndex 校验 npm asset 索引适用于当前包和平台, 输入参数为索引, 包名和版本, 无输出值.
func validateNPMAssetIndex(index NPMAssetIndex, name string, version string) error {
	if index.Schema != 1 {
		return errors.New("不支持的 npm asset index schema")
	}
	if index.Manager != "npm" || index.Name != name || index.Version != version {
		return fmt.Errorf("npm asset index 包信息不匹配: %s %s", name, version)
	}
	if index.OS != runtime.GOOS || index.Arch != runtime.GOARCH {
		return fmt.Errorf("npm asset index 平台不匹配: %s %s", index.OS, index.Arch)
	}
	for _, asset := range index.Assets {
		if asset.Kind != "package-overlay" && asset.Kind != "cache-overlay" {
			return fmt.Errorf("未知 npm asset 类型: %s", asset.Kind)
		}
		if err := validateArchiveName(asset.Path); err != nil {
			return err
		}
		if asset.SHA256 == "" {
			return errors.New("npm asset 缺少 sha256")
		}
	}
	return nil
}

// installNPMAssetIndex 安装一个 npm asset 索引中的资产, 输入参数为上下文, 索引, 包目录, 项目目录, cache 指针, 配置和依赖, 无输出值.
func installNPMAssetIndex(ctx context.Context, index NPMAssetIndex, packageDirs []string, projectDir string, cacheDir *string, cfg Config, deps Deps) error {
	for _, asset := range index.Assets {
		data, err := downloadNPMAssetBlob(ctx, asset, cfg)
		if err != nil {
			return err
		}
		switch asset.Kind {
		case "package-overlay":
			if len(packageDirs) == 0 {
				return fmt.Errorf("node_modules 中缺少 npm 包目录, 请先执行 npm ci --ignore-scripts: %s %s", index.Name, index.Version)
			}
			for _, pkgDir := range packageDirs {
				root := filepath.Join(projectDir, "node_modules", pkgDir)
				if _, err := os.Stat(root); err != nil {
					return fmt.Errorf("node_modules 中缺少 npm 包目录, 请先执行 npm ci --ignore-scripts: %s %s", index.Name, index.Version)
				}
				target := filepath.Join(root, filepath.FromSlash(asset.Path))
				if err := writeNPMAssetFile(target, data); err != nil {
					return err
				}
			}
		case "cache-overlay":
			if *cacheDir == "" {
				dir, err := npmCacheDir(ctx, projectDir, deps)
				if err != nil {
					return err
				}
				*cacheDir = dir
			}
			target := filepath.Join(*cacheDir, filepath.FromSlash(asset.Path))
			if err := writeNPMAssetFile(target, data); err != nil {
				return err
			}
		}
	}
	return nil
}

// downloadNPMAssetBlob 下载并校验 npm asset 实体, 输入参数为上下文, asset 记录和配置, 输出实体内容.
func downloadNPMAssetBlob(ctx context.Context, asset NPMAsset, cfg Config) ([]byte, error) {
	rawURL := genericPackageURL(cfg, "npm-asset-blob-sha256", asset.SHA256, "blob")
	data, err := downloadHTTP(ctx, rawURL, cfg)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != asset.SHA256 {
		return nil, fmt.Errorf("npm asset sha256 不匹配: %s", asset.SHA256)
	}
	if int64(len(data)) != asset.Size {
		return nil, fmt.Errorf("npm asset size 不匹配: %s", asset.SHA256)
	}
	return data, nil
}

// npmCacheDir 查询 npm cache 目录, 输入参数为上下文, 项目目录和依赖, 输出 cache 目录.
func npmCacheDir(ctx context.Context, projectDir string, deps Deps) (string, error) {
	out, err := runCommand(ctx, deps, projectDir, nil, "npm", "config", "get", "cache")
	if err != nil {
		return "", err
	}
	cache := strings.TrimSpace(out)
	if cache == "" {
		return "", errors.New("npm cache 目录为空")
	}
	return cache, nil
}

// writeNPMAssetFile 写入 npm asset 文件, 输入参数为目标路径和内容, 无输出值.
func writeNPMAssetFile(target string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0644)
}

var errHTTPNotFound = errors.New("http not found")

// downloadHTTP 通过 HTTP GET 下载文件, 输入参数为上下文, URL 和配置, 输出响应内容.
func downloadHTTP(ctx context.Context, rawURL string, cfg Config) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(cfg.Username, cfg.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, errHTTPNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载失败: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}
