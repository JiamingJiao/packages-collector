$ErrorActionPreference = "Stop"

# 这个脚本针对 Windows 上真实 Gitea Package Registry 测试 collect 到 upload 的主路径.

$RootDir = Split-Path -Parent $PSScriptRoot
$Playground = Join-Path $RootDir "test-playground\integration-gitea"
$BinDir = Join-Path $Playground "bin"
$FixtureDir = Join-Path $Playground "fixtures"
$CollectDir = Join-Path $Playground "collect"
$PkgcolBin = Join-Path $BinDir "pkgcol.exe"
$PyPIVenv = Join-Path $Playground "pypi-venv"
$GoBin = if ($env:GO_BIN) { $env:GO_BIN } elseif (Get-Command go -ErrorAction SilentlyContinue) { "go" } else { "C:\Program Files\Go\bin\go.exe" }
$DefaultCondaPrefix = Join-Path $env:USERPROFILE "miniforge3\envs\pkgcol-integration"
$PkgcolTestCondaEnvPrefix = if ($env:PKGCOL_TEST_CONDA_ENV_PREFIX) { $env:PKGCOL_TEST_CONDA_ENV_PREFIX } else { $DefaultCondaPrefix }
$RunGitea = Join-Path $RootDir "tests\run-gitea.ps1"
$GiteaUser = if ($env:PKGCOL_GITEA_USERNAME) { $env:PKGCOL_GITEA_USERNAME } else { "pkgcoladmin" }
$GiteaHost = if ($env:PKGCOL_GITEA_HOST) { $env:PKGCOL_GITEA_HOST } else { "localhost" }
$GiteaPort = if ($env:PKGCOL_GITEA_PORT) { $env:PKGCOL_GITEA_PORT } else { "13000" }
$GiteaUrl = "http://${GiteaHost}:${GiteaPort}"
$GiteaTokenFile = Join-Path $RootDir "test-playground\gitea\token-$GiteaUser"

Remove-Item -Recurse -Force -ErrorAction SilentlyContinue -Path $BinDir, $FixtureDir, $CollectDir, $PyPIVenv
New-Item -ItemType Directory -Force -Path $BinDir, $FixtureDir, $CollectDir | Out-Null

# Write-Log 输出集成测试阶段标题, 输入参数为要显示的文本, 无返回值.
function Write-Log([string]$Message) {
	Write-Host ""
	Write-Host "==> $Message"
}

# Require-Command 检查命令是否存在, 输入参数为命令名, 无返回值.
function Require-Command([string]$Name) {
	if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
		throw "缺少命令: $Name"
	}
}

# Invoke-Native 执行原生命令并检查退出码, 输入参数为脚本块, 输出脚本块结果.
function Invoke-Native([scriptblock]$Script) {
	$result = & $Script
	if ($LASTEXITCODE -ne 0) {
		throw "命令失败, exit code: $LASTEXITCODE"
	}
	return $result
}

# Use-TestCondaEnv 把测试用 Conda 环境加入 PATH, 无输入参数和输出值.
function Use-TestCondaEnv {
	$python = Join-Path $PkgcolTestCondaEnvPrefix "python.exe"
	if (-not (Test-Path $python)) {
		throw "缺少测试 Conda 环境: $PkgcolTestCondaEnvPrefix"
	}
	$miniforgeRoot = Split-Path -Parent (Split-Path -Parent $PkgcolTestCondaEnvPrefix)
	$paths = @(
		$PkgcolTestCondaEnvPrefix,
		(Join-Path $PkgcolTestCondaEnvPrefix "Scripts"),
		(Join-Path $PkgcolTestCondaEnvPrefix "Library\bin"),
		(Join-Path $miniforgeRoot "condabin"),
		(Join-Path $miniforgeRoot "Scripts")
	)
	$env:PATH = ($paths -join [IO.Path]::PathSeparator) + [IO.Path]::PathSeparator + $env:PATH
}

# Invoke-WithEnv 在临时环境变量下执行脚本块, 输入参数为变量表和脚本块, 输出脚本块结果.
function Invoke-WithEnv([hashtable]$Vars, [scriptblock]$Script) {
	$old = @{}
	foreach ($key in $Vars.Keys) {
		$old[$key] = [Environment]::GetEnvironmentVariable($key, "Process")
		[Environment]::SetEnvironmentVariable($key, [string]$Vars[$key], "Process")
	}
	try {
		& $Script
		if ($LASTEXITCODE -ne 0) {
			throw "命令失败, exit code: $LASTEXITCODE"
		}
	} finally {
		foreach ($key in $Vars.Keys) {
			[Environment]::SetEnvironmentVariable($key, $old[$key], "Process")
		}
	}
}

# Test-Package 通过 Gitea API 验证包存在, 输入参数为类型, 名称和版本, 无返回值.
function Test-Package([string]$Kind, [string]$Name, [string]$Version) {
	$url = "$env:PKGCOL_GITEA_URL/api/v1/packages/$env:PKGCOL_GITEA_OWNER/$Kind/$Name/$Version"
	Invoke-WebRequest -Uri $url -Headers @{ Authorization = "token $env:PKGCOL_GITEA_TOKEN" } -UseBasicParsing | Out-Null
}

# New-NpmCollectProject 创建 npm collect 测试项目, 无输入参数和输出值.
function New-NpmCollectProject {
	$npmDir = Join-Path $CollectDir "npm"
	Remove-Item -Recurse -Force -ErrorAction SilentlyContinue -Path $npmDir
	New-Item -ItemType Directory -Force -Path $npmDir | Out-Null
	$packageJson = @"
{
  "name": "pkgcol-npm-collect-fixture",
  "version": "0.1.0",
  "private": true,
  "dependencies": {
    "left-pad": "1.3.0"
  }
}
"@
	Set-Content -Encoding ASCII -Path (Join-Path $npmDir "package.json") -Value $packageJson
}

# New-PyPICollectProject 创建 PyPI collect 测试项目, 无输入参数和输出值.
function New-PyPICollectProject {
	$pypiDir = Join-Path $CollectDir "pypi"
	Remove-Item -Recurse -Force -ErrorAction SilentlyContinue -Path $pypiDir
	New-Item -ItemType Directory -Force -Path $pypiDir | Out-Null
	Invoke-Native { & python -m venv $PyPIVenv } | Out-Null
	$venvPython = Join-Path $PyPIVenv "Scripts\python.exe"
	Invoke-Native { & $venvPython -m pip install idna==3.7 } | Out-Null
}

# New-GoCollectProject 创建 Go collect 测试项目, 无输入参数和输出值.
function New-GoCollectProject {
	$goDir = Join-Path $CollectDir "go"
	Remove-Item -Recurse -Force -ErrorAction SilentlyContinue -Path $goDir
	New-Item -ItemType Directory -Force -Path $goDir | Out-Null
	$goMod = @"
module pkgcol-go-collect-fixture

go 1.22

require github.com/pkg/errors v0.9.1
"@
	Set-Content -Encoding ASCII -Path (Join-Path $goDir "go.mod") -Value $goMod
}

# New-CondaCollectProject 创建 Conda explicit collect 测试清单, 无输入参数和输出值.
function New-CondaCollectProject {
	$condaDir = Join-Path $CollectDir "conda"
	$explicit = Join-Path $condaDir "explicit.txt"
	Remove-Item -Recurse -Force -ErrorAction SilentlyContinue -Path $condaDir
	New-Item -ItemType Directory -Force -Path $condaDir | Out-Null
	$lines = & conda list --explicit --prefix $PkgcolTestCondaEnvPrefix
	if ($LASTEXITCODE -ne 0) {
		throw "conda list --explicit 失败"
	}
	$pkg = $lines | Where-Object { $_ -match "/ca-certificates-[^/]*\.(conda|tar\.bz2)(#.*)?$" } | Select-Object -First 1
	if (-not $pkg) {
		throw "无法从测试 Conda 环境找到 ca-certificates 包"
	}
	$explicitLines = "@EXPLICIT", $pkg
	Set-Content -Encoding ASCII -Path $explicit -Value $explicitLines
}

Write-Log "检查本地命令"
Use-TestCondaEnv
Require-Command conda
Require-Command npm
Require-Command python
Require-Command twine
if ($GoBin -eq "go") {
	Require-Command go
} elseif (-not (Test-Path $GoBin)) {
	throw "缺少 Go: $GoBin"
} else {
	$env:PATH = (Split-Path -Parent $GoBin) + [IO.Path]::PathSeparator + $env:PATH
}

Write-Log "启动本地 Gitea"
Invoke-Native { & powershell -ExecutionPolicy Bypass -File $RunGitea start } | Out-Null
$env:PKGCOL_GITEA_URL = $GiteaUrl
$env:PKGCOL_GITEA_OWNER = $GiteaUser
$env:PKGCOL_GITEA_USERNAME = $GiteaUser
$env:PKGCOL_GITEA_TOKEN = (Get-Content -Raw -Path $GiteaTokenFile).Trim()

Write-Log "构建 pkgcol"
$env:GOCACHE = Join-Path $RootDir ".cache\go-build"
New-Item -ItemType Directory -Force -Path $env:GOCACHE | Out-Null
Push-Location $RootDir
try {
	Invoke-Native { & $GoBin build -o $PkgcolBin ./cmd/pkgcol } | Out-Null
} finally {
	Pop-Location
}

Write-Log "准备 collect 测试项目"
New-NpmCollectProject
New-PyPICollectProject
New-GoCollectProject
New-CondaCollectProject

Write-Log "collect 并上传 npm 包"
Invoke-WithEnv @{ NPM_CONFIG_REGISTRY = "https://registry.npmjs.org/" } {
	& $PkgcolBin collect --output (Join-Path $FixtureDir "npm.pkgcol.tar.gz") npm (Join-Path $CollectDir "npm\package.json")
}
if (Test-Path (Join-Path $CollectDir "npm\package-lock.json")) {
	throw "npm collect 不应在用户项目目录生成 package-lock.json"
}
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "npm.pkgcol.tar.gz") } | Out-Null
Test-Package npm left-pad 1.3.0
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "npm.pkgcol.tar.gz") } | Out-Null

Write-Log "collect 并上传 PyPI 包"
$venvScripts = Join-Path $PyPIVenv "Scripts"
Invoke-WithEnv @{ PATH = $venvScripts + [IO.Path]::PathSeparator + $env:PATH; VIRTUAL_ENV = $PyPIVenv; PIP_INDEX_URL = "https://pypi.org/simple"; PIP_DISABLE_PIP_VERSION_CHECK = "1" } {
	Push-Location (Join-Path $CollectDir "pypi")
	try {
		& $PkgcolBin collect --output (Join-Path $FixtureDir "pypi.pkgcol.tar.gz") pypi
	} finally {
		Pop-Location
	}
}
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "pypi.pkgcol.tar.gz") } | Out-Null
Test-Package pypi idna 3.7
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "pypi.pkgcol.tar.gz") } | Out-Null

Write-Log "collect 并上传 Go 包"
Invoke-WithEnv @{ GOPROXY = "https://proxy.golang.org,direct"; GOSUMDB = "sum.golang.org" } {
	& $PkgcolBin collect --output (Join-Path $FixtureDir "go.pkgcol.tar.gz") go (Join-Path $CollectDir "go\go.mod")
}
if (Test-Path (Join-Path $CollectDir "go\go.sum")) {
	throw "Go collect 不应在用户项目目录生成 go.sum"
}
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "go.pkgcol.tar.gz") } | Out-Null
Test-Package go "github.com%2Fpkg%2Ferrors" v0.9.1
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "go.pkgcol.tar.gz") } | Out-Null

Write-Log "collect 并上传 Conda 包"
Invoke-WithEnv @{ CONDA_PKGS_DIRS = (Join-Path $Playground "conda-pkgs") } {
	& $PkgcolBin collect --output (Join-Path $FixtureDir "conda.pkgcol.tar.gz") conda (Join-Path $CollectDir "conda\explicit.txt")
}
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "conda.pkgcol.tar.gz") } | Out-Null
$pythonCode = @'
import json
import sys
import tarfile

with tarfile.open(sys.argv[1], "r:gz") as archive:
    manifest = json.load(archive.extractfile("manifest.json"))
package = manifest["packages"][0]
print(package["metadata"]["channel"], package["name"], package["version"])
'@
$pythonScript = Join-Path $Playground "read-conda-manifest.py"
Set-Content -Encoding ASCII -Path $pythonScript -Value $pythonCode
$condaParts = (& python $pythonScript (Join-Path $FixtureDir "conda.pkgcol.tar.gz")).Split(" ")
if ($LASTEXITCODE -ne 0) {
	throw "读取 Conda manifest 失败"
}
Test-Package conda "$($condaParts[0])%2F$($condaParts[1])" $condaParts[2]
Invoke-Native { & $PkgcolBin upload (Join-Path $FixtureDir "conda.pkgcol.tar.gz") } | Out-Null

Write-Log "全部 Gitea 集成测试通过"
