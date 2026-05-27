# 开发计划

## 功能整体

- [x] 联网电脑执行 `collect`, 生成包含 `manifest.json` 和包文件的 `.tar.gz` 归档.
- [x] 用户把归档复制到内网电脑.
- [x] 内网电脑执行 `upload`, 只依赖归档内容上传到 Gitea Package Registry.
- [x] `manifest.json` 是 `collect` 和 `upload` 之间的唯一数据契约.

## 公用需求

- [x] MVP 版支持 npm, PyPI, Go, Conda 四类包管理器的真实包文件收集.
- [x] MVP 版支持 npm, PyPI, Go, Conda 四类包管理器上传到 Gitea Package Registry.
- [x] `pkgcol init` 修改用户级 registry 配置前输出警告, 并要求用户手动确认.
- [ ] 为 `init` 增加用户级 registry 配置备份.
- [ ] 提供 `pkgcol restore [manager]`, 用于恢复 `pkgcol init` 备份的用户级 registry 配置.
- [ ] 后续新增配置项也必须先告警再修改用户级配置.
- [ ] 上传前校验 `manifest.json` 中每个包的必要字段.
- [ ] 为包文件增加可选 `sha256` 记录和校验.
- [x] `collect` 支持通过 `--baseline-manifest` 提供基线, 只收集基线 manifest 中不存在的包.
- [ ] 在认证或权限失败时提示 token 需要 Gitea `write:package` 权限.
- [ ] 统一分类常见上传错误, 包括 `400`, `401`, `403`, `404`, `409`.
- [x] `collect` 输出读取或生成的包管理清单路径.
- [x] `collect` 和 `upload` 输出正在执行的外部命令.
- [x] `collect` 和 `upload` 实时输出外部命令的 stdout 和 stderr.
- [x] `collect` 输出识别到的包管理器和写入的归档路径.
- [x] `upload` 输出读取的归档路径和 `manifest.json` 中的包数量.
- [x] `collect` 和 `upload` 输出当前纳入归档或上传的包.
- [x] `collect` 支持全局 verbosity 选项, 用于输出更详细的文件处理进度.
- [x] `pkgcol --help` 输出英文顶层用法, 命令作用和每个命令示例, 子命令 `--help` 输出英文参数说明.
- [x] README 提供从仓库根目录编译 CLI 的指引.
- [x] Windows 特有脚本 `.cmd`, `.bat`, `.ps1` 使用 CRLF 换行, 其他文本默认使用 LF.
- [ ] 同时支持 Linux 和 Windows.

## 公用架构

- [x] `collect` 负责在隔离目录调用包管理器能力收集真实包文件并写入归档, 不修改用户项目目录.
- [x] `upload` 负责读取归档和 `manifest.json`, 不依赖联网机器上的项目目录.
- [ ] 保持 `upload` 不重新解析项目依赖文件.
- [x] 增量收集的基线由用户显式提供, 工具不在本地保存历史状态.
- [x] npm assets 通过 Gitea Generic Package Registry 保存可查询的包级索引和去重后的实体文件.

## 公用方案

- [x] 最终版支持所有包管理器在隔离目录优先复用 cache 中已有的真实包文件, 找不到时用对应包管理器下载后再收集.

## npm 方案

- [x] `collect` 支持 npm 真实包文件收集.
- [x] `upload` 支持 npm 包上传到 Gitea Package Registry.
- [x] `collect` 默认读取 `package-lock.json`, `package.json` 只作为显式求解入口, 并在隔离目录运行 `npm install --package-lock-only --ignore-scripts` 生成 lockfile.
- [x] npm collect 的 `npm pack` 阶段不传 `--prefer-offline`, 避免本地 npm metadata 过期时误报版本不存在.

- [x] `collect` 支持通过隔离的真实 `npm ci` 捕获 npm tarball 之外产生的 `package-overlay` 和 `cache-overlay` assets.
- [x] npm assets 按 `sha256` 内容寻址去重.
- [x] `upload` 为每个 npm 包版本上传 `assets.json`, 没有额外 assets 时上传空索引.
- [x] `pkgcol assets install package-lock.json` 按 lockfile 查询 `assets.json`, 下载并还原当前平台和架构需要的 npm assets.
- [x] `pkgcol assets install package-lock.json` 查询 `assets.json` 返回 `404` 时视为该 npm 包版本缺少 asset 索引并报错.
- [x] `pkgcol npm install` 接管离线 npm 安装, 执行 `npm ci --ignore-scripts` 后自动执行 npm assets 安装.
- [ ] 最终版 `collect` 检查隔离项目目录中 `node_modules` 和 npm cache 之外的安装差异, 列出候选路径让用户选择是否纳入 npm assets.
- [x] `collect npm` 默认输出 npm assets 捕获的阶段级进度, `-v` 输出正在扫描, 比较或写入的文件.

## PyPI 方案

- [x] `collect` 支持 PyPI 真实包文件收集.
- [x] `upload` 支持 PyPI 包上传到 Gitea Package Registry.
- [x] `collect` 未指定文件时执行 `python -m pip freeze` 生成临时 pinned requirements, 再调用 `pip download` 收集当前环境中的直接和间接依赖.
- [x] PyPI 遵循公用 cache 优先, 找不到时下载的最终版收集逻辑.
- [ ] `collect pypi` 默认输出下载和归档阶段进度, `-v` 输出正在纳入归档的包文件.

## Go 方案

- [x] `collect` 支持 Go 真实包文件收集.
- [x] `upload` 支持 Go 包上传到 Gitea Package Registry.
- [x] Go 遵循公用 cache 优先, 找不到时下载的最终版收集逻辑.
- [ ] `collect go` 默认输出模块下载和归档阶段进度, `-v` 输出正在复制的 module zip 文件.

## Conda 方案

- [x] `collect` 从当前 Conda 环境的 explicit 清单收集 `.conda` 或 `.tar.bz2` 包文件.
- [x] `collect` 支持用户指定 `conda list --explicit` 生成的清单文件.
- [x] `collect` 在 cache 中找不到包文件时, 调用 Conda 下载后再收集.
- [x] `collect` 在 `manifest.json` 中记录包文件名, 包名, 版本, build, 平台和 channel.
- [x] `upload` 支持 Conda 包上传到 Gitea Package Registry.
- [ ] `collect conda` 默认输出 cache 检查, 缺失包下载和归档阶段进度, `-v` 输出正在检查或纳入归档的包文件.
- [ ] 支持从 `environment.yml` 求解并收集.
- [ ] 使用用户级正常安装的 Conda 或 Miniforge, 不在本项目目录安装 Conda 环境.
- [ ] 第一版一次只处理一个平台.
- [ ] 要求 channel 显式配置, 避免收集到非预期来源的包.
