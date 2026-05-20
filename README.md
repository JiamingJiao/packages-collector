# packages-collector

`pkgcol` 用于把项目依赖打包后上传到内部 Gitea Package Registry.

## 支持的包管理器

- npm.
- PyPI.
- Go.
- Conda.

## 操作顺序

1. 在联网电脑上收集依赖:

   ```bash
   pkgcol collect [manager] [file] --output deps.pkgcol.tar.gz
   ```

2. 把生成的压缩包复制到内网电脑.

3. 在内网电脑上上传依赖:

   ```bash
   pkgcol upload deps.pkgcol.tar.gz
   ```

4. 初次使用时, 配置内网的 registry:

   ```bash
   pkgcol init [manager] [url]
   ```

`manager` 可以是 `npm`, `pypi`, `go`, 或 `conda`. 不传 `manager` 时, `pkgcol collect` 会从当前目录自动识别.

`file` 是依赖文件路径. 不传 `file` 时, 各包管理器会优先复用本机 cache 中已有的真实包文件, 找不到时由包管理器下载后再收集.

- npm 默认读取 `package-lock.json`, 没有时读取 `package.json`.
- PyPI 默认读取 `requirements.txt`.
- Go 默认读取 `go.mod`.
- Conda 默认读取当前 Conda 环境的 explicit 清单. `file` 可以指定 `conda list --explicit` 生成的清单文件.

## 配置项

```text
PKGCOL_GITEA_URL=https://10.2.41.190:8921
PKGCOL_GITEA_OWNER=shared-packages
PKGCOL_GITEA_USERNAME=<username>
PKGCOL_GITEA_TOKEN=<token>
```

上传需要 Gitea token, 权限为 `write:package`.

默认 owner 是 `shared-packages`. 所有用户都应加入这个组织, 用于共享依赖包.

## 注意事项

- `pkgcol upload` 默认跳过已存在包.
- `pkgcol init` 会修改用户级 registry 配置. 执行前会输出警告信息, 并要求用户手动确认.
- PyPI 上传需要本机可用的 `twine`.
