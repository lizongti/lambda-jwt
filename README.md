# SCP admin JWT 鉴权沙箱（aws-3 / ap-east-1）

按 `../SCP-admin网关JWT鉴权实施方案.md` 搭建的可运行测试场景，验证签发方、API Gateway 原生 JWT Authorizer、前端无感传递和跨域安全回归。**纯临时工程，不使用 payin 业务代码。**

## 形态：四个 Go Lambda · 三个 stack · 三个域名

签发在域名 A、鉴权在域名 B、静态网页在域名 C，浏览器从 C 跨域直连 A 和 B。四个业务 Lambda 均使用 Go、`provided.al2023` 和 `linux/arm64`，仓库应用与工具不再包含 Python 实现。

```text
域名 A  scp-jwt-issuer-sandbox    issuer/main.go + oidc/main.go + issuer/template.yaml
        issuer：POST /token；读取私钥与 JWKS、验证配对、成功缓存并本地 RS256 签名
        oidc：GET /oidc/.well-known/openid-configuration、GET /oidc/jwks.json
              只读取并缓存公钥 JWKS，没有私钥参数环境变量或读取权限

域名 B  scp-jwt-sandbox           protected/main.go + protected/template.yaml
        HttpApi + JwtAuthorizer + 别名路由 + 公开 OPTIONS + admin-notify-test
        不做本地验签，只回显 API Gateway 传入的 requestContext.authorizer.jwt.claims

域名 C  scp-jwt-demo-sandbox      demo/main.go + go:embed HTML + demo/template.yaml
        只托管 index.html / app.html / 动态 config.js，无签发代理路由
```

```text
浏览器 https://sbox-c.sandbox.local/demo/index.html
   │ POST https://sbox-a.sandbox.local/token
   │ iframe fragment 注入 / postMessage 续签
   ▼
/demo/app.html
   │ Authorization: Bearer <jwt>
   └─ POST https://sbox-b.sandbox.local/api/payinadmin/v1/...
        ├─ 正确 scope   → 200 + claims
        ├─ 无 token     → 401（API Gateway 返回）
        └─ scope 不匹配 → 403（API Gateway 返回）
```

## 当前部署（2026-12-10）

| 项 | 值 |
|---|---|
| 账号 / 区域 | 255491288557（profile `aws-3`）/ ap-east-1 |
| A stack / API | `scp-jwt-issuer-sandbox` / https://caqqmyxk8e.execute-api.ap-east-1.amazonaws.com |
| B stack / API | `scp-jwt-sandbox` / https://s33hoethvk.execute-api.ap-east-1.amazonaws.com |
| C stack / API | `scp-jwt-demo-sandbox` / https://4svtd76e95.execute-api.ap-east-1.amazonaws.com |
| 浏览器入口 | **https://sbox-c.sandbox.local/demo/index.html** |
| 页面使用的 A/B | `https://sbox-a.sandbox.local` / `https://sbox-b.sandbox.local` |
| Issuer / Audience / scope | `https://caqqmyxk8e.execute-api.ap-east-1.amazonaws.com/oidc` / `scp-admin` / `scp/payinadmin` |
| SSM 前缀 | `/scp-admin-jwt-sandbox` |
| 私钥参数 | `/scp-admin-jwt-sandbox/private-key`，SecureString，PKCS#8 PEM |
| 公钥参数 | `/scp-admin-jwt-sandbox/jwks`，String，单元素 JWKS JSON |
| 当前 `kid` | `i3AxCjN2BgCn99hPDe7ARiphMFO0ccV_mfRkzn92mUk` |
| 业务 Lambda | `scp-sandbox-issuer-function`、`scp-sandbox-oidc-function`、`scp-sandbox-payinadmin-function`、`scp-sandbox-payinadmin-demo-function` |
| 旧 KMS 遗留 | `263d3de0-e2f7-40b5-a835-a00d95b2fdc1` 已从模板移除，因 Retain 留在栈外；默认不调度删除 |

SSM SecureString 使用 SSM 默认 `aws/ssm` 密钥加密。迁移移除的是应用自有 SigningKey、`kms:Sign` 和 JWKS Custom Resource，并不表示 SSM 加密完全不使用 KMS 基础设施。

CORS allowlist（A、B 一致）：`http://127.0.0.1:8800`、`https://admin.slots-patch.com`、`https://www.luckycasinocenter.com`、`https://sbox-c.sandbox.local`。生产环境应使用精确 Origin，不使用 `*`。

## SSM RSA × JWKS：签发与验签

部署前的一次性 `cmd/keygen` 生成 RSA 2048 密钥对，私钥使用 PKCS#8 PEM，公钥生成单元素 JWKS。`kid` 是规范化 RSA JWK 的 RFC 7638 风格 SHA-256 thumbprint（Base64URL），因此同一公钥重复计算结果稳定，不再使用 KMS Key UUID。

| 数据 | 保存位置 | 使用方 | 安全边界 |
|---|---|---|---|
| PKCS#8 私钥 PEM | `${SSM_PREFIX}/private-key`，SecureString | keygen、issuer、minttoken、verify | 读取时解密；不写日志、响应、模板参数或普通环境变量 |
| 单元素 JWKS | `${SSM_PREFIX}/jwks`，String | keygen、issuer、oidc、minttoken、verify | 只含 RSA 公钥字段，可经 HTTPS 发布 |

```text
一次性准备   keygen：两个参数均不存在 → 生成并验证配对 → 禁止覆盖地创建
             两个均存在且匹配       → reused，不写参数
             半存在/无效/不匹配    → 非零退出，不修改参数

① 签发       C → A  POST /token → issuer Lambda
             issuer 首次请求 → SSM GetParameter 私钥(WithDecryption=true) + JWKS
             验证配对 → 写入执行环境内存缓存 → rsa.SignPKCS1v15(SHA-256)
             后续 token 请求复用成功缓存；失败结果不缓存，可重试

② 公钥发布   A discovery / JWKS → oidc Lambda
             discovery 不访问 SSM；oidc 首次 JWKS 请求只读取并验证公钥参数
             后续 JWKS 请求复用独立公钥缓存；oidc 没有私钥环境变量或权限

③ 验签       B Authorizer → A discovery → jwks_uri → JWKS
             C → B  Bearer JWT
             B 按 kid 选公钥，校验签名、iss、aud 和路由 scope → 200/401/403
             B Lambda 只接收网关注入的 claims
```

密钥模式为**无轮换**：工具没有 `--force`，部署不会重建或覆盖参数，issuer 也没有定时刷新。任何未来人工换钥都需要单独授权，并通过新部署或执行环境回收让进程重新加载。

## 文件

| 文件 | 作用 |
|---|---|
| `go.mod` / `go.sum` | 根 Go 模块与 AWS SDK、Lambda、UUID 依赖 |
| `internal/rsakeys/` | RSA 2048、PKCS#8、thumbprint `kid`、JWKS、配对验证、JWT 签名与验签 |
| `internal/ssmkeys/` | SSM 命名、读取、创建状态机与最小接口 |
| `cmd/keygen/` | 一次性创建、复用和 `--check` 校验 |
| `cmd/minttoken/` | 正负向测试 token：issuer/aud/sub/account/scope/lifetime/expired/no-clock-skew/tamper |
| `cmd/verify/` | Go HTTP 集成回归与 39 项报告 |
| `cmd/demoserver/` | `127.0.0.1:8800` 本地 Go 页面服务 |
| `issuer/main.go` | token、404、SSM 配对验证与私钥并发安全成功缓存 |
| `oidc/main.go` | discovery、JWKS、404 与独立公钥成功缓存；不接触私钥 |
| `protected/main.go` | 公开回调及 routeKey/rawPath/requestId/claims echo |
| `demo/main.go` | `go:embed` 页面、动态 `/demo/config.js` 和 404 |
| `scripts/01-setup-key.sh` | keygen 入口；`--check` 只检查不写入 |
| `scripts/build-go.sh` | 构建四个 `CGO_ENABLED=0 linux/arm64 bootstrap` |
| `scripts/02-deploy.sh` | 密钥检查、Go 构建、SAM A→discovery→B→C、Stage 刷新、写回环境 |
| `scripts/03-verify.sh` | Go 版 39 项 CLI 验收入口 |
| `scripts/04-web.sh` | Go 本地 8800 演示入口 |
| `scripts/99-teardown.sh` | 删除三 stack、当前 SSM 参数和当前/遗留日志组；旧 KMS 不动 |
| `scripts/local-domain/` | 本机证书、hosts 与 Go TLS 反向代理 |
| `local/` | Docker Compose 版本机虚拟域名环境 |

运行时产物由 `.gitignore` 排除：四个 `bootstrap`、`verify-report.txt`、`sandbox-body.json`、`demo/config.js`、本机证书/私钥、upstreams、代理二进制和日志、`sandbox.env`。线上 JWKS 和私钥不落盘到仓库。

## 使用

```bash
cp sandbox.env.example sandbox.env   # 填 PROFILE / REGION；默认 SSM_PREFIX 可直接使用

go test ./...
go vet ./...

bash scripts/01-setup-key.sh          # 仅首次创建；再次运行复用且不覆盖
bash scripts/01-setup-key.sh --check  # 部署前只读检查
bash scripts/02-deploy.sh             # Go 构建 + SAM 按 A → B → C 部署
bash scripts/03-verify.sh             # 39 项线上 CLI 回归

bash scripts/local-domain/05-local-domain.sh  # 本机虚拟域名，会请求一次 UAC
# 打开 https://sbox-c.sandbox.local/demo/index.html

# 或 Docker Compose 版：
# cd local && docker compose up -d --build
# powershell -NoProfile -ExecutionPolicy Bypass -File local/setup-host.ps1

bash scripts/04-web.sh                # 备选：Go 本地 127.0.0.1:8800 演示
bash scripts/local-domain/06-remove-local-domain.sh
bash scripts/99-teardown.sh           # 不删除旧 KMS，也不删除 S3 构件桶
```

命令行直接签 token：

```bash
go run ./cmd/minttoken --profile aws-3 --region ap-east-1 \
  --prefix /scp-admin-jwt-sandbox \
  --issuer https://caqqmyxk8e.execute-api.ap-east-1.amazonaws.com/oidc \
  --aud scp-admin --sub sandbox-user-sk --account sandbox_operator \
  --scope scp/payinadmin --lifetime 900
```

Windows Git Bash 调用 AWS CLI 读取以 `/` 开头的日志组时，需要 `MSYS2_ARG_CONV_EXCL='*'`；三个 Go 入口脚本已设置。Windows curl 访问私有 CA 域名时使用：

```bash
curl --ssl-no-revoke --cacert local/certs/ca.crt \
  https://sbox-c.sandbox.local/demo/index.html
```

## SAM 配置与部署边界

三个模板统一使用 `provided.al2023`、`arm64`、128 MB、30 秒、512 MB 临时存储、JSON 日志、X-Ray 和统一标签。`samconfig.toml` 提供 `issuer`、`protected`、`demo` 三个 config-env；`02-deploy.sh` 显式传入 `CAPABILITY_IAM`、非交互、空 changeset 成功、构件桶及动态参数。

issuer stack 包含 issuer 与 oidc 两个函数：issuer 只获得私钥和 JWKS 两个精确参数 ARN 的 `ssm:GetParameter`；oidc 只获得 JWKS 精确 ARN 的读取权限。两个精确 OIDC Route 将 discovery/JWKS 指向 oidc，token 与其他路径仍指向 issuer。模板没有 SigningKey、JWKS generator、Custom Resource、`KMS_KEY_ID` 或 `JWKS_B64`。SSM 参数和 S3 构件桶均在 stack 外，SAM 不负责其生命周期。

只修改 `CorsConfiguration` 不一定产生新 API deployment，因此脚本保留“关 auto-deploy → `create-deployment` → 开 auto-deploy”的显式刷新。issuer 也保留 `ANY /{proxy+}`，避免只有 `$default` 路由时无法创建 deployment。

## 本次迁移验收（2026-12-10）

- `go test ./...` 与 `go vet ./...` 通过；测试覆盖 RSA/JWKS、稳定 `kid`、签名与篡改拒绝、SSM 创建/复用/半存在/不匹配、缓存命中与失败重试、四个 Lambda handler。
- 四个 `bootstrap` 均经 `file` 确认为静态链接的 Linux ARM64 ELF；所有 Bash 脚本通过 `bash -n`；三个 SAM 模板通过 SAM validate 和 cfn-lint（忽略既有冗余 DependsOn W3005），Guard Rules Registry 的 29 个 KMS/Lambda/IAM 规则均无失败。
- 一次性 01 实际创建两个 SSM 参数，随后 `--check` 返回相同 `kid`；未输出私钥。
- SAM 实际完成 A/B/C 更新，旧 JWKS generator 与 Custom Resource 删除，旧 SigningKey 为 `DELETE_SKIPPED`（Retain）。三个 API ID 保持不变。
- 后续 OIDC 拆分已实际部署：A 新增 `scp-sandbox-oidc-function`、独立角色/日志组、两个精确 Route 和 Integration；线上 IntegrationUri 指向该函数，环境变量只有 `SSM_JWKS_PARAMETER`，角色只有 JWKS 参数的 `ssm:GetParameter`。重复执行 02 三个 stack 均为空 changeset，密钥与 `kid` 未变。
- 重复执行 02 时三个 stack 均为 `No changes to deploy`，脚本成功继续 Stage 刷新，SSM 密钥未重建。
- Go 版 `scripts/03-verify.sh` 最终 **39/39 PASS**：无 token 401、有效 token 200、错误 scope 403、别名路径、公开预检、过期/错误 aud/错误 iss/篡改 401、公开回调 200、discovery/JWKS、SSM 公钥与 token `kid` 和真实签名匹配、跨域响应 ACAO、A 的 CORS、C 的页面/config.js 和无签发代理。
- 浏览器实际回归通过：`scp/payinadmin` 返回 200 且 claims 正确；无 token 返回 401 `Unauthorized`；`scp/kycadmin` 返回 403 `Forbidden`；公开 `admin-notify-test` 返回 200 `{"code":0,"message":"success"}`。iframe 实际 `location.hash` 为空，页面显示 fragment 已清除。
- 90 秒 token 于 10:33:39 签发，子前端未点击“立即续签”，10:34:30 主页面记录 `续签完成 scope=scp/payinadmin expiresIn=90s`，子前端收到 postMessage 新 token，随后受保护调用再次返回 200。当前控制台仅包含上述预期 401/403 资源错误，无其他错误；200/401/403/公开回调截图保存在本机 `Documents/Claude/screenshots/lambda-jwt/`。

历史平台结论仍适用：别名前缀需要显式公开 OPTIONS；网关自动预检返回 200；HTTP API 不能用 Lambda 响应头覆盖 authorizer 直返的 401/403；iframe 同路径重新注入需先置 `about:blank`，postMessage 续签不受影响。
