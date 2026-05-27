package pkgcol

import (
	"context"
	"io"
	"time"
)

type Deps interface {
	RunCommand(ctx context.Context, dir string, env []string, output io.Writer, name string, args ...string) (string, error)
	Now() time.Time
	Stdin() io.Reader
	Stdout() io.Writer
}

type Manifest struct {
	Schema    int       `json:"schema"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	Packages  []Package `json:"packages"`
}

type Package struct {
	Manager        string            `json:"manager"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	Filename       string            `json:"filename"`
	AssetsFilename string            `json:"assets_filename,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

type NPMAssetIndex struct {
	Schema  int        `json:"schema"`
	Manager string     `json:"manager"`
	Name    string     `json:"name"`
	Version string     `json:"version"`
	OS      string     `json:"os"`
	Arch    string     `json:"arch"`
	Assets  []NPMAsset `json:"assets"`
}

type NPMAsset struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
}

type Config struct {
	GiteaURL string
	Owner    string
	Username string
	Token    string
}
