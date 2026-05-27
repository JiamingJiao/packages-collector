package pkgcol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func Upload(ctx context.Context, archive string, cfg Config, deps Deps) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	staging, err := os.MkdirTemp("", "pkgcol-upload-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := infof(deps, "读取归档: %s", archive); err != nil {
		return err
	}
	manifest, err := extractArchive(archive, staging)
	if err != nil {
		return err
	}
	if err := infof(deps, "读取 manifest.json: %d 个包", len(manifest.Packages)); err != nil {
		return err
	}
	uploadedAssets := map[string]bool{}
	for _, pkg := range manifest.Packages {
		if err := validateArchiveName(pkg.Filename); err != nil {
			return err
		}
		path := filepath.Join(staging, filepath.FromSlash(pkg.Filename))
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("manifest 文件不存在: %s", pkg.Filename)
		}
		if err := infof(deps, "上传包: %s %s %s %s", pkg.Manager, pkg.Name, pkg.Version, pkg.Filename); err != nil {
			return err
		}
		switch pkg.Manager {
		case "npm":
			err = uploadNPM(ctx, path, cfg, deps)
			if err == nil && pkg.AssetsFilename != "" {
				err = uploadNPMAssets(ctx, pkg, staging, cfg, deps, uploadedAssets)
			}
		case "pypi":
			err = uploadPyPI(ctx, path, cfg, deps)
		case "go":
			err = uploadHTTP(ctx, path, registryURL(cfg, "go"), cfg, deps)
		case "conda":
			channel := pkg.Metadata["channel"]
			if channel == "" {
				return errors.New("conda 包缺少 channel 元数据")
			}
			err = uploadHTTP(ctx, path, registryURL(cfg, "conda")+"/"+url.PathEscape(channel)+"/"+url.PathEscape(filepath.Base(pkg.Filename)), cfg, deps)
		default:
			err = fmt.Errorf("未知包管理器: %s", pkg.Manager)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func validateConfig(cfg Config) error {
	if cfg.GiteaURL == "" {
		return errors.New("缺少 PKGCOL_GITEA_URL")
	}
	if cfg.Owner == "" {
		return errors.New("缺少 PKGCOL_GITEA_OWNER")
	}
	if cfg.Username == "" {
		return errors.New("缺少 PKGCOL_GITEA_USERNAME")
	}
	if cfg.Token == "" {
		return errors.New("缺少 PKGCOL_GITEA_TOKEN")
	}
	return nil
}

func uploadNPM(ctx context.Context, file string, cfg Config, deps Deps) error {
	tmp, err := os.MkdirTemp("", "pkgcol-npm-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	npmrc := filepath.Join(tmp, ".npmrc")
	if err := os.WriteFile(npmrc, []byte(npmRC(cfg)), 0600); err != nil {
		return err
	}
	_, err = runCommand(ctx, deps, filepath.Dir(file), []string{"NPM_CONFIG_USERCONFIG=" + npmrc}, "npm", "publish", file, "--registry", registryURL(cfg, "npm"))
	if isExistsError(err) {
		return nil
	}
	return err
}

// uploadNPMAssets 上传 npm 包资产实体和索引, 输入参数为上下文, 包记录, 解包目录, 配置, 依赖和已上传实体集合, 无输出值.
func uploadNPMAssets(ctx context.Context, pkg Package, staging string, cfg Config, deps Deps, uploaded map[string]bool) error {
	if err := validateArchiveName(pkg.AssetsFilename); err != nil {
		return err
	}
	indexPath := filepath.Join(staging, filepath.FromSlash(pkg.AssetsFilename))
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return fmt.Errorf("manifest 文件不存在: %s", pkg.AssetsFilename)
	}
	var index NPMAssetIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return err
	}
	for _, asset := range index.Assets {
		if err := validateArchiveName(asset.Filename); err != nil {
			return err
		}
		assetPath := filepath.Join(staging, filepath.FromSlash(asset.Filename))
		if err := validateNPMAssetFile(assetPath, asset); err != nil {
			return err
		}
		if !uploaded[asset.SHA256] {
			if err := uploadHTTP(ctx, assetPath, genericPackageURL(cfg, "npm-asset-blob-sha256", asset.SHA256, "blob"), cfg, deps); err != nil {
				return err
			}
			uploaded[asset.SHA256] = true
		}
	}
	return uploadHTTP(ctx, indexPath, genericPackageURL(cfg, npmAssetIndexPackageName(pkg.Name), npmAssetIndexVersion(index), "assets.json"), cfg, deps)
}

// validateNPMAssetFile 校验 npm 资产实体文件, 输入参数为文件路径和资产记录, 无输出值.
func validateNPMAssetFile(path string, asset NPMAsset) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("manifest 文件不存在: %s", asset.Filename)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != asset.SHA256 {
		return fmt.Errorf("npm asset sha256 不匹配: %s", asset.Filename)
	}
	if n != asset.Size {
		return fmt.Errorf("npm asset size 不匹配: %s", asset.Filename)
	}
	return nil
}

// genericPackageURL 构造 Gitea Generic Package Registry URL, 输入参数为配置, 包名, 版本和文件名, 输出上传 URL.
func genericPackageURL(cfg Config, packageName string, packageVersion string, fileName string) string {
	return registryURL(cfg, "generic") + "/" + url.PathEscape(packageName) + "/" + url.PathEscape(packageVersion) + "/" + url.PathEscape(fileName)
}

// npmAssetIndexPackageName 返回 npm 资产索引 generic 包名, 输入参数为 npm 包名, 输出 generic 包名.
func npmAssetIndexPackageName(name string) string {
	return "npm-asset-index-" + npmSafeFilePart(name)
}

// npmAssetIndexVersion 返回 npm 资产索引版本, 输入参数为资产索引, 输出带平台架构的版本.
func npmAssetIndexVersion(index NPMAssetIndex) string {
	return index.Version + "+" + index.OS + "." + index.Arch
}

func npmRC(cfg Config) string {
	u := strings.TrimPrefix(strings.TrimPrefix(registryURL(cfg, "npm"), "https:"), "http:")
	return "registry=" + registryURL(cfg, "npm") + "\n" + u + ":_authToken=" + cfg.Token + "\nalways-auth=true\n"
}

func uploadPyPI(ctx context.Context, file string, cfg Config, deps Deps) error {
	env := []string{"TWINE_USERNAME=" + cfg.Username, "TWINE_PASSWORD=" + cfg.Token, "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8"}
	_, err := runCommand(ctx, deps, filepath.Dir(file), env, "twine", "upload", "--repository-url", registryURL(cfg, "pypi"), file)
	if isExistsError(err) {
		return nil
	}
	return err
}

func uploadHTTP(ctx context.Context, file string, rawURL string, cfg Config, deps Deps) error {
	if err := infof(deps, "上传目标: %s", rawURL); err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.SetBasicAuth(cfg.Username, cfg.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusConflict {
		return nil
	}
	return fmt.Errorf("上传失败: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
}

func isExistsError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, token := range []string{"409", "conflict", "already exists", "previously published", "cannot publish over"} {
		if strings.Contains(msg, token) {
			return true
		}
	}
	return false
}
