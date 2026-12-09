# SCP admin JWT 鉴权沙箱（aws-3 / ap-east-1）

按 `../SCP-admin网关JWT鉴权实施方案.md` 搭建的可运行测试场景，验证方案 §2（签发方）、§4（网关鉴权）、§5（前端无感传递）、§7.3（验证用例）。**纯临时工程，不使用 payin 业务代码。**

## 形态：四个 Lambda（3 业务 + 1 部署辅助）· 三个 stack · 三个域名

与正式环境一致——签发在域名 A、鉴权在域名 B、静态网页在域名 C，浏览器从 C **跨域直连** A 和 B。

```
域名 A  scp-jwt-issuer-sandbox    issuer/template.yaml + issuer/index.py + issuer/jwks_generator.py
        POST /token、GET /oidc/*            ← 浏览器从 C 跨域签发；部署辅助 Lambda 生成 JWKS
域名 B  scp-jwt-sandbox           protected/template.yaml + protected/index.py
        HttpApi + JwtAuthorizer + 5 条鉴权路由 + 公开 OPTIONS + admin-notify-test
域名 C  scp-jwt-demo-sandbox      demo/template.yaml + demo/*
        只托管 index.html / app.html / config.js，无任何代理路由
```

```
浏览器 https://sbox-c.sandbox.local/demo/index.html   （域名 C，模拟 admin-web）
   │ ① POST https://sbox-a.sandbox.local/token         跨域直连 A 签发
   │ ④ iframe fragment 注入 / postMessage 续签
   ▼
/demo/app.html（模拟 payin 子前端 gui-vue）
   │ ⑤ Authorization: Bearer <jwt>
   └─ POST https://sbox-b.sandbox.local/api/payinadmin/v1/...   跨域直连 B
        ├─ 正确 scope      → 200 + claims
        ├─ 无 token        → 401（网关返回，页面直接显示）
        └─ scope 不匹配    → 403（网关返回，页面直接显示）
```

## 为什么需要本机虚拟域名（重要）

两个实测到的平台行为叠加，决定了演示入口必须用一个"真实的自定义域名"：

1. **只改 `CorsConfiguration` 不会触发新的 API deployment**（2026-12-09 用 `MaxAge` 探针证实：改成 601 后预检仍返回 600，`get-deployments` 里 stage 绑定的还是几天前的 deployment）。所以给已有 API 新增 Origin 后，`get-api` 明明显示新配置，运行时却完全按旧快照应答。`scripts/02-deploy.sh` 末尾的 `refresh_stage()` 会对 A/B/C 各做一次"关 auto-deploy → `create-deployment` → 开 auto-deploy"，强制刷新。
2. 2026-12-08 曾据此误判为"execute-api 域名作为 Origin 拿不到 CORS 头"——当时后加的 Origin 全都没生效，只有初始创建时就在列表里的域名正常，现象与"deployment 未刷新"完全一致。

因此沙箱不依赖 execute-api 域名之间的跨域行为，直接用**本机虚拟域名**复现正式环境的三域名形态：

| 本机设置 | 作用 |
|---|---|
| `scripts/local-domain/proxy.go` → `scp-sandbox-local-proxy.exe` | 监听 `127.0.0.1:443`，按 Host 把请求原样转发到线上 A/B/C（只改 Host 头） |
| 自签根 CA + SAN 证书（`sbox-a/b/c.sandbox.local`） | 浏览器 HTTPS 绿锁；CA 装进**当前用户**受信任根，不需要管理员 |
| hosts 三行 `127.0.0.1 sbox-*.sandbox.local` | 需要一次 UAC 提权，脚本自动处理 |

转发只是传输层透传：**CORS 判定、预检应答、401/403 全部由线上 API Gateway 真实返回**，不是本机伪造。三个业务 Lambda 始终在线上运行，JWKS 生成 Lambda 仅在 CloudFormation 部署时调用。

## 已部署资源（2026-12-09）

| 项 | 值 |
|---|---|
| 账号 / 区域 | 255491288557（profile `aws-3`）/ ap-east-1 |
| A 签发 stack / API | `scp-jwt-issuer-sandbox` / https://caqqmyxk8e.execute-api.ap-east-1.amazonaws.com |
| B 鉴权 stack / API | `scp-jwt-sandbox` / https://s33hoethvk.execute-api.ap-east-1.amazonaws.com |
| C 演示 stack / API | `scp-jwt-demo-sandbox` / https://4svtd76e95.execute-api.ap-east-1.amazonaws.com |
| 浏览器入口 | **https://sbox-c.sandbox.local/demo/index.html**（需先跑 `scripts/local-domain/05-local-domain.sh`） |
| 页面使用的 A/B | `https://sbox-a.sandbox.local` / `https://sbox-b.sandbox.local`（由 `PUBLIC_*` 参数写入 `config.js`） |
| Issuer / Audience / scope | `https://caqqmyxk8e.../oidc` / `scp-admin` / `scp/payinadmin` |
| KMS 密钥 | issuer 模板资源 `SigningKey`，KeyId `263d3de0-e2f7-40b5-a835-a00d95b2fdc1`，RSA_2048 SIGN_VERIFY；无外部 alias 依赖 |
| Lambda（4 个） | `scp-sandbox-issuer-function`、`scp-jwt-issuer-sandbox-jwks-generator`、`scp-sandbox-payinadmin-function`、`scp-sandbox-payinadmin-demo-function` |

> 2026-12-09 已删除三个 stack 和四个 Retain 日志组，并将旧 KMS 排入 7 天删除等待期，再从空 stack 按模板完整重建。当前 A/B/C API 与新 KMS 均以本表和 `sandbox.env` 为准；S3 构件桶不属于 stack，继续复用。

CORS allowlist（A、B 一致）：`http://127.0.0.1:8800`、`https://admin.slots-patch.com`、`https://www.luckycasinocenter.com`、`https://sbox-c.sandbox.local`（由参数 `DemoOrigin` 注入）。**生产不要用 `*`，用精确自定义域名。**

## 模板内 KMS × JWKS Custom Resource：签发 / 验签如何配合

issuer 模板直接创建 `RSA_2048 / SIGN_VERIFY` KMS 密钥，不再要求预先传入 `KmsKeyId` 或 `JwksB64`。`JwksDocument` Custom Resource 调用部署辅助 Lambda，从同一把密钥导出公钥并生成 JWKS。

| 模板资源 → 环境变量 | 本质 | 用途 | 代码位置 | 端点 |
|---|---|---|---|---|
| `SigningKey` → `KMS_KEY_ID` | 模板创建的 KMS RSA_2048 **私钥引用**（非密钥本体） | **签发 token 时签名**，同时写进 JWT 头 `kid` | `issuer/index.py` 的 `kms.sign(KeyId=...)` | `POST /token` |
| `JwksDocument.JwksB64` → `JWKS_B64` | Custom Resource 生成的 base64 **JWKS 公钥文档**（含 n/e/kid） | **对外发布公钥供验签** | `issuer/jwks_generator.py`；`issuer/index.py` 原样返回 | `GET /oidc/jwks.json` |

配合流程：

```
部署       CloudFormation 创建 SigningKey（私钥留 KMS）
           → 调用 JwksGeneratorFunction
           → kms:GetPublicKey → 解析 DER n/e → JWKS_B64（kid=KEY_ID）
           → 将 KEY_ID 与 JWKS_B64 注入 issuer；KEY_ID 同时写入 stack Output
① 签发     C → A   POST /token
           A → KMS  kms.sign(KeyId=KMS_KEY_ID)（私钥不出 KMS）
           A → C   JWT（header.kid = KEY_ID）
② 验签     B Authorizer → A  GET /oidc/jwks.json（先拉 discovery 拿 jwks_uri）
           A → B   JWKS 公钥（kid=KEY_ID）
           C → B   POST 带 Bearer JWT → 按 kid 匹配公钥验签 + 校验 iss/aud/scope → 200/401/403
```

四个要点：

1. **天然同源**：`KMS_KEY_ID` 和 `JWKS_B64` 都由同一个 `SigningKey` 资源派生，不存在两个部署参数被错误配对的风险。
2. **`kid` 是粘合剂**：`SigningKey` 的 Key ID 既当签名 `KeyId` 又当 JWT 头 `kid`，JWKS 文档里的 `kid` 也是它，验签方靠 `kid` 把签名与公钥对上号。
3. **安全边界不同**：issuer 只有 `kms:Sign`，生成器只有 `kms:GetPublicKey`；`JWKS_B64` 是公开公钥，可经 `/oidc/jwks.json` 暴露。
4. **保留策略**：密钥和四个日志组都设置 `DeletionPolicy/UpdateReplacePolicy: Retain`，删 stack 不会自动删除；`scripts/99-teardown.sh` 会显式删除四个保留日志组，并使用 stack Output 写入 `sandbox.env` 的 `KEY_ID`，将密钥显式排入 7 天删除等待期。

## 文件

| 文件 | 作用 |
|---|---|
| `issuer/template.yaml` | 域名 A：创建 KMS 密钥、JWKS Custom Resource、issuer Lambda 与 HTTP API |
| `issuer/index.py` | KMS Sign 签 RS256 JWT（§2.1 claims）+ OIDC discovery/JWKS |
| `issuer/jwks_generator.py` | CloudFormation 部署时调用 `GetPublicKey`，纯标准库解析 DER 并返回 JWKS_B64 |
| `protected/template.yaml`、`protected/index.py` | 域名 B：§4 全部网关配置 + payinadmin 复刻 echo（回显 routeKey/rawPath/claims） |
| `demo/template.yaml` | 域名 C 的独立 stack：HttpApi + DemoFunction，仅 `GET /demo`、`GET /demo/{proxy+}` |
| `samconfig.toml` | SAM CLI 三 stack 部署配置（`sam deploy --config-env issuer/protected/demo`） |
| `demo/demo_handler.py` | 返回 index/app.html，按 env 动态生成 `config.js`（`tokenEndpoint`→A，`apiUrl`→B） |
| `demo/index.html` | 主页面模拟：签发 token、fragment 注入 iframe、postMessage 续签 |
| `demo/app.html` | 子前端模拟：收 token 清地址栏、带 token 调接口、剩余 <45s 自动续签 |
| `scripts/02-deploy.sh` | 使用 `sam deploy` 按 A → 等 discovery → B → C 部署，自动打包上传代码，Key ID 与地址写入 `sandbox.env` |
| `scripts/03-verify.sh` | §7.3 a–g + 伪造/混淆 + JWKS/KMS 配对 + **跨域 200/401/403 响应头断言 + A 的 CORS + C 的页面/config.js** |
| `scripts/04-web.sh` | 本地 `http://127.0.0.1:8800` 演示（不依赖虚拟域名） |
| `scripts/mint_token.py` | 命令行签 token（伪造/过期等负向用例） |
| `scripts/99-teardown.sh` | 按 C → B → A 删 stack，显式删除四个保留日志组，KMS 排入 7 天删除等待期 |
| `scripts/local-domain/05-local-domain.sh` | 一键配置本机虚拟域名（证书、CA 信任、hosts、启动代理） |
| `scripts/local-domain/06-remove-local-domain.sh` | 撤掉 hosts、CA、代理进程 |
| `scripts/local-domain/proxy.go` | 本机 TLS 反向代理源码（Go 标准库，无第三方依赖） |
| `scripts/local-domain/update-hosts.ps1` | hosts 标记段写入（提权执行） |
| `local/` | Docker Compose 版本机虚拟域名：证书生成 + 反代容器化，hosts/CA 仍由 PowerShell 脚本处理 |

运行时产物（可删、可重新生成）：`scripts/local-domain/ca.*`、`site.*`、`san.ext`、`upstreams.json`、`scp-sandbox-local-proxy.exe`、`proxy.log`、`demo/config.js`（本地演示用，线上由 handler 动态返回）、`sandbox-body.json`（verify 临时文件，自动清理）。SAM 部署不再生成 `*.packaged.yaml`；JWKS 也不落盘，由 Custom Resource 在部署时生成。

## 使用

```bash
# 克隆后先准备本地配置（不入库）：cp sandbox.env.example sandbox.env 并填入 PROFILE / REGION
cd lambda-jwt                         # 仓库根目录（含 issuer/ protected/ demo/ scripts/）
bash scripts/02-deploy.sh                     # 模板创建 KMS/JWKS，再按 A → B → C 部署
bash scripts/03-verify.sh                     # CLI 全量用例（含跨域响应头断言）

bash scripts/local-domain/05-local-domain.sh  # 本机虚拟域名（会弹一次 UAC，请允许）
# 浏览器打开 https://sbox-c.sandbox.local/demo/index.html

# 或者使用 Docker Compose 版：
# cd local && docker compose up -d --build
# powershell -NoProfile -ExecutionPolicy Bypass -File local/setup-host.ps1

bash scripts/04-web.sh                        # 备选：纯本地 8800 演示
bash scripts/local-domain/06-remove-local-domain.sh   # 撤掉本机虚拟域名
bash scripts/99-teardown.sh                   # 清理线上（KMS 7 天后才真正删除）
```

网页操作：点「签发 token 并打开子前端」→ iframe 里「调用受保护接口」看 **200** 和 claims；「不带 token 调用」看 **401**；scope 选 `scp/kycadmin` 重新打开看 **403**；「立即续签」走 postMessage 跨域直连 A；有效期填 90 可观察自动续签。

直接打开 `https://4svtd76e95.execute-api.ap-east-1.amazonaws.com/demo/index.html` 也能看到页面，但 `config.js` 指向的是虚拟域名，没跑 `05-local-domain.sh` 的机器解析不了——**请走虚拟域名入口**。

Docker Compose 版的启动与访问路径详见 `local/README.md`，主要入口：

| 用途 | URL |
|---|---|
| 主演示入口 | https://sbox-c.sandbox.local/demo/index.html |
| 子前端模拟页 | https://sbox-c.sandbox.local/demo/app.html |
| A 签发方 discovery | https://sbox-a.sandbox.local/oidc/.well-known/openid-configuration |
| B 免鉴权回调 | https://sbox-b.sandbox.local/api/payinadmin/v1/admin-notify-test |

命令行验证虚拟域名时，Windows 版 curl 需要 `curl --ssl-no-revoke --cacert scripts/local-domain/ca.crt`（Schannel 对私有 CA 默认检查吊销；浏览器无此问题）。

## SAM 配置说明

三个 `template.yaml` 已通过 `Globals` 统一了运行时与可观测性配置：

- **运行时**：Python 3.12 + `arm64` 架构，128 MB 内存，30 s 超时，512 MB 临时存储。
- **日志**：Lambda 显式 `LogGroup` 保留 14 天，`LoggingConfig.LogFormat: JSON` 输出结构化日志。
- **追踪**：`Tracing: Active` 启用 AWS X-Ray（SAM 自动附加所需 IAM 权限）。
- **标签**：所有 Lambda / HTTP API 统一打上 `Project`、`Environment`、`ManagedBy` 标签。
- **指标**：HTTP API 开启 `DetailedMetricsEnabled`。

根目录的 `samconfig.toml` 定义三个部署环境；`scripts/02-deploy.sh` 依次执行：

```bash
sam deploy --config-env issuer      # A：签发方
sam deploy --config-env protected   # B：鉴权方
sam deploy --config-env demo        # C：演示页
```

脚本显式传入 `CAPABILITY_IAM`、非交互与空 changeset 处理、构件桶和动态参数：B 的 `JwtIssuer` 来自 A 的 stack Output，C 的 A/B 地址来自 `PUBLIC_*` 配置。SAM 自动完成 Lambda 打包与 S3 上传，不再执行 `aws cloudformation package/deploy`，也不生成 `*.packaged.yaml`。

脚本默认调用 PATH 中的 `sam`；没有本机安装时，可用 `SAM_CLI` 环境变量注入容器化 SAM CLI 命令。本次使用 SAM CLI 1.174.1 容器完成部署。Stage 显式刷新仍由 AWS CLI 执行，原因见前述 CORS deployment 快照问题。

## 实测结论

### 2026-12-08（两 stack 同源形态）

- CLI 28/28 PASS：无 token 401、错误 scope 403、错误 aud/iss 401、篡改 401、过期 401、别名路径无法绕过、claims 原样传递、免鉴权回调 200。
- 别名前缀的 CORS 预检必须补 `OPTIONS /live|next|prev|latest/{proxy+}` 四条公开路由，否则命中 `ANY /<alias>/{proxy+}` 被拦成 401（§4.3 已回写）。
- 网关自动应答的预检状态码是 200，不是文档示例假设的 204。
- iframe 同路径只改 hash 不会重载，重新签发注入须先置 `about:blank`；postMessage 续签不受影响。

### 2026-12-09（三 stack 跨域形态）

- **`CorsConfiguration` 变更不触发新 deployment**（见上节），这是本次最重要的发现，正式环境给 16 个 admin API 配 CORS 时必须带强制部署步骤。
- API 只有 `$default` 一条路由时 `create-deployment` 报 `no valid routes`，所以 issuer 模板额外保留了 `ANY /{proxy+}` 显式路由；`$default` 路由本身不能直接改 `RouteKey`。
- 路由 `UPDATE_FAILED` 回滚可能把 integration/route 删空而 stack 仍记录 `CREATE_COMPLETE`（A、B 各遇到一次），此时普通 deploy 不会重建。本次用临时模板移除失效的 Route/Integration/Authorizer stack 记录，再立即按正式模板重建，保留了 API ID、Lambda、日志和 KMS；临时模板未留在仓库。
- HTTP API 不支持 Gateway Responses 自定义错误响应头，无法给 authorizer 的 401/403 补头；Lambda 自行返回 CORS 头覆盖不了网关直返的错误，不能作为主方案。Origin 匹配成功时，网关直接返回的 401/403 也会带 CORS 头。
- 操作教训：排查 CORS 时用 `aws apigatewayv2 update-api` 手工改配置会让 stack 与实际 API drift。**生产环境所有配置变更走模板**；`update-stage`/`create-deployment` 只是部署动作，安全。
- 部署顺序：B 的 Authorizer 创建时网关会拉 A 的 discovery，因此 A 必须先部署且 discovery 可访问；C 依赖 A/B 的地址，`scripts/02-deploy.sh` 已按 A → B → C 编排。
- 同名函数约束：`scp-sandbox-payinadmin-demo-function` 从 B stack 移到 C stack，必须先完成 B 的更新（删除该函数）再部署 C，`scripts/02-deploy.sh` 串行执行天然满足。

**最终验收（2026-12-09，SAM CLI + 模板内 KMS + JWKS Custom Resource + 三 stack + 本机虚拟域名）**

- 部署脚本已从 `aws cloudformation package/deploy` 切换为 `sam deploy`；SAM CLI 1.174.1 容器完成 A/B/C 更新，API 和 KMS ID 均保持不变，重复执行时三个空 changeset 均正常成功。最终命令行 **39/39 PASS**，浏览器签发及跨域调用返回 **HTTP 200**，控制台无错误。
- 三个模板 `cfn-lint` 无错误（保留并忽略既有冗余 `DependsOn` 的 W3005 警告）；AWS Guard Rules Registry 的 KMS/Lambda/IAM 规则均为 `PASS`、0 违规。RSA 非对称密钥不支持自动轮换，仅对 `CMK_BACKING_KEY_ROTATION_ENABLED` 作了带原因的标准 Guard 抑制。
- A 的既有日志组及 B、C 的既有日志组均通过 CloudFormation `IMPORT` 无损纳管；随后完成全量删除与干净重建：三个 stack、四个 Retain 日志组全部删除，旧 KMS 排入 7 天删除等待期，再从空 stack 按模板创建 A/B/C 和新 KMS，A/B/C 显式阶段刷新成功。新四个日志组实际保留期均为 14 天。
- 干净重建后 `scripts/03-verify.sh` **39/39 PASS**：§7.3 全部用例 + 新 KMS/JWKS 的 `kid/alg/kty/use` 配对 + 跨域 200/401/403 实际响应头断言 + A 的预检/签发 CORS + C 的三个页面与 `config.js` 指向 + C 无 `/demo/mint` 代理路由。
- 浏览器（Qoder 内置 Chromium，信任本机 CA）打开 `https://sbox-c.sandbox.local/demo/index.html` 实测：
  | 操作 | 页面直接显示 |
  |---|---|
  | 签发 token 并打开子前端 | `token 就绪：account=sandbox_operator scope=scp/payinadmin`，地址栏 fragment 已清除 |
  | 调用受保护接口（带 token） | **HTTP 200**，回显 routeKey/rawPath/完整 claims |
  | 不带 token 调用 | **HTTP 401** `{"message":"Unauthorized"}`（不是 `Failed to fetch`） |
  | scope 改 `scp/kycadmin` 后调用 | **HTTP 403** `{"message":"Forbidden"}` |
  | 免鉴权回调 admin-notify-test | **HTTP 200** `{"code":0,"message":"success"}` |
  | 60 秒 Token 自动续签 | 主页面显示续签完成，子前端收到 postMessage 新 token，剩余秒数回升；浏览器控制台无错误 |
- 旧的二合一 `template.yaml`（protected+demo 同 API）已退役删除，三个目录各自的 `template.yaml` 是唯一来源。
