package pkgcol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type goDownload struct {
	Path    string
	Version string
	Zip     string
	Replace *goDownload
}

func collectGo(ctx context.Context, file string, staging string, baseline baselineSet, deps Deps) (collectResult, error) {
	items, err := loadGoDownloads(ctx, file, staging, deps)
	if err != nil {
		return collectResult{}, err
	}
	files := map[string]string{}
	var packages []Package
	for _, item := range items {
		if item.Zip == "" || item.Version == "" || item.Replace != nil {
			continue
		}
		if baseline.coordinates[namedVersionKey("go", item.Path, item.Version)] {
			if err := infof(deps, "跳过基线已有包: go %s %s", item.Path, item.Version); err != nil {
				return collectResult{}, err
			}
			continue
		}
		base := sanitizeGoFilename(item.Path + "@" + item.Version + ".zip")
		dst := filepath.Join(staging, base)
		if err := copyFile(dst, item.Zip); err != nil {
			return collectResult{}, err
		}
		archiveName := "go/" + base
		if err := infof(deps, "纳入归档: go %s %s %s", item.Path, item.Version, archiveName); err != nil {
			return collectResult{}, err
		}
		files[archiveName] = dst
		packages = append(packages, Package{Manager: "go", Name: item.Path, Version: item.Version, Filename: archiveName, Metadata: map[string]string{}})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Filename < packages[j].Filename })
	return collectResult{Packages: packages, Files: files}, nil
}

// loadGoDownloads 读取 go mod download JSON, 输入参数为上下文, go.mod 路径, 暂存目录和依赖, 输出模块下载信息.
func loadGoDownloads(ctx context.Context, file string, staging string, deps Deps) ([]goDownload, error) {
	if file == "" {
		file = "go.mod"
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	if err := infof(deps, "读取包管理清单: %s", abs); err != nil {
		return nil, err
	}
	projectDir := filepath.Join(staging, "go-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		return nil, err
	}
	if err := copyFile(filepath.Join(projectDir, "go.mod"), abs); err != nil {
		return nil, err
	}
	goSum := filepath.Join(filepath.Dir(abs), "go.sum")
	if _, err := os.Stat(goSum); err == nil {
		if err := copyFile(filepath.Join(projectDir, "go.sum"), goSum); err != nil {
			return nil, err
		}
	}
	out, err := runCommand(ctx, deps, projectDir, nil, "go", "mod", "download", "-json", "all")
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(out))
	var items []goDownload
	for {
		var item goDownload
		if err := dec.Decode(&item); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func sanitizeGoFilename(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	return name
}

func copyFile(dst string, src string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}
