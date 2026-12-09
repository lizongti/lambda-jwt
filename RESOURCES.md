# 沙箱资源与所属服务说明

本沙箱按 `SCP-admin网关JWT鉴权实施方案` 搭建，复现"签发在域名 A、鉴权在域名 B、页面在域名 C"的三域名形态。下面把项目涉及的**所有资源**按"所属服务"归类，并标注它是在三个 `template.yaml` 里声明（CloudFormation 管理），还是在模板之外由脚本准备。

## 一、总览：资源 → 服务 → 来源

| 资源 | 所属服务 | 定义位置 | 是否在 template | 作用 |
|---|---|---|---|---|
| RSA_2048 签名密钥 + `alias/scp-admin-jwt-sandbox` | **AWS KMS** | `scripts/01-setup-key.sh`（CLI 创建） | 否（模板用参数 `KmsKeyId` 引用） | 签发 RS256 JWT 的私钥（私钥不出 KMS） |
| 构件桶 `scp-jwt-sandbox-artifacts-<account>` | **Amazon S3** | `scripts/02-deploy.sh`（CLI 创建） | 否 | `cloudformation package` 上传 Lambda 代码包 |
| 3 个 Lambda 函数（issuer / payinadmin / demo） | **AWS Lambda** | 三个 template 的 `AWS::Serverless::Function` | 是 | 业务逻辑：签发、回显 claims、托管页面 |
| 1 个 `Version` + 3 个 `Alias`（live/prev/next） | **AWS Lambda** | `protected/template.yaml` | 是 | 复刻 payinadmin 的多别名发布形态 |
| 8 个 `Lambda::Permission` | **AWS Lambda** | 三个 template | 是 | 授权 API Gateway 调用对应函数/别名 |
| 3 个 HTTP API + CORS | **Amazon API Gateway (v2)** | 三个 template 的 `AWS::Serverless::HttpApi` | 是 | 对外 HTTPS 入口（A/B/C 三个域名） |
| 15 条 `Route` | **Amazon API Gateway (v2)** | 三个 template | 是 | 路由与鉴权绑定（JWT / 公开 OPTIONS / 公开回调） |
| 7 个 `Integration` | **Amazon API Gateway (v2)** | 三个 template | 是 | 把路由转发到 Lambda（AWS_PROXY） |
| 1 个 `JwtAuthorizer` | **Amazon API Gateway (v2)** | `protected/template.yaml` | 是 | 网关侧 JWT 校验（issuer/audience/scope） |
| 3 个 `$default` Stage（auto-deploy） | **Amazon API Gateway (v2)** | SAM 隐式创建 | 隐式 | API 的部署阶段 |
| 3 个 Lambda 执行角色（含 issuer 的 `kms:Sign`） | **AWS IAM** | SAM 隐式创建 + issuer 内联策略 | 隐式 | 函数运行身份与最小权限 |
| 3 个 CloudFormation stack | **AWS CloudFormation** | 由 `02-deploy.sh` 部署三个模板产生 | —（编排层） | 以栈为单位编排/治理上述模板内资源 |
| 自签根 CA + SAN 证书 | 非 AWS（本机 openssl） | `scripts/local-domain/05-local-domain.sh` | 否 | 本机虚拟域名的 HTTPS 绿锁 |
| `hosts` 三条 `127.0.0.1 sbox-*.sandbox.local` | 非 AWS（本机） | `update-hosts.ps1`（提权写入） | 否 | 把虚拟域名解析到本机反代 |
| TLS 反向代理进程 | 非 AWS（本机 Go） | `scripts/local-domain/proxy.go` | 否 | 按 Host 透传到线上 A/B/C |

## 二、按服务详解

### 1. AWS KMS（密钥管理服务）
- **是什么**：托管密钥，私钥永远不出 KMS，只能调 `Sign`/`GetPublicKey` 等 API 使用。
- **本项目资源**：1 个 `RSA_2048 / SIGN_VERIFY` 密钥 + 别名 `alias/scp-admin-jwt-sandbox`。
- **来源**：**不在 template**，由 `scripts/01-setup-key.sh` 用 `aws kms create-key` + `create-alias` 一次性创建，KeyId 写进 `sandbox.env`。
- **与模板的关系**：issuer 栈通过参数 `KmsKeyId` 拿到它——既写进函数环境变量 `KMS_KEY_ID`，又拼进 IAM 策略的 ARN 授予 `kms:Sign`。销毁由 `99-teardown.sh` 排入 7 天删除等待期。

### 2. Amazon S3（对象存储）
- **是什么**：对象存储，这里仅当"代码包中转站"。
- **本项目资源**：1 个构件桶 `scp-jwt-sandbox-artifacts-<account>`。
- **来源**：**不在 template**，`02-deploy.sh` 用 `aws s3api create-bucket` 创建（幂等，存在则跳过）。
- **与模板的关系**：`cloudformation package --s3-bucket` 把三个函数代码上传到该桶，并生成 `*.packaged.yaml`（CodeUri 被改写为 S3 地址）供部署。

### 3. AWS Lambda（无服务器计算）
- **是什么**：按需运行的函数计算。
- **本项目资源**（全部在 template）：
  - 3 个函数：`scp-sandbox-issuer-function`（A 签发）、`scp-sandbox-payinadmin-function`（B 回显）、`scp-sandbox-payinadmin-demo-function`（C 页面）。
  - 1 个 `Version` + 3 个 `Alias`（`live`/`prev`/`next`），仅在 B，复刻 payinadmin 的别名发布。
  - 8 个 `AWS::Lambda::Permission`：允许 `apigateway.amazonaws.com` 调用对应函数/别名（含别名 ARN 的 SourceArn 限制）。
- **注意**：三个模板 `CodeUri: ./` 均指向各自目录，函数代码自包含，可独立打包部署。

### 4. Amazon API Gateway v2（HTTP API）
- **是什么**：托管的 HTTPS API 入口，负责路由、鉴权、CORS、集成后端。
- **本项目资源**（全部在 template，除 Stage 为 SAM 隐式）：
  - 3 个 `HttpApi`：A `scp-sandbox-issuer-httpapi`、B `scp-sandbox-<component>-httpapi`、C `...-demo-httpapi`。A/B 配了 `CorsConfiguration`（含 `DemoOrigin`），C 无 CORS（页面同源托管，跨域发生在浏览器到 A/B）。
  - 15 条 `Route`：A 2（`$default`、`ANY /{proxy+}`）、B 11（4 个别名路由 + `$default` + 5 条公开 OPTIONS + `admin-notify-test`）、C 2（`GET /demo`、`GET /demo/{proxy+}`）。
  - 7 个 `Integration`：均为 `AWS_PROXY`，把请求转发到对应 Lambda/别名。
  - 1 个 `JwtAuthorizer`（仅 B）：`IdentitySource=$request.header.Authorization`，校验 `Issuer` 与 `Audience=scp-admin`，路由上用 `AuthorizationScopes=scp/<component>` 控权。
  - 3 个 `$default` Stage（auto-deploy）：SAM `HttpApi` 隐式创建。
- **部署动作（非资源配置）**：`02-deploy.sh` 末尾的 `refresh_stage()` 用 `update-stage` + `create-deployment` 强制刷新，因为"只改 CORS 不触发新 deployment"。

### 5. AWS IAM（身份与访问管理）
- **是什么**：定义"谁能对什么资源做什么"。
- **本项目资源**：3 个 Lambda **执行角色**——模板里没显式写 `Role:`，由 SAM 为每个 `Serverless::Function` 自动创建；issuer 的角色额外内联了一条 `kms:Sign` 策略（Resource 限定为该 KMS 密钥 ARN）。
- **另注意**：`Lambda::Permission` 是**资源策略**（挂在函数上授权 API GW），与 IAM 角色策略是两套机制，但都属访问控制。

### 6. AWS CloudFormation（+ SAM）
- **是什么**：基础设施即代码的编排层；SAM（`AWS::Serverless-2016-10-31` transform）是其语法糖，把 `Serverless::Function/HttpApi` 展开成底层资源。
- **本项目资源**：3 个 stack——`scp-jwt-issuer-sandbox`（A）、`scp-jwt-sandbox`（B）、`scp-jwt-demo-sandbox`（C）。
- **边界**：KMS 密钥与 S3 构件桶**不属于任何 stack**（脚本 CLI 创建），所以 `99-teardown.sh` 删 stack 不会动它们——KMS 需单独 `schedule-key-deletion`，S3 桶需自行清空删除。

## 三、非 AWS 的本机资源

| 资源 | 技术 | 文件 | 作用 |
|---|---|---|---|
| 自签根 CA + SAN 证书 | openssl | `scripts/local-domain/05-local-domain.sh` | 让浏览器信任 `sbox-a/b/c.sandbox.local` |
| hosts 解析 | 系统 hosts | `scripts/local-domain/update-hosts.ps1` | 三个虚拟域名指向 `127.0.0.1` |
| TLS 反向代理 | Go 标准库 | `scripts/local-domain/proxy.go` | 监听 `127.0.0.1:443`，按 Host 透传到线上 A/B/C |

> 这套只为在本机复现"真实自定义域名"的跨域形态；CORS 判定、预检、401/403 仍全部由线上 API Gateway 真实返回。

## 四、一张归属图

```
                        ┌─────────────────────────────────────────────┐
   本机（非 AWS）        │                AWS 账号 255491288557          │
                        │                                             │
  openssl CA/证书        │   CloudFormation（编排，3 个 stack）           │
  hosts 三条             │   ┌──────────────┬──────────────┬─────────┐ │
  Go 反代 127.0.0.1:443 ─┼─▶ │ A issuer     │ B protected  │ C demo  │ │
                        │   │ API GW ─┐    │ API GW ─┐    │ API GW  │ │
                        │   │  Route  │    │  Route  │    │  Route  │ │
                        │   │  Integ  │    │  Integ  │    │  Integ  │ │
                        │   │         │    │  JWTAuth│    │         │ │
                        │   │ Lambda ─┘    │ Lambda ─┘    │ Lambda  │ │
                        │   │  (IAM 角色)  │  Ver+Alias   │ (IAM)   │ │
                        │   │              │  (IAM 角色)  │         │ │
                        │   └──────┬───────┴──────────────┴─────────┘ │
                        │          │ kms:Sign                          │
                        │   ┌──────▼───────┐      ┌─────────────────┐  │
   脚本创建（不在 stack）  │   │ KMS 签名密钥  │      │ S3 构件桶        │  │
   01-setup-key.sh       │   │ + alias      │      │ (package 上传)  │  │
   02-deploy.sh          │   └──────────────┘      └─────────────────┘  │
                        └─────────────────────────────────────────────┘
```

**一句话**：三个 Lambda 应用的"计算 + 网关 + 权限"全部在各 stack 的 template 内（Lambda / API Gateway / IAM，由 CloudFormation 编排）；**KMS 密钥**和 **S3 构件桶**是模板之外由脚本准备的前置资源，模板仅以参数引用；本机虚拟域名三件套与 AWS 无关。
