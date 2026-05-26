$ErrorActionPreference = "Stop"

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

# 这个脚本只管理 Windows 测试用 Gitea, 所有状态都放在 test-playground/gitea.

$RootDir = Split-Path -Parent $PSScriptRoot
$Playground = Join-Path $RootDir "test-playground"
$GiteaVersion = if ($env:PKGCOL_GITEA_VERSION) { $env:PKGCOL_GITEA_VERSION } else { "1.25.5" }
$GiteaPort = if ($env:PKGCOL_GITEA_PORT) { $env:PKGCOL_GITEA_PORT } else { "13000" }
$GiteaHost = if ($env:PKGCOL_GITEA_HOST) { $env:PKGCOL_GITEA_HOST } else { "localhost" }
$GiteaUser = if ($env:PKGCOL_GITEA_USERNAME) { $env:PKGCOL_GITEA_USERNAME } else { "pkgcoladmin" }
$GiteaPassword = if ($env:PKGCOL_GITEA_PASSWORD) { $env:PKGCOL_GITEA_PASSWORD } else { "pkgcoladmin-password-12345" }
$GiteaEmail = if ($env:PKGCOL_GITEA_EMAIL) { $env:PKGCOL_GITEA_EMAIL } else { "pkgcoladmin@example.test" }
$GiteaRoot = Join-Path $Playground "gitea"
$GiteaWork = Join-Path $GiteaRoot "work"
$GiteaCustom = Join-Path $GiteaWork "custom"
$GiteaConfig = Join-Path $GiteaCustom "conf\app.ini"
$GiteaPid = Join-Path $GiteaRoot "gitea.pid"
$GiteaLog = Join-Path $GiteaRoot "gitea.log"
$GiteaErrLog = Join-Path $GiteaRoot "gitea.err.log"
$GiteaTokenFile = Join-Path $GiteaRoot "token-$GiteaUser"
$GiteaUrl = "http://${GiteaHost}:${GiteaPort}"

# Get-Arch 输出当前系统对应的 Gitea 二进制架构名, 无输入参数.
function Get-Arch {
	if ($env:PROCESSOR_ARCHITECTURE -match "ARM64" -or $env:PROCESSOR_ARCHITEW6432 -match "ARM64") {
		return "arm64"
	}
	return "amd64"
}

# Get-GiteaBin 输出测试用 Gitea 二进制路径, 无输入参数.
function Get-GiteaBin {
	$arch = Get-Arch
	return Join-Path $GiteaRoot "bin\gitea-$GiteaVersion-windows-4.0-$arch.exe"
}

# Ensure-Gitea 确保本地存在可执行的 Gitea 二进制, 无输入参数和输出值.
function Ensure-Gitea {
	$bin = Get-GiteaBin
	if (Test-Path $bin) {
		return
	}
	New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bin) | Out-Null
	$arch = Get-Arch
	$url = "https://dl.gitea.com/gitea/$GiteaVersion/gitea-$GiteaVersion-windows-4.0-$arch.exe"
	Write-Host "下载 Gitea ${GiteaVersion}: $url"
	Invoke-WebRequest -Uri $url -OutFile $bin -UseBasicParsing
}

# Write-GiteaConfig 写入测试用 Gitea 配置文件, 无输入参数和输出值.
function Write-GiteaConfig {
	New-Item -ItemType Directory -Force -Path (Join-Path $GiteaCustom "conf"), (Join-Path $GiteaWork "data"), (Join-Path $GiteaWork "repositories"), (Join-Path $GiteaRoot "log") | Out-Null
	$user = if ($env:USERNAME) { $env:USERNAME } else { "git" }
	$config = @"
APP_NAME = PKGCOL Integration Gitea
RUN_USER = $user
WORK_PATH = $GiteaWork

[server]
APP_DATA_PATH = $GiteaWork\data
DOMAIN = $GiteaHost
HTTP_ADDR = $GiteaHost
HTTP_PORT = $GiteaPort
ROOT_URL = $GiteaUrl/
DISABLE_SSH = true
START_SSH_SERVER = false
LFS_START_SERVER = false

[database]
DB_TYPE = sqlite3
PATH = $GiteaWork\data\gitea.db

[repository]
ROOT = $GiteaWork\repositories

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
ROOT_PATH = $GiteaRoot\log
"@
	Set-Content -Encoding UTF8 -Path $GiteaConfig -Value $config
}

# Test-GiteaRunning 检查 pid 文件中的 Gitea 进程是否仍在运行, 无输入参数, 输出布尔值.
function Test-GiteaRunning {
	if (-not (Test-Path $GiteaPid)) {
		return $false
	}
	$pidText = (Get-Content -Raw -Path $GiteaPid).Trim()
	if ($pidText -eq "") {
		return $false
	}
	$process = Get-Process -Id ([int]$pidText) -ErrorAction SilentlyContinue
	return $null -ne $process
}

# Wait-GiteaReady 等待 Gitea HTTP API 可访问, 无输入参数和输出值.
function Wait-GiteaReady {
	for ($i = 0; $i -lt 120; $i++) {
		try {
			Invoke-WebRequest -Uri "$GiteaUrl/api/v1/version" -UseBasicParsing -TimeoutSec 10 | Out-Null
			return
		} catch {
			Start-Sleep -Milliseconds 500
		}
	}
	Write-Error "Gitea 未能按时启动, 日志: $GiteaLog $GiteaErrLog"
}

# New-BasicHeader 创建 HTTP Basic 认证头, 输入参数为用户名和密码, 输出 header map.
function New-BasicHeader([string]$Username, [string]$Password) {
	$bytes = [Text.Encoding]::ASCII.GetBytes("${Username}:${Password}")
	return @{ Authorization = "Basic " + [Convert]::ToBase64String($bytes) }
}

# New-GiteaUser 创建测试管理员用户, 无输入参数和输出值.
function New-GiteaUser {
	$bin = Get-GiteaBin
	$list = & $bin --work-path $GiteaWork --custom-path $GiteaCustom --config $GiteaConfig admin user list
	if ($list -match "\s$([regex]::Escape($GiteaUser))\s") {
		return
	}
	& $bin --work-path $GiteaWork --custom-path $GiteaCustom --config $GiteaConfig admin user create --username $GiteaUser --password $GiteaPassword --email $GiteaEmail --admin --must-change-password=false
}

# New-GiteaToken 创建并保存测试用 package token, 无输入参数和输出值.
function New-GiteaToken {
	if (Test-Path $GiteaTokenFile) {
		if ((Get-Item $GiteaTokenFile).Length -gt 0) {
			return
		}
	}
	$body = @{ name = "pkgcol-integration-$([DateTimeOffset]::UtcNow.ToUnixTimeSeconds())"; scopes = @("write:package", "read:package", "read:user") } | ConvertTo-Json -Compress
	$response = Invoke-RestMethod -Method Post -Uri "$GiteaUrl/api/v1/users/$GiteaUser/tokens" -Headers (New-BasicHeader $GiteaUser $GiteaPassword) -ContentType "application/json" -Body $body
	if (-not $response.sha1) {
		throw "无法从 Gitea token 响应中解析 token"
	}
	Set-Content -Encoding ASCII -NoNewline -Path $GiteaTokenFile -Value $response.sha1
}

# Start-Gitea 启动测试用 Gitea 并准备用户和 token, 无输入参数和输出值.
function Start-Gitea {
	Ensure-Gitea
	Write-GiteaConfig
	if (Test-GiteaRunning) {
		Wait-GiteaReady
	} else {
		$bin = Get-GiteaBin
		$process = Start-Process -FilePath $bin -ArgumentList @("--work-path", $GiteaWork, "--custom-path", $GiteaCustom, "--config", $GiteaConfig, "web") -RedirectStandardOutput $GiteaLog -RedirectStandardError $GiteaErrLog -PassThru -WindowStyle Hidden
		Set-Content -Encoding ASCII -NoNewline -Path $GiteaPid -Value $process.Id
		Wait-GiteaReady
	}
	New-GiteaUser
	New-GiteaToken
}

# Stop-Gitea 停止 pid 文件指向的测试用 Gitea 进程, 无输入参数和输出值.
function Stop-Gitea {
	if (Test-GiteaRunning) {
		$pidText = (Get-Content -Raw -Path $GiteaPid).Trim()
		Stop-Process -Id ([int]$pidText)
	}
	Remove-Item -Force -ErrorAction SilentlyContinue -Path $GiteaPid
}

# Write-PkgcolEnv 输出 pkgcol 上传所需的环境变量, 无输入参数.
function Write-PkgcolEnv {
	Start-Gitea
	Write-Output "PKGCOL_GITEA_URL=$GiteaUrl"
	Write-Output "PKGCOL_GITEA_OWNER=$GiteaUser"
	Write-Output "PKGCOL_GITEA_USERNAME=$GiteaUser"
	Write-Output "PKGCOL_GITEA_TOKEN=$(Get-Content -Raw -Path $GiteaTokenFile)"
}

$command = if ($args.Count -gt 0) { $args[0] } else { "start" }
switch ($command) {
	"start" {
		Start-Gitea
		Write-Output $GiteaUrl
	}
	"stop" {
		Stop-Gitea
	}
	"restart" {
		Stop-Gitea
		Start-Gitea
		Write-Output $GiteaUrl
	}
	"env" {
		Write-PkgcolEnv
	}
	"status" {
		if (Test-GiteaRunning) {
			Write-Output "running $GiteaUrl"
		} else {
			Write-Output "stopped"
			exit 1
		}
	}
	default {
		Write-Error "用法: .\run-gitea.ps1 [start|stop|restart|env|status]"
	}
}
