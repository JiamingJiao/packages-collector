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
	Manager  string            `json:"manager"`
	Name     string            `json:"name"`
	Version  string            `json:"version"`
	Filename string            `json:"filename"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type Config struct {
	GiteaURL string
	Owner    string
	Username string
	Token    string
}
