package pkgcol

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeDeps struct {
	now     time.Time
	stdin   *strings.Reader
	stdout  bytes.Buffer
	calls   []commandCall
	handler func(commandCall) (string, error)
}

type commandCall struct {
	Dir  string
	Env  []string
	Name string
	Args []string
}

// writeTestNPMInstall 写入测试用 npm ci 安装结果, 输入参数为命令调用, 输出错误.
func writeTestNPMInstall(call commandCall) error {
	for _, rel := range []string{
		filepath.Join("node_modules", "left-pad", "index.js"),
		filepath.Join("node_modules", "right-pad", "index.js"),
		filepath.Join("node_modules", "@scope", "pkg", "index.js"),
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(call.Dir, rel)), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(call.Dir, rel), []byte("base"), 0644); err != nil {
			return err
		}
	}
	if len(call.Args) > 1 && call.Args[1] == "--ignore-scripts" {
		return nil
	}
	extra := filepath.Join(call.Dir, "node_modules", "left-pad", "vendor", "tool.bin")
	if err := os.MkdirAll(filepath.Dir(extra), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(extra, []byte("asset"), 0644); err != nil {
		return err
	}
	cache := envValue(call.Env, "NPM_CONFIG_CACHE")
	if cache == "" {
		return nil
	}
	cacheFile := filepath.Join(cache, "_cacache", "postinstall.bin")
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0755); err != nil {
		return err
	}
	return os.WriteFile(cacheFile, []byte("cache"), 0644)
}

// envValue 读取测试命令环境变量, 输入参数为环境变量列表和键, 输出变量值.
func envValue(env []string, key string) string {
	prefix := key + "="
	for _, item := range env {
		if strings.HasPrefix(item, prefix) {
			return strings.TrimPrefix(item, prefix)
		}
	}
	return ""
}

func (f *fakeDeps) RunCommand(ctx context.Context, dir string, env []string, output io.Writer, name string, args ...string) (string, error) {
	call := commandCall{Dir: dir, Env: append([]string{}, env...), Name: name, Args: append([]string{}, args...)}
	f.calls = append(f.calls, call)
	if f.handler != nil {
		out, err := f.handler(call)
		if out != "" {
			if _, writeErr := io.WriteString(output, out); writeErr != nil {
				return out, writeErr
			}
		}
		return out, err
	}
	return "", nil
}

func (f *fakeDeps) Now() time.Time {
	if f.now.IsZero() {
		return time.Date(2026, 4, 29, 0, 0, 0, 0, time.UTC)
	}
	return f.now
}

func (f *fakeDeps) Stdin() io.Reader {
	if f.stdin == nil {
		return strings.NewReader("")
	}
	return f.stdin
}

func (f *fakeDeps) Stdout() io.Writer { return &f.stdout }

func TestCollectNPMCreatesArchiveFromLockfile(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0","@scope/pkg":"2.0.0"}},"node_modules/left-pad":{"version":"1.3.0"},"node_modules/@scope/pkg":{"version":"2.0.0"}}}`
	if err := os.WriteFile("package-lock.json", []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name == "npm" && call.Args[0] == "ci" {
			return "", writeTestNPMInstall(call)
		}
		if call.Name != "npm" || !reflect.DeepEqual(call.Args[:1], []string{"pack"}) {
			t.Fatalf("unexpected command: %#v", call)
		}
		filename := "left-pad-1.3.0.tgz"
		if call.Args[1] == "@scope/pkg@2.0.0" {
			filename = "scope-pkg-2.0.0.tgz"
		}
		return filename, os.WriteFile(filepath.Join(call.Dir, filename), []byte("tgz"), 0644)
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "npm", Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	if len(manifest.Packages) != 2 {
		t.Fatalf("packages length = %d", len(manifest.Packages))
	}
	assertHasFile(t, files, "manifest.json")
	assertHasFile(t, files, "npm/left-pad-1.3.0.tgz")
	assertHasFile(t, files, "npm/scope-pkg-2.0.0.tgz")
	if manifest.Packages[0].AssetsFilename == "" {
		t.Fatalf("npm package missing assets index: %#v", manifest.Packages[0])
	}
	assertHasFile(t, files, manifest.Packages[0].AssetsFilename)
	var assetIndex NPMAssetIndex
	if err := json.Unmarshal(files[manifest.Packages[0].AssetsFilename], &assetIndex); err != nil {
		t.Fatal(err)
	}
	if len(assetIndex.Assets) == 0 {
		t.Fatalf("expected npm assets, got %#v", assetIndex)
	}
	assertHasFile(t, files, assetIndex.Assets[0].Filename)
	if manifest.CreatedBy != "pkgcol" || manifest.Schema != 1 {
		t.Fatalf("bad manifest: %#v", manifest)
	}
	assertStdoutContains(t, deps, "包管理器: npm")
	assertStdoutContains(t, deps, "读取包管理清单: "+filepath.Join(dir, "package-lock.json"))
	assertStdoutContains(t, deps, "捕获 npm assets: 准备隔离安装目录")
	assertStdoutContains(t, deps, "捕获 npm assets: 扫描 node_modules")
	assertStdoutContains(t, deps, "捕获 npm assets: 比较 npm cache")
	assertStdoutContains(t, deps, "捕获 npm assets: 写入 asset 索引")
	assertStdoutNotContains(t, deps, "正在扫描文件:")
	assertStdoutContains(t, deps, "执行命令: npm ci --ignore-scripts")
	assertStdoutContains(t, deps, "执行命令: npm ci --foreground-scripts")
	assertStdoutContains(t, deps, "执行命令: npm pack left-pad@1.3.0")
	assertStdoutContains(t, deps, "left-pad-1.3.0.tgz")
	assertStdoutContains(t, deps, "纳入归档: npm left-pad 1.3.0 npm/left-pad-1.3.0.tgz")
	assertStdoutContains(t, deps, "写入归档: "+out)
}

func TestRunCollectNPMVerboseShowsAssetFileProgress(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0"}}}`
	if err := os.WriteFile("package-lock.json", []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name == "npm" && call.Args[0] == "ci" {
			return "", writeTestNPMInstall(call)
		}
		if call.Name != "npm" || !reflect.DeepEqual(call.Args, []string{"pack", "left-pad@1.3.0", "--prefer-offline"}) {
			t.Fatalf("unexpected command: %#v", call)
		}
		filename := "left-pad-1.3.0.tgz"
		return filename, os.WriteFile(filepath.Join(call.Dir, filename), []byte("tgz"), 0644)
	}}
	if err := Run([]string{"collect", "npm", "-v"}, deps); err != nil {
		t.Fatal(err)
	}
	assertStdoutContains(t, deps, "捕获 npm assets: 扫描 node_modules")
	assertStdoutContains(t, deps, "正在扫描文件: left-pad/index.js")
	assertStdoutContains(t, deps, "正在比较文件: left-pad/vendor/tool.bin")
	assertStdoutContains(t, deps, "正在写入文件: npm-assets/blobs/sha256/")
	assertStdoutContains(t, deps, "正在写入文件: npm-assets/indexes/left-pad_40_1.3.0.json")
}

func TestCollectNPMExplicitPackageJSONGeneratesLockfileInIsolatedDir(t *testing.T) {
	dir := t.TempDir()
	packageJSON := filepath.Join(dir, "package.json")
	if err := os.WriteFile(packageJSON, []byte(`{"name":"demo","private":true,"dependencies":{"left-pad":"1.3.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0"}}}`
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		switch {
		case call.Name == "npm" && reflect.DeepEqual(call.Args, []string{"install", "--package-lock-only", "--ignore-scripts", "--prefer-offline"}):
			if call.Dir == dir {
				t.Fatal("npm install should not run in user project directory")
			}
			return "", os.WriteFile(filepath.Join(call.Dir, "package-lock.json"), []byte(lock), 0644)
		case call.Name == "npm" && call.Args[0] == "ci":
			return "", writeTestNPMInstall(call)
		case call.Name == "npm" && reflect.DeepEqual(call.Args, []string{"pack", "left-pad@1.3.0", "--prefer-offline"}):
			filename := "left-pad-1.3.0.tgz"
			return filename, os.WriteFile(filepath.Join(call.Dir, filename), []byte("tgz"), 0644)
		default:
			t.Fatalf("unexpected command: %#v", call)
			return "", nil
		}
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "npm", File: packageJSON, Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); !os.IsNotExist(err) {
		t.Fatalf("user project package-lock.json was created or stat failed: %v", err)
	}
	_, files := readTestArchive(t, out)
	assertHasFile(t, files, "npm/left-pad-1.3.0.tgz")
	assertStdoutContains(t, deps, "读取包管理清单: "+packageJSON)
	assertStdoutContains(t, deps, "生成包管理清单: ")
	assertStdoutContains(t, deps, "执行命令: npm install --package-lock-only --ignore-scripts --prefer-offline")
}

func TestCollectNPMBaselineManifestSkipsExistingPackage(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0","right-pad":"1.0.0"}},"node_modules/left-pad":{"version":"1.3.0"},"node_modules/right-pad":{"version":"1.0.0"}}}`
	if err := os.WriteFile("package-lock.json", []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	baseline := filepath.Join(dir, "manifest.json")
	data, err := json.Marshal(Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{{Manager: "npm", Name: "left-pad", Version: "1.3.0", Filename: "npm/left-pad-1.3.0.tgz"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baseline, data, 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name == "npm" && call.Args[0] == "ci" {
			return "", writeTestNPMInstall(call)
		}
		if call.Name != "npm" || call.Args[0] != "pack" {
			t.Fatalf("unexpected command: %#v", call)
		}
		if call.Args[1] == "left-pad@1.3.0" {
			t.Fatal("baseline package should not be packed")
		}
		filename := "right-pad-1.0.0.tgz"
		return filename, os.WriteFile(filepath.Join(call.Dir, filename), []byte("tgz"), 0644)
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "npm", Output: out, BaselineManifest: baseline}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	if len(manifest.Packages) != 1 || manifest.Packages[0].Name != "right-pad" {
		t.Fatalf("bad packages: %#v", manifest.Packages)
	}
	assertHasFile(t, files, "npm/right-pad-1.0.0.tgz")
	assertStdoutContains(t, deps, "读取基线 manifest: "+baseline)
	assertStdoutContains(t, deps, "基线包数量: 1")
	assertStdoutContains(t, deps, "跳过基线已有包: npm left-pad 1.3.0")
}

func TestCollectPyPIUsesRequirementsAndCollectsArtifacts(t *testing.T) {
	dir := t.TempDir()
	req := filepath.Join(dir, "requirements.txt")
	if err := os.WriteFile(req, []byte("requests==2.31.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		want := []string{"-m", "pip", "download", "--dest"}
		if call.Name != "python" || !reflect.DeepEqual(call.Args[:4], want) || call.Args[5] != "-r" || call.Args[6] != req || call.Dir == dir {
			t.Fatalf("unexpected command: %#v", call)
		}
		return "", os.WriteFile(filepath.Join(call.Args[4], "requests-2.31.0-py3-none-any.whl"), []byte("wheel"), 0644)
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "pypi", File: req, Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	assertHasFile(t, files, "pypi/requests-2.31.0-py3-none-any.whl")
	if got := manifest.Packages[0]; got.Name != "requests" || got.Version != "2.31.0" {
		t.Fatalf("bad package: %#v", got)
	}
	assertStdoutContains(t, deps, "包管理器: pypi")
	assertStdoutContains(t, deps, "读取包管理清单: "+req)
	assertStdoutContains(t, deps, "执行命令: python -m pip download --dest")
	assertStdoutContains(t, deps, "纳入归档: pypi requests 2.31.0 pypi/requests-2.31.0-py3-none-any.whl")
	assertStdoutContains(t, deps, "写入归档: "+out)
}

func TestCollectPyPIWithoutFileFreezesPinnedRequirements(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		switch {
		case call.Name == "python" && reflect.DeepEqual(call.Args, []string{"-m", "pip", "freeze"}):
			if call.Dir == dir {
				t.Fatal("pip freeze should run in isolated directory")
			}
			return "idna==3.7\n", nil
		case call.Name == "python" && len(call.Args) == 7 && reflect.DeepEqual(call.Args[:4], []string{"-m", "pip", "download", "--dest"}) && call.Args[5] == "-r":
			if call.Dir == dir {
				t.Fatal("pip download should run in isolated directory")
			}
			data, err := os.ReadFile(call.Args[6])
			if err != nil {
				return "", err
			}
			if string(data) != "idna==3.7\n" {
				t.Fatalf("bad frozen requirements: %q", data)
			}
			return "", os.WriteFile(filepath.Join(call.Args[4], "idna-3.7-py3-none-any.whl"), []byte("wheel"), 0644)
		default:
			t.Fatalf("unexpected command: %#v", call)
			return "", nil
		}
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "pypi", Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	assertHasFile(t, files, "pypi/idna-3.7-py3-none-any.whl")
	if got := manifest.Packages[0]; got.Name != "idna" || got.Version != "3.7" {
		t.Fatalf("bad package: %#v", got)
	}
	assertStdoutContains(t, deps, "执行命令: python -m pip freeze")
	assertStdoutContains(t, deps, "生成包管理清单: ")
}

func TestCollectPyPIBaselineManifestSkipsExistingFilename(t *testing.T) {
	dir := t.TempDir()
	req := filepath.Join(dir, "requirements.txt")
	if err := os.WriteFile(req, []byte("requests==2.31.0\nurllib3==2.0.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	baseline := filepath.Join(dir, "manifest.json")
	data, err := json.Marshal(Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{{Manager: "pypi", Name: "requests", Version: "2.31.0", Filename: "pypi/requests-2.31.0-py3-none-any.whl"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baseline, data, 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name != "python" || call.Args[5] != "-r" || call.Args[6] != req || call.Dir == dir {
			t.Fatalf("unexpected command: %#v", call)
		}
		if err := os.WriteFile(filepath.Join(call.Args[4], "requests-2.31.0-py3-none-any.whl"), []byte("wheel"), 0644); err != nil {
			return "", err
		}
		return "", os.WriteFile(filepath.Join(call.Args[4], "urllib3-2.0.0-py3-none-any.whl"), []byte("wheel"), 0644)
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "pypi", File: req, Output: out, BaselineManifest: baseline}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	assertHasFile(t, files, "pypi/urllib3-2.0.0-py3-none-any.whl")
	if _, ok := files["pypi/requests-2.31.0-py3-none-any.whl"]; ok {
		t.Fatal("baseline filename should not be archived")
	}
	if len(manifest.Packages) != 1 || manifest.Packages[0].Name != "urllib3" {
		t.Fatalf("bad packages: %#v", manifest.Packages)
	}
	assertStdoutContains(t, deps, "读取基线 manifest: "+baseline)
	assertStdoutContains(t, deps, "跳过基线已有包: pypi requests 2.31.0")
}

func TestCollectGoUsesDownloadJSONZip(t *testing.T) {
	dir := t.TempDir()
	gomod := filepath.Join(dir, "go.mod")
	zipPath := filepath.Join(dir, "cache.zip")
	if err := os.WriteFile(gomod, []byte("module demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, []byte("zip"), 0644); err != nil {
		t.Fatal(err)
	}
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name != "go" || !reflect.DeepEqual(call.Args, []string{"mod", "download", "-json", "all"}) || call.Dir == dir {
			t.Fatalf("unexpected command: %#v", call)
		}
		data, err := json.Marshal(goDownload{Path: "example.com/mod", Version: "v1.2.3", Zip: zipPath})
		return string(data) + "\n", err
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "go", File: gomod, Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	assertHasFile(t, files, "go/example.com_mod@v1.2.3.zip")
	if got := manifest.Packages[0]; got.Name != "example.com/mod" || got.Version != "v1.2.3" {
		t.Fatalf("bad package: %#v", got)
	}
	assertStdoutContains(t, deps, "包管理器: go")
	assertStdoutContains(t, deps, "读取包管理清单: "+gomod)
	assertStdoutContains(t, deps, "执行命令: go mod download -json all")
	assertStdoutContains(t, deps, `"Path":"example.com/mod"`)
	assertStdoutContains(t, deps, "纳入归档: go example.com/mod v1.2.3 go/example.com_mod@v1.2.3.zip")
	assertStdoutContains(t, deps, "写入归档: "+out)
}

func TestCollectCondaUsesCacheAndDownloadsMissingPackages(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "pkgs")
	if err := os.MkdirAll(cache, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "cached-pkg-1.0.0-0.conda"), []byte("cached"), 0644); err != nil {
		t.Fatal(err)
	}
	explicit := strings.Join([]string{
		"@EXPLICIT",
		"https://conda.anaconda.org/conda-forge/noarch/cached-pkg-1.0.0-0.conda",
		"https://conda.anaconda.org/conda-forge/linux-64/missing-pkg-2.0.0-h123_1.tar.bz2",
		"",
	}, "\n")
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		switch {
		case call.Name == "conda" && reflect.DeepEqual(call.Args, []string{"list", "--explicit"}):
			return explicit, nil
		case call.Name == "conda" && reflect.DeepEqual(call.Args, []string{"info", "--json"}):
			data, err := json.Marshal(condaInfo{PkgsDirs: []string{cache}})
			return string(data), err
		case call.Name == "conda" && len(call.Args) == 7 && reflect.DeepEqual(call.Args[:4], []string{"create", "--download-only", "--yes", "--prefix"}) && call.Args[4] != "" && call.Args[5] == "--file":
			return "", os.WriteFile(filepath.Join(cache, "missing-pkg-2.0.0-h123_1.tar.bz2"), []byte("downloaded"), 0644)
		default:
			t.Fatalf("unexpected command: %#v", call)
			return "", nil
		}
	}}
	out := filepath.Join(dir, "deps.pkgcol.tar.gz")
	if err := Collect(context.Background(), CollectOptions{Manager: "conda", Output: out}, deps); err != nil {
		t.Fatal(err)
	}
	manifest, files := readTestArchive(t, out)
	assertHasFile(t, files, "conda/cached-pkg-1.0.0-0.conda")
	assertHasFile(t, files, "conda/missing-pkg-2.0.0-h123_1.tar.bz2")
	if len(manifest.Packages) != 2 {
		t.Fatalf("packages length = %d", len(manifest.Packages))
	}
	got := manifest.Packages[1]
	if got.Name != "missing-pkg" || got.Version != "2.0.0" || got.Metadata["build"] != "h123_1" || got.Metadata["platform"] != "linux-64" || got.Metadata["channel"] != "conda-forge" {
		t.Fatalf("bad conda package: %#v", got)
	}
	assertStdoutContains(t, deps, "包管理器: conda")
	assertStdoutContains(t, deps, "执行命令: conda list --explicit")
	assertStdoutContains(t, deps, "生成包管理清单: ")
	assertStdoutContains(t, deps, "执行命令: conda info --json")
	assertStdoutContains(t, deps, "执行命令: conda create --download-only --yes --prefix")
	assertStdoutContains(t, deps, "纳入归档: conda cached-pkg 1.0.0 conda/cached-pkg-1.0.0-0.conda")
	assertStdoutContains(t, deps, "写入归档: "+out)
}

func TestUploadNPMAndPyPIUseManifestCommands(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "deps.pkgcol.tar.gz")
	manifest := Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{
		{Manager: "npm", Name: "left-pad", Version: "1.3.0", Filename: "npm/left-pad-1.3.0.tgz"},
		{Manager: "pypi", Name: "requests", Version: "2.31.0", Filename: "pypi/requests-2.31.0.whl"},
	}}
	writeTestArchive(t, archive, manifest, map[string][]byte{"npm/left-pad-1.3.0.tgz": []byte("npm"), "pypi/requests-2.31.0.whl": []byte("pypi")})
	cfg := Config{GiteaURL: "https://gitea.local", Owner: "shared", Username: "u", Token: "t"}
	deps := &fakeDeps{}
	if err := Upload(context.Background(), archive, cfg, deps); err != nil {
		t.Fatal(err)
	}
	if len(deps.calls) != 2 {
		t.Fatalf("calls length = %d", len(deps.calls))
	}
	if deps.calls[0].Name != "npm" || deps.calls[0].Args[0] != "publish" || deps.calls[0].Args[2] != "--registry" || deps.calls[0].Args[3] != "https://gitea.local/api/packages/shared/npm/" {
		t.Fatalf("bad npm call: %#v", deps.calls[0])
	}
	if deps.calls[1].Name != "twine" || !reflect.DeepEqual(deps.calls[1].Env, []string{"TWINE_USERNAME=u", "TWINE_PASSWORD=t", "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8"}) || deps.calls[1].Args[2] != "https://gitea.local/api/packages/shared/pypi" {
		t.Fatalf("bad pypi call: %#v", deps.calls[1])
	}
	assertStdoutContains(t, deps, "读取归档: "+archive)
	assertStdoutContains(t, deps, "读取 manifest.json: 2 个包")
	assertStdoutContains(t, deps, "上传包: npm left-pad 1.3.0 npm/left-pad-1.3.0.tgz")
	assertStdoutContains(t, deps, "执行命令: npm publish")
	assertStdoutContains(t, deps, "上传包: pypi requests 2.31.0 pypi/requests-2.31.0.whl")
	assertStdoutContains(t, deps, "执行命令: twine upload")
}

func TestUploadNPMAssetsUsesGenericRegistry(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "deps.pkgcol.tar.gz")
	blob := []byte("asset")
	sum := sha256.Sum256(blob)
	hash := hex.EncodeToString(sum[:])
	index := NPMAssetIndex{Schema: 1, Manager: "npm", Name: "@scope/pkg", Version: "2.0.0", OS: "windows", Arch: "amd64", Assets: []NPMAsset{{
		Kind:     "package-overlay",
		Path:     "vendor/tool.bin",
		SHA256:   hash,
		Filename: "npm-assets/blobs/sha256/" + hash,
		Size:     int64(len(blob)),
	}}}
	indexData, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{{
		Manager:        "npm",
		Name:           "@scope/pkg",
		Version:        "2.0.0",
		Filename:       "npm/scope-pkg-2.0.0.tgz",
		AssetsFilename: "npm-assets/indexes/scope-pkg.json",
	}}}
	writeTestArchive(t, archive, manifest, map[string][]byte{
		"npm/scope-pkg-2.0.0.tgz":           []byte("npm"),
		"npm-assets/indexes/scope-pkg.json": indexData,
		"npm-assets/blobs/sha256/" + hash:   blob,
	})
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Fatalf("bad method: %s", r.Method)
		}
		paths = append(paths, r.URL.Path)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	cfg := Config{GiteaURL: server.URL, Owner: "shared", Username: "u", Token: "t"}
	deps := &fakeDeps{}
	if err := Upload(context.Background(), archive, cfg, deps); err != nil {
		t.Fatal(err)
	}
	wantBlob := "/api/packages/shared/generic/npm-asset-blob-sha256/" + hash + "/blob"
	wantIndex := "/api/packages/shared/generic/npm-asset-index-_40_scope_2f_pkg/2.0.0+windows.amd64/assets.json"
	if !reflect.DeepEqual(paths, []string{wantBlob, wantIndex}) {
		t.Fatalf("bad generic upload paths: %#v", paths)
	}
	assertStdoutContains(t, deps, "执行命令: npm publish")
	assertStdoutContains(t, deps, "上传目标: "+server.URL+wantBlob)
	assertStdoutContains(t, deps, "上传目标: "+server.URL+wantIndex)
}

func TestInstallNPMAssetsRestoresPackageAndCacheAssets(t *testing.T) {
	dir := t.TempDir()
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0"}}}`
	lockfile := filepath.Join(dir, "package-lock.json")
	if err := os.WriteFile(lockfile, []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "left-pad"), 0755); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "npm-cache")
	packageBlob := []byte("package asset")
	packageSum := sha256.Sum256(packageBlob)
	packageHash := hex.EncodeToString(packageSum[:])
	cacheBlob := []byte("cache asset")
	cacheSum := sha256.Sum256(cacheBlob)
	cacheHash := hex.EncodeToString(cacheSum[:])
	index := NPMAssetIndex{Schema: 1, Manager: "npm", Name: "left-pad", Version: "1.3.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Assets: []NPMAsset{
		{Kind: "package-overlay", Path: "vendor/tool.bin", SHA256: packageHash, Size: int64(len(packageBlob))},
		{Kind: "cache-overlay", Path: "_cacache/postinstall.bin", SHA256: cacheHash, Size: int64(len(cacheBlob))},
	}}
	indexData, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "u" || p != "t" {
			t.Fatalf("bad auth")
		}
		switch r.URL.Path {
		case "/api/packages/shared/generic/npm-asset-index-left-pad/1.3.0+" + runtime.GOOS + "." + runtime.GOARCH + "/assets.json":
			w.Write(indexData)
		case "/api/packages/shared/generic/npm-asset-blob-sha256/" + packageHash + "/blob":
			w.Write(packageBlob)
		case "/api/packages/shared/generic/npm-asset-blob-sha256/" + cacheHash + "/blob":
			w.Write(cacheBlob)
		default:
			t.Fatalf("bad path: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name != "npm" || !reflect.DeepEqual(call.Args, []string{"config", "get", "cache"}) {
			t.Fatalf("unexpected command: %#v", call)
		}
		return cacheDir + "\n", nil
	}}
	cfg := Config{GiteaURL: server.URL, Owner: "shared", Username: "u", Token: "t"}
	if err := InstallNPMAssets(context.Background(), lockfile, cfg, deps); err != nil {
		t.Fatal(err)
	}
	gotPackage, err := os.ReadFile(filepath.Join(dir, "node_modules", "left-pad", "vendor", "tool.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotPackage, packageBlob) {
		t.Fatalf("bad package asset: %q", gotPackage)
	}
	gotCache, err := os.ReadFile(filepath.Join(cacheDir, "_cacache", "postinstall.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotCache, cacheBlob) {
		t.Fatalf("bad cache asset: %q", gotCache)
	}
	assertStdoutContains(t, deps, "安装 npm assets: left-pad 1.3.0 2 个")
	assertStdoutContains(t, deps, "执行命令: npm config get cache")
}

func TestInstallNPMAssetsFailsWhenIndexMissing(t *testing.T) {
	dir := t.TempDir()
	lockfile := filepath.Join(dir, "package-lock.json")
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0"}}}`
	if err := os.WriteFile(lockfile, []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	cfg := Config{GiteaURL: server.URL, Owner: "shared", Username: "u", Token: "t"}
	err := InstallNPMAssets(context.Background(), lockfile, cfg, &fakeDeps{})
	if err == nil || !strings.Contains(err.Error(), "npm 包缺少 asset 索引: left-pad 1.3.0") {
		t.Fatalf("expected missing index error, got %v", err)
	}
}

func TestRunNPMInstallRunsNPMCIThenInstallsAssets(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	lock := `{"lockfileVersion":3,"packages":{"":{"name":"demo","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0"}}}`
	if err := os.WriteFile("package-lock.json", []byte(lock), 0644); err != nil {
		t.Fatal(err)
	}
	index := NPMAssetIndex{Schema: 1, Manager: "npm", Name: "left-pad", Version: "1.3.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Assets: []NPMAsset{}}
	indexData, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/packages/shared/generic/npm-asset-index-left-pad/1.3.0+"+runtime.GOOS+"."+runtime.GOARCH+"/assets.json" {
			t.Fatalf("bad path: %s", r.URL.Path)
		}
		w.Write(indexData)
	}))
	defer server.Close()
	t.Setenv("PKGCOL_GITEA_URL", server.URL)
	t.Setenv("PKGCOL_GITEA_OWNER", "shared")
	t.Setenv("PKGCOL_GITEA_USERNAME", "u")
	t.Setenv("PKGCOL_GITEA_TOKEN", "t")
	deps := &fakeDeps{handler: func(call commandCall) (string, error) {
		if call.Name != "npm" || !reflect.DeepEqual(call.Args, []string{"ci", "--ignore-scripts"}) {
			t.Fatalf("unexpected command: %#v", call)
		}
		return "", nil
	}}
	if err := Run([]string{"npm", "install"}, deps); err != nil {
		t.Fatal(err)
	}
	if len(deps.calls) != 1 || deps.calls[0].Name != "npm" || !reflect.DeepEqual(deps.calls[0].Args, []string{"ci", "--ignore-scripts"}) {
		t.Fatalf("bad command calls: %#v", deps.calls)
	}
	assertStdoutContains(t, deps, "执行命令: npm ci --ignore-scripts")
}

func TestUploadGoUsesHTTPPutAndSkipsConflict(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "deps.pkgcol.tar.gz")
	manifest := Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{{Manager: "go", Name: "example.com/mod", Version: "v1.0.0", Filename: "go/mod.zip"}}}
	writeTestArchive(t, archive, manifest, map[string][]byte{"go/mod.zip": []byte("zip-body")})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/packages/shared/go/upload" {
			t.Fatalf("bad request: %s %s", r.Method, r.URL.Path)
		}
		u, p, ok := r.BasicAuth()
		if !ok || u != "u" || p != "t" {
			t.Fatalf("bad auth")
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "zip-body" {
			t.Fatalf("bad body: %q", body)
		}
		w.WriteHeader(http.StatusConflict)
	}))
	defer server.Close()
	cfg := Config{GiteaURL: server.URL, Owner: "shared", Username: "u", Token: "t"}
	deps := &fakeDeps{}
	if err := Upload(context.Background(), archive, cfg, deps); err != nil {
		t.Fatal(err)
	}
	assertStdoutContains(t, deps, "上传包: go example.com/mod v1.0.0 go/mod.zip")
	assertStdoutContains(t, deps, "上传目标: "+server.URL+"/api/packages/shared/go/upload")
}

// TestOSDepsRunCommandStreamsOutput 验证真实命令执行会合并 stdout 和 stderr, 输入参数由 testing 提供, 无输出值.
func TestOSDepsRunCommandStreamsOutput(t *testing.T) {
	var out bytes.Buffer
	got, err := OSDeps{}.RunCommand(context.Background(), "", []string{"GO_WANT_HELPER_PROCESS=1"}, &out, os.Args[0], "-test.run=TestHelperProcess", "--", "stream")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "stdout") || !strings.Contains(got, "stderr") || got != out.String() {
		t.Fatalf("bad output: returned %q streamed %q", got, out.String())
	}
}

// TestOSDepsRunCommandUsesEnvOverrides 验证真实命令执行支持临时环境变量覆盖, 输入参数由 testing 提供, 无输出值.
func TestOSDepsRunCommandUsesEnvOverrides(t *testing.T) {
	var out bytes.Buffer
	got, err := OSDeps{}.RunCommand(context.Background(), "", []string{"GO_WANT_HELPER_PROCESS=1", "PKGCOL_ENV_TEST_VAR=from-override"}, &out, os.Args[0], "-test.run=TestHelperProcess", "--", "env")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(got) != "from-override" || got != out.String() {
		t.Fatalf("bad env output: returned %q streamed %q", got, out.String())
	}
}

// TestHelperProcess 为命令执行测试提供子进程入口, 输入参数由 testing 提供, 无输出值.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	mode := ""
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
			break
		}
	}
	switch mode {
	case "stream":
		fmt.Fprint(os.Stdout, "stdout")
		fmt.Fprint(os.Stderr, "stderr")
	case "env":
		fmt.Fprint(os.Stdout, os.Getenv("PKGCOL_ENV_TEST_VAR"))
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode: %s", mode)
		os.Exit(2)
	}
	os.Exit(0)
}

func TestRunHelpPrintsUsage(t *testing.T) {
	deps := &fakeDeps{}
	if err := Run([]string{"--help"}, deps); err != nil {
		t.Fatal(err)
	}
	assertStdoutContains(t, deps, "Usage: pkgcol <command> [args]")
	assertStdoutContains(t, deps, "pkgcol collects dependency package files into an archive")
	assertStdoutContains(t, deps, "collect [manager] [file] --output deps.pkgcol.tar.gz")
	assertStdoutContains(t, deps, "Collect real package files from a project dependency file.")
	assertStdoutContains(t, deps, "Example: pkgcol collect npm package-lock.json --output deps.pkgcol.tar.gz")
	assertStdoutContains(t, deps, "Upload packages from a pkgcol archive to Gitea Package Registry.")
	assertStdoutContains(t, deps, "Example: pkgcol upload deps.pkgcol.tar.gz")
	assertStdoutContains(t, deps, "Configure user-level package registry settings for intranet use.")
	assertStdoutContains(t, deps, "Example: pkgcol init npm https://gitea.local")
	assertStdoutContains(t, deps, "assets install <package-lock.json>")
	assertStdoutContains(t, deps, "Example: pkgcol assets install package-lock.json")
	assertStdoutContains(t, deps, "npm install")
	assertStdoutContains(t, deps, "Example: pkgcol npm install")
}

func TestRunSubcommandHelpReturnsSuccess(t *testing.T) {
	deps := &fakeDeps{}
	if err := Run([]string{"collect", "--help"}, deps); err != nil {
		t.Fatal(err)
	}
	assertStdoutContains(t, deps, "Usage of collect:")
	assertStdoutContains(t, deps, "-output")
	assertStdoutContains(t, deps, "output archive path")
	assertStdoutContains(t, deps, "-baseline-manifest")
}

func TestValidateArchiveNameRejectsParentSegment(t *testing.T) {
	if err := validateArchiveName("npm/../evil.tgz"); err == nil {
		t.Fatal("expected parent segment error")
	}
}

func TestExtractArchiveRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "bad.tar.gz")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	if err := os.WriteFile(archive, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := extractArchive(archive, filepath.Join(dir, "out"))
	if err == nil {
		t.Fatal("expected traversal error")
	}
}

func TestInitRequiresConfirmationBeforeCommand(t *testing.T) {
	deps := &fakeDeps{stdin: strings.NewReader("no\n")}
	err := Init(context.Background(), "npm", "https://gitea.local", Config{Owner: "shared"}, deps)
	if err == nil || len(deps.calls) != 0 {
		t.Fatalf("expected cancel without command, err=%v calls=%d", err, len(deps.calls))
	}
	deps = &fakeDeps{stdin: strings.NewReader("yes\n")}
	if err := Init(context.Background(), "npm", "https://gitea.local", Config{Owner: "shared"}, deps); err != nil {
		t.Fatal(err)
	}
	if len(deps.calls) != 1 || deps.calls[0].Name != "npm" || deps.calls[0].Args[3] != "https://gitea.local/api/packages/shared/npm/" {
		t.Fatalf("bad init call: %#v", deps.calls)
	}
}

func TestLoadConfigDefaultOwner(t *testing.T) {
	t.Setenv("PKGCOL_GITEA_URL", "https://gitea.local/")
	t.Setenv("PKGCOL_GITEA_OWNER", "")
	t.Setenv("PKGCOL_GITEA_USERNAME", "u")
	t.Setenv("PKGCOL_GITEA_TOKEN", "t")
	cfg := LoadConfig()
	if cfg.Owner != defaultOwner || cfg.GiteaURL != "https://gitea.local" {
		t.Fatalf("bad config: %#v", cfg)
	}
}

func TestUploadRequiresManifestFile(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "deps.pkgcol.tar.gz")
	manifest := Manifest{Schema: 1, CreatedBy: "pkgcol", CreatedAt: time.Now(), Packages: []Package{{Manager: "go", Name: "x", Version: "v1", Filename: "go/missing.zip"}}}
	writeTestArchive(t, archive, manifest, nil)
	cfg := Config{GiteaURL: "https://gitea.local", Owner: "shared", Username: "u", Token: "t"}
	err := Upload(context.Background(), archive, cfg, &fakeDeps{})
	if err == nil || !strings.Contains(err.Error(), "manifest 文件不存在") {
		t.Fatalf("expected missing file error, got %v", err)
	}
}

func readTestArchive(t *testing.T, archive string) (Manifest, map[string][]byte) {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	var manifest Manifest
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name] = data
		if h.Name == "manifest.json" {
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
		}
	}
	return manifest, files
}

func assertHasFile(t *testing.T, files map[string][]byte, name string) {
	t.Helper()
	if _, ok := files[name]; !ok {
		t.Fatalf("archive missing %s, has %#v", name, files)
	}
}

func assertStdoutContains(t *testing.T, deps *fakeDeps, want string) {
	t.Helper()
	if !strings.Contains(deps.stdout.String(), want) {
		t.Fatalf("stdout missing %q, got:\n%s", want, deps.stdout.String())
	}
}

func assertStdoutNotContains(t *testing.T, deps *fakeDeps, want string) {
	t.Helper()
	if strings.Contains(deps.stdout.String(), want) {
		t.Fatalf("stdout contains %q, got:\n%s", want, deps.stdout.String())
	}
}

func writeTestArchive(t *testing.T, archive string, manifest Manifest, files map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(archive), 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTarBytes(tw, "manifest.json", data); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := writeTarBytes(tw, name, data); err != nil {
			t.Fatal(err)
		}
	}
}
