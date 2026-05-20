#!/usr/bin/env bash
set -euo pipefail

# 这个脚本针对真实 Gitea Package Registry 测试 collect 到 upload 的主路径.

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
PLAYGROUND="$ROOT_DIR/test-playground/integration-gitea"
BIN_DIR="$PLAYGROUND/bin"
FIXTURE_DIR="$PLAYGROUND/fixtures"
COLLECT_DIR="$PLAYGROUND/collect"
PKGCOL_BIN="$BIN_DIR/pkgcol"
GO_BIN="${GO_BIN:-/usr/local/go/bin/go}"
PKGCOL_TEST_CONDA_ENV_PREFIX="${PKGCOL_TEST_CONDA_ENV_PREFIX:-$HOME/miniforge3/envs/pkgcol-integration}"
RUN_GITEA="$ROOT_DIR/tests/run-gitea.sh"
GITEA_USER="${PKGCOL_GITEA_USERNAME:-pkgcoladmin}"
GITEA_HOST="${PKGCOL_GITEA_HOST:-localhost}"
GITEA_URL="http://$GITEA_HOST:${PKGCOL_GITEA_PORT:-13000}"
GITEA_TOKEN_FILE="$ROOT_DIR/test-playground/gitea/token-$GITEA_USER"

rm -rf "$BIN_DIR" "$FIXTURE_DIR" "$COLLECT_DIR"
mkdir -p "$BIN_DIR" "$FIXTURE_DIR" "$COLLECT_DIR"

# log 输出集成测试阶段标题, 输入参数为要显示的文本, 无返回值.
log() {
	printf '\n==> %s\n' "$*"
}

# require_command 检查命令是否存在, 输入参数为命令名, 无返回值.
require_command() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "缺少命令: $1" >&2
		exit 1
	fi
}

# use_test_conda_env 把测试用 Conda 环境加入 PATH, 无输入参数和输出值.
use_test_conda_env() {
	if [[ ! -x "$PKGCOL_TEST_CONDA_ENV_PREFIX/bin/python" ]]; then
		echo "缺少测试 Conda 环境: $PKGCOL_TEST_CONDA_ENV_PREFIX" >&2
		exit 1
	fi
	local miniforge_root
	miniforge_root=$(cd "$PKGCOL_TEST_CONDA_ENV_PREFIX/../.." && pwd)
	export PATH="$PKGCOL_TEST_CONDA_ENV_PREFIX/bin:$miniforge_root/condabin:$miniforge_root/bin:$PATH"
}

# verify_package 通过 Gitea API 验证包存在, 输入参数为类型, 名称和版本, 无返回值.
verify_package() {
	local kind=$1
	local name=$2
	local version=$3
	local url="$PKGCOL_GITEA_URL/api/v1/packages/$PKGCOL_GITEA_OWNER/$kind/$name/$version"
	curl --noproxy '*' -fsS -H "Authorization: token $PKGCOL_GITEA_TOKEN" "$url" >/dev/null
}

# create_npm_collect_project 创建 npm collect 测试项目, 无输入参数和输出值.
create_npm_collect_project() {
	local npm_dir="$COLLECT_DIR/npm"
	rm -rf "$npm_dir"
	mkdir -p "$npm_dir"
	cat > "$npm_dir/package.json" <<'EOF_JSON'
{
  "name": "pkgcol-npm-collect-fixture",
  "version": "0.1.0",
  "private": true,
  "dependencies": {
    "left-pad": "1.3.0"
  }
}
EOF_JSON
}

# create_pypi_collect_project 创建 PyPI collect 测试项目, 无输入参数和输出值.
create_pypi_collect_project() {
	local pypi_dir="$COLLECT_DIR/pypi"
	rm -rf "$pypi_dir"
	mkdir -p "$pypi_dir"
	cat > "$pypi_dir/requirements.txt" <<'EOF_REQ'
idna==3.7
EOF_REQ
}

# create_go_collect_project 创建 Go collect 测试项目, 无输入参数和输出值.
create_go_collect_project() {
	local go_dir="$COLLECT_DIR/go"
	rm -rf "$go_dir"
	mkdir -p "$go_dir"
	cat > "$go_dir/go.mod" <<'EOF_GOMOD'
module pkgcol-go-collect-fixture

go 1.22

require github.com/pkg/errors v0.9.1
EOF_GOMOD
}

# create_conda_collect_project 创建 Conda explicit collect 测试清单, 无输入参数和输出值.
create_conda_collect_project() {
	local conda_dir="$COLLECT_DIR/conda"
	local explicit="$conda_dir/explicit.txt"
	rm -rf "$conda_dir"
	mkdir -p "$conda_dir"
	{
		echo "@EXPLICIT"
		conda list --explicit --prefix "$PKGCOL_TEST_CONDA_ENV_PREFIX" | awk '/\/ca-certificates-[^/]*\.(conda|tar\.bz2)(#.*)?$/ { print; found = 1; exit } END { exit !found }'
	} > "$explicit"
}

log "检查本地命令"
use_test_conda_env
require_command conda
require_command curl
require_command npm
require_command python
require_command twine
require_command sha256sum
require_command tar
if [[ ! -x "$GO_BIN" ]]; then
	echo "缺少 Go: $GO_BIN" >&2
	exit 1
fi
export PATH="$(dirname "$GO_BIN"):$PATH"

log "启动本地 Gitea"
"$RUN_GITEA" start >/dev/null
PKGCOL_GITEA_URL="$GITEA_URL"
PKGCOL_GITEA_OWNER="$GITEA_USER"
PKGCOL_GITEA_USERNAME="$GITEA_USER"
PKGCOL_GITEA_TOKEN=$(cat "$GITEA_TOKEN_FILE")
export PKGCOL_GITEA_URL PKGCOL_GITEA_OWNER PKGCOL_GITEA_USERNAME PKGCOL_GITEA_TOKEN

log "构建 pkgcol"
"$GO_BIN" build -o "$PKGCOL_BIN" ./cmd/pkgcol

log "准备 collect 测试项目"
create_npm_collect_project
create_pypi_collect_project
create_go_collect_project
create_conda_collect_project

log "collect 并上传 npm 包"
NPM_CONFIG_REGISTRY=https://registry.npmjs.org/ "$PKGCOL_BIN" collect --output "$FIXTURE_DIR/npm.pkgcol.tar.gz" npm "$COLLECT_DIR/npm/package.json"
"$PKGCOL_BIN" upload "$FIXTURE_DIR/npm.pkgcol.tar.gz"
verify_package npm left-pad 1.3.0
"$PKGCOL_BIN" upload "$FIXTURE_DIR/npm.pkgcol.tar.gz"

log "collect 并上传 PyPI 包"
PIP_INDEX_URL=https://pypi.org/simple PIP_DISABLE_PIP_VERSION_CHECK=1 "$PKGCOL_BIN" collect --output "$FIXTURE_DIR/pypi.pkgcol.tar.gz" pypi "$COLLECT_DIR/pypi/requirements.txt"
"$PKGCOL_BIN" upload "$FIXTURE_DIR/pypi.pkgcol.tar.gz"
verify_package pypi idna 3.7
"$PKGCOL_BIN" upload "$FIXTURE_DIR/pypi.pkgcol.tar.gz"

log "collect 并上传 Go 包"
GOPROXY=https://proxy.golang.org,direct GOSUMDB=sum.golang.org "$PKGCOL_BIN" collect --output "$FIXTURE_DIR/go.pkgcol.tar.gz" go "$COLLECT_DIR/go/go.mod"
"$PKGCOL_BIN" upload "$FIXTURE_DIR/go.pkgcol.tar.gz"
verify_package go github.com%2Fpkg%2Ferrors v0.9.1
"$PKGCOL_BIN" upload "$FIXTURE_DIR/go.pkgcol.tar.gz"

log "collect 并上传 Conda 包"
CONDA_PKGS_DIRS="$PLAYGROUND/conda-pkgs" "$PKGCOL_BIN" collect --output "$FIXTURE_DIR/conda.pkgcol.tar.gz" conda "$COLLECT_DIR/conda/explicit.txt"
"$PKGCOL_BIN" upload "$FIXTURE_DIR/conda.pkgcol.tar.gz"
read -r CONDA_CHANNEL CONDA_NAME CONDA_VERSION < <(python - "$FIXTURE_DIR/conda.pkgcol.tar.gz" <<'EOF_PY'
import json
import sys
import tarfile

with tarfile.open(sys.argv[1], "r:gz") as archive:
    manifest = json.load(archive.extractfile("manifest.json"))
package = manifest["packages"][0]
print(package["metadata"]["channel"], package["name"], package["version"])
EOF_PY
)
verify_package conda "$CONDA_CHANNEL%2F$CONDA_NAME" "$CONDA_VERSION"
"$PKGCOL_BIN" upload "$FIXTURE_DIR/conda.pkgcol.tar.gz"

log "全部 Gitea 集成测试通过"
