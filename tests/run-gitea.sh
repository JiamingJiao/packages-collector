#!/usr/bin/env bash
set -euo pipefail

# 这个脚本只管理测试用 Gitea, 所有状态都放在 test-playground/gitea.

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
PLAYGROUND="$ROOT_DIR/test-playground"
GITEA_VERSION="${PKGCOL_GITEA_VERSION:-1.25.5}"
GITEA_PORT="${PKGCOL_GITEA_PORT:-13000}"
GITEA_HOST="${PKGCOL_GITEA_HOST:-localhost}"
GITEA_USER="${PKGCOL_GITEA_USERNAME:-pkgcoladmin}"
GITEA_PASSWORD="${PKGCOL_GITEA_PASSWORD:-pkgcoladmin-password-12345}"
GITEA_EMAIL="${PKGCOL_GITEA_EMAIL:-pkgcoladmin@example.test}"
GITEA_ROOT="$PLAYGROUND/gitea"
GITEA_WORK="$GITEA_ROOT/work"
GITEA_CUSTOM="$GITEA_WORK/custom"
GITEA_CONFIG="$GITEA_CUSTOM/conf/app.ini"
GITEA_PID="$GITEA_ROOT/gitea.pid"
GITEA_LOG="$GITEA_ROOT/gitea.log"
GITEA_TOKEN_FILE="$GITEA_ROOT/token-$GITEA_USER"
GITEA_URL="http://$GITEA_HOST:$GITEA_PORT"

# detect_arch 输出当前系统对应的 Gitea 二进制架构名, 无输入参数.
detect_arch() {
	case "$(uname -m)" in
		x86_64 | amd64) echo "amd64" ;;
		aarch64 | arm64) echo "arm64" ;;
		*) echo "不支持的系统架构: $(uname -m)" >&2; exit 1 ;;
	esac
}

# gitea_bin 输出测试用 Gitea 二进制路径, 无输入参数.
gitea_bin() {
	echo "$GITEA_ROOT/bin/gitea-$GITEA_VERSION-linux-$(detect_arch)"
}

# ensure_gitea 确保本地存在可执行的 Gitea 二进制, 无输入参数和输出值.
ensure_gitea() {
	local bin
	bin=$(gitea_bin)
	if [[ -x "$bin" ]]; then
		return
	fi
	mkdir -p "$(dirname "$bin")"
	local url="https://dl.gitea.com/gitea/$GITEA_VERSION/gitea-$GITEA_VERSION-linux-$(detect_arch)"
	echo "下载 Gitea $GITEA_VERSION: $url"
	curl -fL "$url" -o "$bin"
	chmod +x "$bin"
}

# write_config 写入测试用 Gitea 配置文件, 无输入参数和输出值.
write_config() {
	mkdir -p "$GITEA_CUSTOM/conf" "$GITEA_WORK/data" "$GITEA_WORK/repositories" "$GITEA_ROOT/log"
	cat > "$GITEA_CONFIG" <<EOF_CONFIG
APP_NAME = PKGCOL Integration Gitea
RUN_USER = ${USER:-git}
WORK_PATH = $GITEA_WORK

[server]
APP_DATA_PATH = $GITEA_WORK/data
DOMAIN = $GITEA_HOST
HTTP_ADDR = $GITEA_HOST
HTTP_PORT = $GITEA_PORT
ROOT_URL = $GITEA_URL/
DISABLE_SSH = true
START_SSH_SERVER = false
LFS_START_SERVER = false

[database]
DB_TYPE = sqlite3
PATH = $GITEA_WORK/data/gitea.db

[repository]
ROOT = $GITEA_WORK/repositories

[security]
INSTALL_LOCK = true
SECRET_KEY = pkgcol-integration-secret-key
INTERNAL_TOKEN = pkgcol-integration-internal-token
PASSWORD_HASH_ALGO = pbkdf2

[service]
DISABLE_REGISTRATION = true
REQUIRE_SIGNIN_VIEW = false

[packages]
ENABLED = true

[log]
MODE = file
LEVEL = info
ROOT_PATH = $GITEA_ROOT/log
EOF_CONFIG
}

# is_running 检查 pid 文件中的 Gitea 进程是否仍在运行, 无输入参数, 退出码表示结果.
is_running() {
	[[ -f "$GITEA_PID" ]] && kill -0 "$(cat "$GITEA_PID")" 2>/dev/null
}

# wait_ready 等待 Gitea HTTP API 可访问, 无输入参数和输出值.
wait_ready() {
	for _ in $(seq 1 120); do
		if curl --noproxy '*' -fsS "$GITEA_URL/api/v1/version" >/dev/null 2>&1; then
			return
		fi
		sleep 0.5
	done
	echo "Gitea 未能按时启动, 日志: $GITEA_LOG" >&2
	tail -80 "$GITEA_LOG" >&2 || true
	exit 1
}

# create_user 创建测试管理员用户, 无输入参数和输出值.
create_user() {
	local bin
	bin=$(gitea_bin)
	if "$bin" --work-path "$GITEA_WORK" --custom-path "$GITEA_CUSTOM" --config "$GITEA_CONFIG" admin user list | awk -v user="$GITEA_USER" 'NR > 1 && $2 == user { found = 1 } END { exit !found }'; then
		return
	fi
	"$bin" --work-path "$GITEA_WORK" --custom-path "$GITEA_CUSTOM" --config "$GITEA_CONFIG" admin user create \
		--username "$GITEA_USER" \
		--password "$GITEA_PASSWORD" \
		--email "$GITEA_EMAIL" \
		--admin \
		--must-change-password=false
}

# create_token 创建并保存测试用 package token, 无输入参数和输出值.
create_token() {
	if [[ -s "$GITEA_TOKEN_FILE" ]]; then
		return
	fi
	local response token
	response=$(curl --noproxy '*' -fsS \
		-u "$GITEA_USER:$GITEA_PASSWORD" \
		-H "Content-Type: application/json" \
		-d "{\"name\":\"pkgcol-integration-$(date +%s)\",\"scopes\":[\"write:package\",\"read:package\",\"read:user\"]}" \
		"$GITEA_URL/api/v1/users/$GITEA_USER/tokens")
	token=$(printf '%s\n' "$response" | sed -n 's/.*"sha1"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
	if [[ -z "$token" ]]; then
		echo "无法从 Gitea token 响应中解析 token: $response" >&2
		exit 1
	fi
	printf '%s' "$token" > "$GITEA_TOKEN_FILE"
	chmod 0600 "$GITEA_TOKEN_FILE"
}

# start_gitea 启动测试用 Gitea 并准备用户和 token, 无输入参数和输出值.
start_gitea() {
	ensure_gitea
	write_config
	if is_running; then
		wait_ready
	else
		nohup "$(gitea_bin)" --work-path "$GITEA_WORK" --custom-path "$GITEA_CUSTOM" --config "$GITEA_CONFIG" web > "$GITEA_LOG" 2>&1 &
		echo "$!" > "$GITEA_PID"
		wait_ready
	fi
	create_user
	create_token
}

# stop_gitea 停止 pid 文件指向的测试用 Gitea 进程, 无输入参数和输出值.
stop_gitea() {
	if is_running; then
		kill "$(cat "$GITEA_PID")"
		for _ in $(seq 1 40); do
			if ! is_running; then
				break
			fi
			sleep 0.25
		done
	fi
	rm -f "$GITEA_PID"
}

# print_env 输出 pkgcol 上传所需的环境变量, 无输入参数.
print_env() {
	start_gitea
	printf 'PKGCOL_GITEA_URL=%s\n' "$GITEA_URL"
	printf 'PKGCOL_GITEA_OWNER=%s\n' "$GITEA_USER"
	printf 'PKGCOL_GITEA_USERNAME=%s\n' "$GITEA_USER"
	printf 'PKGCOL_GITEA_TOKEN=%s\n' "$(cat "$GITEA_TOKEN_FILE")"
}

case "${1:-start}" in
	start) start_gitea; echo "$GITEA_URL" ;;
	stop) stop_gitea ;;
	restart) stop_gitea; start_gitea; echo "$GITEA_URL" ;;
	env) print_env ;;
	status)
		if is_running; then
			echo "running $GITEA_URL"
		else
			echo "stopped"
			exit 1
		fi
		;;
	*)
		echo "用法: $0 [start|stop|restart|env|status]" >&2
		exit 2
		;;
esac
