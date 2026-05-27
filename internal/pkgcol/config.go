package pkgcol

import (
	"net/url"
	"os"
	"strings"
)

const defaultOwner = "shared-packages"

func LoadConfig() Config {
	owner := os.Getenv("PKGCOL_GITEA_OWNER")
	if owner == "" {
		owner = defaultOwner
	}
	return Config{
		GiteaURL: strings.TrimRight(os.Getenv("PKGCOL_GITEA_URL"), "/"),
		Owner:    owner,
		Username: os.Getenv("PKGCOL_GITEA_USERNAME"),
		Token:    os.Getenv("PKGCOL_GITEA_TOKEN"),
	}
}

func registryURL(cfg Config, manager string) string {
	base := strings.TrimRight(cfg.GiteaURL, "/")
	switch manager {
	case "npm":
		return base + "/api/packages/" + url.PathEscape(cfg.Owner) + "/npm/"
	case "pypi":
		return base + "/api/packages/" + url.PathEscape(cfg.Owner) + "/pypi"
	case "go":
		return base + "/api/packages/" + url.PathEscape(cfg.Owner) + "/go/upload"
	case "conda":
		return base + "/api/packages/" + url.PathEscape(cfg.Owner) + "/conda"
	case "generic":
		return base + "/api/packages/" + url.PathEscape(cfg.Owner) + "/generic"
	default:
		return base
	}
}
