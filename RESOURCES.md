# 沙箱资源与所属服务说明

本沙箱复现“签发在域名 A、鉴权在域名 B、页面在域名 C”的三域名形态。以下区分三个 `template.yaml` 管理的资源、部署前脚本准备的模板外资源，以及迁移后的 Retain 遗留资源。

## 一、总览

| 资源 | 所属服务 | 定义位置 | 模板内 | 作用 |
|---|---|---|---|---|
| RSA 私钥 SecureString | **SSM Parameter Store** | `cmd/keygen` / `scripts/01-setup-key.sh` | 否 | 保存 PKCS#8 PEM，issuer 解密读取并本地 RS256 签名 |
| 单元素 JWKS String | **SSM Parameter Store** | `cmd/keygen` / `scripts/01-setup-key.sh` | 否 | 保存与私钥配对的 RSA 公钥文档 |
| 构件桶 `scp-jwt-sandbox-artifacts-<account>` | **Amazon S3** | `scripts/02-deploy.sh` | 否 | SAM 上传 Lambda 包与转换后的模板 |
| 4 个 Go Lambda | **AWS Lambda** | 三个 template 的 `AWS::Serverless::Function` | 是 | issuer 签发、oidc discovery/JWKS、protected claims echo、demo 页面 |
| 1 个 `Version` + 3 个 `Alias` | **AWS Lambda** | `protected/template.yaml` | 是 | live/prev/next 多别名发布形态 |
| 9 个 `Lambda::Permission` | **AWS Lambda** | 三个 template | 是 | 授权 API Gateway 调用函数或别名 |
| 3 个 HTTP API + CORS | **API Gateway v2** | 三个 template | 是 | A/B/C HTTPS 入口 |
| 17 条 Route | **API Gateway v2** | 三个 template | 是 | JWT 路由、OIDC 路由、公开 OPTIONS、公开回调和页面路由 |
| 8 个 Integration | **API Gateway v2** | 三个 template | 是 | AWS_PROXY 到 Lambda/别名 |
| 1 个 JwtAuthorizer | **API Gateway v2** | `protected/template.yaml` | 是 | issuer/audience/scope 网关校验 |
| 3 个 `$default` Stage | **API Gateway v2** | SAM 隐式创建 | 隐式 | API 部署阶段 |
| 4 个 Lambda 执行角色 | **AWS IAM** | SAM 隐式 + issuer 内联策略 | 隐式 | issuer 读取私钥与 JWKS；oidc 仅读取 JWKS |
| 4 个当前 Retain 日志组 | **CloudWatch Logs** | 三个 template | 是 | 四个业务 Lambda，保留 14 天 |
| 3 个 CloudFormation stack | **CloudFormation / SAM** | `scripts/02-deploy.sh` | 编排层 | 分别管理 A/B/C |
| 自签 CA + SAN 证书、hosts、Go 反代 | 非 AWS | `scripts/local-domain/` 或 `local/` | 否 | 本机三域名 HTTPS 演示 |

## 二、SSM Parameter Store

当前参数：

| 参数名 | 类型 | 内容 | 当前 Key ID |
|---|---|---|---|
| `/scp-admin-jwt-sandbox/private-key` | SecureString | RSA 2048 PKCS#8 私钥 PEM | 不输出私钥 |
| `/scp-admin-jwt-sandbox/jwks` | String | 单元素 RS256 JWKS | `i3AxCjN2BgCn99hPDe7ARiphMFO0ccV_mfRkzn92mUk` |

- 两个参数由一次性 Go 工具在部署前创建，**不属于任何 stack**。
- 两个均不存在才创建；均存在且匹配则复用；半存在、解析失败或不匹配直接失败。
- 所有 PutParameter 都禁止 Overwrite，没有自动轮换、定时轮换或部署时重建。
- SecureString 使用默认 `aws/ssm` 加密；issuer 私钥读取设置 `WithDecryption=true`。
- issuer 只在配对验证成功后缓存私钥、JWKS 和 `kid`，失败不缓存。
- oidc 只读取 JWKS 参数，验证公钥文档后写入独立缓存；discovery 不访问 SSM，oidc 没有私钥参数环境变量或权限。
- teardown 只删除仍存在的当前前缀参数；参数已不存在时明确跳过。stack 和日志组也按存在性处理，可重复执行。

## 三、AWS Lambda

当前只有四个业务函数，全部为 `provided.al2023`、`linux/arm64`、`bootstrap`：

1. `scp-sandbox-issuer-function`：SSM 加载与配对验证、成功缓存、RS256 本地签名，只提供 token 与 404。
2. `scp-sandbox-oidc-function`：独立提供 discovery/JWKS，只读取并缓存公钥 JWKS，不接触私钥。
3. `scp-sandbox-payinadmin-function`：公开回调及 claims echo，不读取密钥、不做本地验签。
4. `scp-sandbox-payinadmin-demo-function`：`go:embed` 两个 HTML 和动态 config.js。

B 另有一个 Version 和 live/prev/next 三个 Alias。旧 `scp-jwt-issuer-sandbox-jwks-generator` 已随模板移除，不再是当前 Lambda 资源。

`scripts/build-go.sh` 使用 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build` 生成四个静态 bootstrap；这些二进制是本地构建产物，不入库。

## 四、API Gateway v2

- A：`scp-sandbox-issuer-httpapi`，4 条 Route、2 个 Integration；两个精确 OIDC Route 到 oidc，`$default` 与代理 Route 到 issuer。
- B：`scp-sandbox-payinadmin-httpapi`，11 条 Route（4 别名、1 `$default`、5 公开 OPTIONS、1 公开回调）、5 个 Integration、1 个 JWT Authorizer。
- C：`scp-sandbox-payinadmin-demo-httpapi`，2 条 Route、1 个 Integration，无签发代理。

B 的 Authorizer 通过 A 的 OIDC discovery 获取 `jwks_uri`，下载 JWKS 后按 `kid` 验签。B Lambda 不直接接收公钥，只接收 `requestContext.authorizer.jwt.claims`。

`02-deploy.sh` 末尾的 Stage 刷新是部署动作，不新增模板资源。它用于解决只改 CORS 配置不自动生成新 deployment 的平台行为。

## 五、IAM 与日志

SAM 为四个函数各创建一个执行角色。issuer 内联权限仅限：

```text
ssm:GetParameter on arn:aws:ssm:ap-east-1:255491288557:parameter/scp-admin-jwt-sandbox/private-key
ssm:GetParameter on arn:aws:ssm:ap-east-1:255491288557:parameter/scp-admin-jwt-sandbox/jwks
```

oidc 内联权限仅限 `ssm:GetParameter` 读取上述 `jwks` 参数，没有 `private-key` 参数环境变量或权限。

没有 `kms:Sign`、`kms:GetPublicKey`、PutParameter 或通配 SSM 资源权限。`Lambda::Permission` 是函数资源策略，与执行角色是不同机制。

当前模板日志组：

- `/aws/lambda/scp-sandbox-issuer-function`
- `/aws/lambda/scp-sandbox-oidc-function`
- `/aws/lambda/scp-sandbox-payinadmin-function`
- `/aws/lambda/scp-sandbox-payinadmin-demo-function`

均为 Retain、14 天。旧 `/aws/lambda/scp-jwt-issuer-sandbox-jwks-generator` 是迁移遗留日志组，teardown 会在存在时删除。

## 六、旧 KMS Retain 遗留

旧应用 SigningKey `263d3de0-e2f7-40b5-a835-a00d95b2fdc1` 在当前 issuer 更新中从模板删除，CloudFormation 事件为 `DELETE_SKIPPED`，因此成为栈外遗留资源。

它不是当前签发链路的一部分，当前 `sandbox.env` 不再把 `KEY_ID` 写为部署状态。`scripts/99-teardown.sh` 默认只记录该边界，**不会调度删除旧 KMS**。任何删除都需要单独授权。

## 七、S3 与本机资源

S3 构件桶由 02 幂等准备，不属于 stack，teardown 不清空或删除。SAM 自动上传代码包和转换后模板，不生成 `*.packaged.yaml`。

本机虚拟域名资源：

| 资源 | 技术 | 位置 | 作用 |
|---|---|---|---|
| 自签根 CA + SAN 证书 | openssl | `local/certs/` 或 `scripts/local-domain/` | 信任 `sbox-a/b/c.sandbox.local` |
| hosts 三行 | PowerShell 提权 | 系统 hosts | 指向 `127.0.0.1` |
| TLS 反向代理 | Go / Docker Compose | `local/` 或 `scripts/local-domain/proxy.go` | 按 Host 透传线上 A/B/C |

本机代理不伪造 CORS、200、401 或 403；这些响应都来自线上 API Gateway 和 Lambda。

## 八、归属图

```text
                         AWS 账号 255491288557
                 CloudFormation / SAM：3 个 stack
          ┌───────────────────┬──────────────┬──────────────┐
          │ A issuer stack    │ B protected  │ C demo       │
          │ HTTP API          │ HTTP API     │ HTTP API     │
          │ issuer Go Lambda  │ JWT Authorizer│ Go Lambda   │
          │ oidc Go Lambda    │ Go Lambda    │              │
          └────────┬──────────┴──────────────┴──────────────┘
                   │ 首次读取，成功后分别缓存私钥配对或公钥
       ┌───────────▼────────────┐       ┌─────────────────────┐
       │ SSM private-key        │       │ S3 构件桶（模板外） │
       │ SecureString → issuer  │       └─────────────────────┘
       │ SSM jwks String        │
       │ → issuer + oidc        │
       └────────────────────────┘
       两个 SSM 参数均由 01 一次性创建，不在 stack 内

       栈外 Retain 遗留：旧 KMS SigningKey（当前链路不使用，默认不删除）
       本机非 AWS：CA/证书 + hosts + Go/Docker TLS 反代
```

**一句话**：当前模板只声明四个 Go Lambda 及其 API、权限和日志；SSM 密钥对与 S3 构件桶由脚本在模板外准备，旧 KMS 仅是默认保留的迁移遗留。
