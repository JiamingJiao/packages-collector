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

func collectGo(ctx context.Context, file string, staging string, deps Deps) (collectResult, error) {
	if file == "" {
		file = "go.mod"
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return collectResult{}, err
	}
	if err := infof(deps, "读取配置文件: %s", abs); err != nil {
		return collectResult{}, err
	}
	out, err := runCommand(ctx, deps, filepath.Dir(abs), nil, "go", "mod", "download", "-json", "all")
	if err != nil {
		return collectResult{}, err
	}
	dec := json.NewDecoder(strings.NewReader(out))
	files := map[string]string{}
	var packages []Package
	for {
		var item goDownload
		if err := dec.Decode(&item); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return collectResult{}, err
		}
		if item.Zip == "" || item.Version == "" || item.Replace != nil {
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
