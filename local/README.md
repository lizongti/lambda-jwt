# 本机虚拟域名（Docker Compose 版）

用 Docker 容器承载 **自签 CA/SAN 证书生成** 与 **Go TLS 反向代理**，把线上三个 execute-api API 映射到本机 `sbox-a/b/c.sandbox.local`。

> Windows 的 **hosts 写入** 与 **CA 安装到当前用户受信任根** 无法由容器越权完成，仍由 `setup-host.ps1` / `remove-host.ps1` 在宿主机执行（会弹一次 UAC）。

## 前置条件

- 已运行 `scripts/02-deploy.sh`，根目录 `sandbox.env` 中存在：
  - `ISSUER_API_URL`
  - `PROTECTED_API_URL`
  - `DEMO_API_URL`
- Docker Desktop 已启动。

## 启动办法

```bash
cd local

# 1. 构建并启动代理容器（首次自动生成 CA + SAN 证书到 ./certs/）
docker compose up -d --build

# 2. 安装 CA 并写入 hosts（PowerShell，会弹一次 UAC，请允许）
powershell -NoProfile -ExecutionPolicy Bypass -File setup-host.ps1

# 3. 查看运行状态与日志
docker compose ps
docker compose logs -f proxy
```

## 访问 Web 路径

| 用途 | URL |
|---|---|
| **主演示入口（推荐）** | https://sbox-c.sandbox.local/demo/index.html |
| 子前端模拟页 | https://sbox-c.sandbox.local/demo/app.html |
| A 签发方 OIDC discovery | https://sbox-a.sandbox.local/oidc/.well-known/openid-configuration |
| A 签发方 JWKS | https://sbox-a.sandbox.local/oidc/jwks.json |
| B 免鉴权回调测试 | https://sbox-b.sandbox.local/api/payinadmin/v1/admin-notify-test |

浏览器操作：打开主入口 → 点「签发 token 并打开子前端」→ 在 iframe 里点「调用受保护接口（带 token）」应看到 **HTTP 200 + claims**。

## 停止 / 清理

```bash
cd local

# 1. 移除 CA 与 hosts（PowerShell，会弹 UAC）
powershell -NoProfile -ExecutionPolicy Bypass -File remove-host.ps1

# 2. 停止并删除容器
docker compose down

# 3. 如需重新生成证书，删除 certs/ 后重新 up
# rm -rf certs/
```

## 文件说明

| 文件 | 作用 |
|---|---|
| `Dockerfile` | 多阶段构建：Go 编译代理 + Alpine/openssl 运行时 |
| `docker-compose.yml` | 代理服务，映射 `127.0.0.1:443`，挂载 `./certs`，读取 `../sandbox.env` |
| `entrypoint.sh` | 容器启动时生成 CA/SAN 证书与 `upstreams.json`，然后启动代理 |
| `proxy.go` | Go 标准库 TLS 反向代理（按 Host 透传到线上 A/B/C） |
| `setup-host.ps1` | Windows 宿主机：安装 CA 到 `CurrentUser\Root` + 写 hosts |
| `remove-host.ps1` | Windows 宿主机：移除 CA + 清理 hosts |
| `certs/` | 运行时生成的 CA 私钥/证书、站点私钥/证书（不入库） |

## 与旧脚本的关系

- 旧脚本 `scripts/local-domain/05-local-domain.sh` / `06-remove-local-domain.sh` 仍然可用，二者任选其一。
- Docker 版优势：证书与代理环境一致、不依赖本机 Go 安装、重建只需 `docker compose up -d --build`。
