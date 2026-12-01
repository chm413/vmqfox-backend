# V免签 (VMQFox) —— 单用户 Go 语言免签支付网关

![版本](https://img.shields.io/github/v/release/hulisang/vmqfox-backend?label=%E7%89%88%E6%9C%AC&color=brightgreen) ![Go](https://img.shields.io/badge/Go-1.26.11-00ADD8?label=Go) ![纯Go单二进制](https://img.shields.io/badge/%E6%9E%B6%E6%9E%84-%E7%BA%AFGO%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6-4A7C59) ![构建发布](https://github.com/hulisang/vmqfox-backend/actions/workflows/build-and-release.yml/badge.svg) ![Docker镜像](https://github.com/hulisang/vmqfox-backend/actions/workflows/docker-publish.yml/badge.svg)

本项目是针对个人开发者的免签支付网关。现已完成**全面重构**，从原 ThinkPHP 8 版本彻底收敛为 **纯 Go 语言版本 (Go-only)**，移除了对 PHP、PHP-FPM、Composer 以及外部 Redis 的任何依赖。

> [!IMPORTANT]
> **关于数据兼容性**：本项目不迁移、不读取、亦不兼容旧版 PHP 服务端的数据结构。已运行的 Go-only 订单库升级到引入 `public_token` 的版本时，必须在新 API 对外启动前执行本文的公开令牌迁移命令。

---

## 🌟 项目特色与优势

* **极速与低消耗**：纯 Go 编译为单可执行二进制文件，启动时间在毫秒级，运行时内存占用极低（通常低于 15MB）。
* **安全加固与配置鉴权**：彻底修复原 PHP 版本敏感配置接口未鉴权导致的通讯密钥与密码泄露重大漏洞。所有管理与配置接口（`/api/config/*`）强制挂载无状态 JWT 鉴权中间件，密码采用 Bcrypt 单向哈希加密存储并全局强制输出脱敏，杜绝明文泄露风险。
* **单用户无状态设计**：面向个人开发者，采用单管理员模型，抛弃了复杂的多租户和 RBAC 表；使用无状态 JWT 方案作为管理后台的鉴权基石。
* **EPay 多商户聚合（V3.4）**：平台可扮演 EPay 支付平台，为多个接入方开商户（兼容独角数卡等插件）。商户密钥 AES-256-GCM 加密存储、明文只在创建/轮换时出现一次；支持 V1（共享密钥 MD5）与 V2（RSA 双向签名，含 ±300s 时间戳防重放）两种协议、按商户设置订单有效期、两代密钥轮换验签、密钥操作审计；管理台提供完整的商户管理界面（开通选协议、录入商户公钥、轮换、查平台公钥）。平台不提供商户登录/自助后台，全部商户由运营者手动管理；已有商户可在不换 pid 的前提下追加开通另一协议。详见[商户接入与运营](docs/EPay商户接入与运营.md)。
* **高可靠金额占锁（Price Lock）**：同一时间同类额度分配独立锁，并在 Pending 订单物理删除、超时关闭、或支付成功时自动级联释放，避免金额占死与重复占款。
* **运行参数后台热更新（V3.9）**：限流额度、Outbox 投递节奏、生命周期扫描、监控签名窗口/匹配偏差、历史保留时长均可在管理台「设置 → 运行参数」调整，保存后最长 10 秒生效（限流立即生效），无需重启；密钥、数据库、可信网段等安全边界仍留在环境变量。
* **事务型消息通知（Outbox Pattern）**：保障订单支付与异步通知投递的强一致性。采用后台定时 Worker 驱动重试机制（指数退避），且首选新版 POST 规范化请求发送，支持历史 GET（Query 传参）形式的回退投递。
* **启动期 schema 版本比对与自动迁移（V3.10）**：启动时比对 `schema_migrations` 与二进制内嵌迁移序列；落后则自动补齐（`VMQ_AUTO_MIGRATE`，writer 模式），数据库版本高于程序、迁移记录缺口、shadow 只读实例等异常一律拒绝启动并给出修复指令；多实例用 MySQL `GET_LOCK` 串行化，避免并发 DDL。
* **支付宝转账深链（V3.11）**：配置收款人 2088 UID 后，支付宝订单在无可用收款码时生成 `alipays://` 转账深链，预填 UID、实付金额与交易号备注，用户在支付宝内确认即可；手机号/邮箱不再作为收款标识。
* **双模式健康检查**：支持 `/health` 与 `/ready` 接口，分别反馈进程活跃度及后端数据库连接的健康情况，适合各种容器编排和反向代理监控。

---

## ⚙️ 核心环境变量配置

系统通过读取环境变量进行配置，支持读取根目录 `.env` 文件。

> **V3.9 起：运行参数已迁移到后台管理。**
> `VMQ_RATE_*`、`VMQ_NOTIFICATION_*`、`VMQ_LIFECYCLE_*`、`VMQ_MONITOR_HEARTBEAT_TIMEOUT` /
> `VMQ_MONITOR_SIGN_TTL` / `VMQ_MONITOR_MATCH_SKEW`、`VMQ_HISTORY_RETENTION`
> 仍可在这里设置，但只作为**首次启动的默认值**；保存过系统设置后以数据库为准，
> 日常调整请在管理台「设置 → 运行参数」完成（保存后热加载）。
> 密钥、数据库、监听地址、可信代理网段、出站 SSRF 白名单等安全边界**仍然只从环境变量读取**。

| 环境变量名 | 默认值 | 描述 |
| :--- | :--- | :--- |
| `VMQ_SERVER_HOST` | `0.0.0.0` | API 服务监听网卡 IP |
| `VMQ_SERVER_PORT` | `8080` | API 服务监听端口 |
| `VMQ_SERVER_MODE` | `release` | Gin 框架运行模式 (`debug` / `release`) |
| `VMQ_RUNTIME_MODE` | `writer` | 运行模式。`writer` 模式下会随服务启动后台定时轮询任务（过期处理、Outbox 推送） |
| `VMQ_AUTO_MIGRATE` | `true` | 启动时比对数据库 schema 版本并自动补齐迁移。`shadow` 只读实例即使开启也不会写库；设为 `false` 时版本落后会拒绝启动并提示执行 `-migrate` |
| `VMQ_FRONTEND_URL` | *必填* | 买家可访问的最终公网 Origin，用于生成收银台链接。启动时会校验必须是 `http(s)` 绝对地址（缺失或格式错误直接启动失败），结尾不带 `/` |
| `VMQ_TOKEN_SECRET` | *必填* | 至少 32 位的 JWT 签名密钥（离线生成随机值） |
| `VMQ_TOKEN_ISSUER` | `vmqfox` | JWT Token 签发者名 |
| `VMQ_TOKEN_TTL` | `24h` | JWT 凭据有效时长 |
| `VMQ_MASTER_KEY` | 空（可选） | AES-256-GCM 主密钥（base64 32 字节），加密商户密钥用。留空服务可启动，但创建/轮换 EPay 商户会被拒绝；生成：`vmqfox-api -gen-master-key`。**必须离线备份：丢失等于全部商户密钥无法解密，只能逐一重新轮换** |
| `VMQ_MASTER_KEY_OLD` | 空 | 上一代主密钥，仅在轮换主密钥时用于平滑迁移；配合 `VMQ_MASTER_KEY_VERSION`（默认 1）与 `VMQ_MASTER_KEY_OLD_VERSION` 使用 |
| `VMQ_DB_HOST` | `127.0.0.1` | MySQL/MariaDB 主机地址 |
| `VMQ_DB_PORT` | `3306` | MySQL/MariaDB 端口 |
| `VMQ_DB_USER` | `vmqgo` | 数据库用户名 |
| `VMQ_DB_PASSWORD` | *必填* | 数据库密码 |
| `VMQ_DB_NAME` | `vmqgo` | 数据库名 |
| `VMQ_DB_CHARSET` | `utf8mb4` | 字符集 |
| `VMQ_LIFECYCLE_POLL_INTERVAL`| `10s` | 订单超时关闭扫描周期 |
| `VMQ_NOTIFICATION_POLL_INTERVAL`| `2s` | Outbox 推送通知扫描周期 |
| `VMQ_NOTIFICATION_ATTEMPT_TIMEOUT`| `10s` | 单条通知的投递超时，必须小于 `VMQ_NOTIFICATION_LEASE_DURATION` |
| `VMQ_NOTIFICATION_CONCURRENCY` | `4` | 单个批次内的并发投递数，避免个别慢回调阻塞其他订单 |
| `VMQ_NOTIFICATION_MAX_ATTEMPTS` | `20` | 单条通知的最大投递次数，超过后转终态并停止重试（订单仍保持已支付） |
| `VMQ_HISTORY_RETENTION` | `720h` | 到账事件与已完结通知消息的保留时长，超期由生命周期任务清理；`0` 表示不清理 |
| `VMQ_ALLOWED_ORIGIN` | 空 | 允许跨域访问 API 的精确 Origin 列表（逗号分隔）。留空表示**拒绝所有跨域请求**；同源部署无需配置，且不接受通配符 `*` |
| `VMQ_MONITOR_HEARTBEAT_TIMEOUT` | `3m` | 超过该时长未收到心跳即判定挂机端离线 |
| `VMQ_MONITOR_SIGN_TTL` | `5m` | 挂机端心跳/推送签名时间戳的双向允许偏移窗口，超窗按重放拒绝 |
| `VMQ_MONITOR_MATCH_SKEW` | `1m` | 到账推送匹配订单时容忍的设备时钟偏差（不得大于 `VMQ_MONITOR_SIGN_TTL`）。服务端只匹配「创建时间 ≤ 到账时间 + 本值」的订单 |
| `VMQ_RATE_LOGIN_LIMIT` / `VMQ_RATE_LOGIN_WINDOW` | `10` / `1m` | 登录端点的每客户端固定窗口额度 |
| `VMQ_RATE_CREATE_LIMIT` / `VMQ_RATE_CREATE_WINDOW` | `30` / `1m` | 建单端点的每客户端固定窗口额度 |
| `VMQ_RATE_PUBLIC_READ_LIMIT` / `VMQ_RATE_PUBLIC_READ_WINDOW` | `60` / `1m` | 公开查询、状态和回跳端点的每 IP 固定窗口额度 |
| `VMQ_RATE_PUBLIC_TOKEN_LIMIT` / `VMQ_RATE_PUBLIC_TOKEN_WINDOW` | `60` / `1m` | 同一公开令牌的独立固定窗口额度 |
| `VMQ_RATE_QRCODE_LIMIT` / `VMQ_RATE_QRCODE_WINDOW` | `30` / `1m` | 二维码生成端点的每客户端固定窗口额度 |
| `VMQ_RATE_MONITOR_HEART_LIMIT` / `VMQ_RATE_MONITOR_HEART_WINDOW` | `120` / `1m` | 挂机端心跳的每客户端固定窗口额度 |
| `VMQ_RATE_MONITOR_PUSH_LIMIT` / `VMQ_RATE_MONITOR_PUSH_WINDOW` | `60` / `1m` | 挂机端推送的每客户端固定窗口额度 |
| `VMQ_TRUSTED_PROXY_CIDR` | 空 | 真实反向代理的 IP/CIDR 列表。留空时仅以 TCP 对端识别客户端，绝不信任自带的转发头；置于反向代理之后时必须填写实际代理网段，否则所有客户端会按代理地址共用限流桶 |
| `VMQ_NOTIFY_ALLOW_CIDR` | 空 | 出站 Webhook 的内网 IP/CIDR 精确白名单，留空表示禁止一切私网与回环目标 |
| `VMQ_NOTIFY_ALLOW_HTTP` | `false` | 出站 Webhook 默认只允许 `https`。设为 `true` 才接受明文 `http`，属于尚未关闭的安全门槛 |
| `VMQ_HTTP_PORT` | `8000` | Compose 对外暴露的宿主端口，映射到容器内 Go 服务的 8080 |

---

## 🚀 极速部署与运行

### 0. 前端资源构建（必做，Go 二进制会嵌入这份产物）

管理台与收银台前端源码位于 `web/`（React + Vite）。构建产物写入 `internal/http/static/out`，
由 `go:embed` 嵌入二进制，因此**必须先构建前端再编译 Go**，否则根路径没有页面可提供。

```bash
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..
```

仓库不提交构建产物，`internal/http/static/out` 只保留 `.gitkeep` 占位。
使用 Docker 或 CI 时无需手动执行本步骤：镜像的 `web-builder` 阶段与发布工作流都会从源码重新构建并校验资源完整性。

### 1. 本地直接编译运行
确保您已配置 Go 1.26.11 或更高环境。

```bash
# 编译可执行程序（前提：已完成上一步的前端构建）
go build -o vmqfox-api ./cmd/vmqfox-api

# 启动 Web 服务 (请确保已通过命令行或 .env 注入上述环境变量)
./vmqfox-api
```

服务启动后，`/` 提供嵌入的前端页面，`/assets/*` 提供静态资源，`/api/*` 提供接口，三者同源。

### 2. 数据库结构初始化（无需导入 SQL）
一条命令即可完成建表与管理员初始化：`./vmqfox-api -init-admin` 检测到库表不存在时会**自动创建全部数据表**，无需再手工导入 `database/schema.sql`（该文件仅供审阅表结构或 DBA 特殊场景手工建库用）。

```bash
# 自动建表 + 引导设置管理员账号密码（密码不回显）
./vmqfox-api -init-admin
```

只想单独建表、暂不创建管理员时运行 `./vmqfox-api -init-db`。空库仍不会被服务进程自动建表，请先完成初始化；已有表的旧库升级时，服务启动会自动比对并补齐迁移（详见「升级与迁移」）。

全新安装完成 `-init-admin` / `-init-db` 时已把 `schema_migrations` 记录到最新（当前 004）。旧库升级可直接启动让 V3.10+ 自动迁移，也可显式执行：

```bash
./vmqfox-api -migrate     # 幂等；已是最新会输出「无待应用迁移」
```

> 设 `VMQ_AUTO_MIGRATE=false` 可关闭启动自动迁移，版本落后时服务会拒绝启动并提示执行 `-migrate`。

### 3. 公开订单令牌迁移（升级已有 Go-only 订单库时必做）

新版本以 64 位小写十六进制的 `publicToken` 作为匿名收银台凭据，并立即停用旧 `orderId` 公开链接。迁移命令会安全地添加 `orders.public_token`、分批回填随机令牌、创建唯一索引并设置非空约束；重复执行不会改写已有效的令牌。

> [!WARNING]
> 先在维护窗口运行迁移并确认成功，再同时发布后端与前端。旧订单号支付链接会失效，不能作为新版本的兼容入口。

```bash
# 已构建二进制：读取 .env 后执行可重复迁移
./vmqfox-api -migrate-public-tokens

# Docker Compose：保持 MySQL 已启动，但在新 API 对外启动前运行一次性迁移容器
# docker compose up -d mysql
# docker compose run --rm --no-deps vmqfox-api /usr/local/bin/vmqfox-api -migrate-public-tokens
```

迁移完成后核验 `orders.public_token` 均为非空、唯一的 64 位小写十六进制值，再启动或更新 API 与前端服务。

### 4. 一键初始化 / 重置管理员账户

> [!TIP]
> 系统支持交互式终端安全输入（输入密码时不回显且支持二次确认校验），也可配合命令行参数实现自动化配置。

#### 方式 A：一键交互式初始化（推荐）
在配置好 `.env` 且数据库已启动的情况下，直接运行：
```bash
# 本地直接运行
./vmqfox-api -init-admin

# 或在 Docker Compose 环境下执行
docker compose exec vmqfox-api ./vmqfox-api -init-admin
```
按照终端交互提示输入用户名与密码即可完成一键校验、Bcrypt 哈希加密并直接入库。

#### 方式 B：脚本/自动化非交互式初始化
适用于 CI/CD 自动化或 Docker 初始化脚本：
```bash
# 方式 1：通过参数直接传入
./vmqfox-api -init-admin -username admin -password 'YourSecurePassword123' -force

# 方式 2：通过标准输入管道传入密码
printf '%s\n' 'YourSecurePassword123' | ./vmqfox-api -init-admin -username admin -force
```

*(可选)* 若仍需纯离线生成 Bcrypt 哈希，可继续使用 `./vmqfox-api -hash-password`。

### 5. 使用 Docker Compose 一键启动
根目录下提供了直接可用的部署骨架：
1. 拷贝 `env.example` 到 `.env` 并填写其中的参数（数据库密码、Token 签名密钥、`VMQ_FRONTEND_URL` 等）。
2. 执行启动指令：
   ```bash
   docker compose up -d --build
   ```
3. Compose 只启动两个服务：`vmqfox-api`（内含嵌入式前端）与 `mysql`。
   镜像构建时会先安装锁定依赖构建 React 资源、校验 `index.html` 引用的每个文件都存在，再编译并嵌入 Go 二进制。
4. 访问 `http://<主机>:${VMQ_HTTP_PORT:-8000}` 即为唯一生产入口：管理台、收银台与 API 全部由该服务提供。

> [!NOTE]
> 若需在前面独立终止 TLS，可参考 `docker/nginx/default.conf`：它只做纯转发，不注入任何 CORS 头，
> 安全响应头与 CSP 由 Go 的 `SecurityHeaders` 中间件统一下发。反代必须透传 `X-Forwarded-Proto`，
> 服务据此决定是否下发 HSTS，同时需在 `VMQ_TRUSTED_PROXY_CIDR` 中登记该代理网段。

### 6. Windows 下运行（预编译 exe）

Release 包 `vmqfox-backend-V3.2.tar.gz` 内含 `vmqfox-api-windows-amd64.exe`（Intel/AMD）与 `vmqfox-api-windows-arm64.exe`（骁龙等 ARM），纯 Go 编译、零运行时依赖：

```powershell
# 1) 解压后按 CPU 架构选择 exe，重命名为 vmqfox-api.exe，放入独立目录（如 C:\vmqfox）
# 2) 把包内 env.example 复制到同目录改名 .env，填写数据库、VMQ_TOKEN_SECRET、VMQ_FRONTEND_URL
# 3) 自动建表 + 初始化管理员（无需导入 schema.sql）
.\vmqfox-api.exe -init-admin
# 4) 前台启动验证，浏览器打开 http://127.0.0.1:8080
.\vmqfox-api.exe
```

常驻后台推荐用 [NSSM](https://nssm.cc/) 注册为服务（Working Directory 必须设为 `.env` 所在目录）；局域网访问需放行端口：`New-NetFirewallRule -DisplayName vmqfox -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8080`。完整步骤见 Wiki [裸机二进制部署 · Windows 下运行](https://github.com/hulisang/vmqfox-backend/wiki/裸机二进制部署)。

---

## 🔗 HTTP 接口契约清单

### 1. 健康与就绪检查 (不需鉴权)
* `GET /health`：进程存活检查，返回 `healthy`。
* `GET /ready`：数据库健康度状态，数据库畅通返回 `ready`。

### 2. 在线管理 API (均需 Authorization: Bearer <JWT>)
* **登录认证**：
  * `POST /api/auth/login` - 用户名/密码登录并换取 Token。
  * `POST /api/auth/logout` - 清除本地缓存 Token 退出。
* **管理员与菜单**：
  * `GET /api/user/info` - 返回单管理员用户名及仪表盘权限集。
  * `GET /api/user/list` - 返回包含该管理员的单用户列表。
  * `GET /api/menu` - 静态 Layui 后台菜单结构定义。
* **订单管理**：
  * `GET /api/order/list` - 分页查询历史订单.
  * `GET /api/order/detail/:id` - 订单详情.
  * `POST /api/order/close/:id` - 管理员手动关闭未付款 Pending 订单（自动释锁）。
  * `DELETE /api/order/:id` - 物理删除特定订单（Pending 状态将级联释锁）。
  * `POST /api/order/expired` - 批量手动触发关闭已超时的 Pending 订单。
  * `DELETE /api/order/expired` - **删除过期订单**：物理批量删除所有超时未付/已关闭的订单（Pending 级联释锁）。
  * `DELETE /api/order/last` - 物理清理历史归档旧订单（24小时前）。
  * `POST /api/order/reissue/:id` - **人工补单**：事务内把 `Pending`/`Closed`/`NotifyFailed` 订单置为已支付、释放金额锁并向 Outbox 压入重签通知（已支付订单拒绝重复补单）。
* **系统配置**：
  * `GET /api/config/settings` - 获取系统收款配置、有效期、区分额度方式等。
  * `POST /api/config/settings` (及别名 `POST /api/config/save`) - 保存/更新系统全局配置与管理员密码。
  * `alipayUserId` 配置项用于填写收款人**支付宝 UID**（2088 开头，不是手机号/邮箱），与 `zfbpay` 收款码相互独立：前者只影响收银台是否给出转账深链，后者仍是到账核销的凭证来源。留空时收银台退回纯二维码扫码，行为与未引入该配置前完全一致。
  * `GET /api/config/monitor` - 读取当前系统配置的监控心跳状态。
  * `POST /api/config/monitor` - 手动覆盖监控状态参数 `jkstate`（该值是监控端在线状态而非总开关，手动写入会在下次心跳或生命周期任务时被自动纠正，仅为兼容旧客户端保留）。

### 3. 公共支付网关与监控协议

**订单只由 EPay 三入口创建**（`/submit.php`、`/mapi.php`、`/api.php`，见 §2 与
[商户接入文档](docs/EPay商户接入与运营.md)）；VMQ 原生建单协议（`POST /api/order/create`）已于 V3.8 下线。
匿名收银台读取请求使用 `publicToken` 作为持有式凭据；挂机端心跳/推送使用 HMAC-SHA-256。
* **前端与静态资源**：
  * `GET /`、`GET /index.html` - 返回嵌入的前端页面（hash 路由），响应 `Cache-Control: no-cache`。
  * `GET /assets/*` - 带内容哈希的静态资源，响应 `Cache-Control: public, max-age=31536000, immutable`。
* **收银台链路（供 EPay `payurl` 使用，不对外建单）**：
  * `GET /api/order/get/:publicToken` - 获取前台收银台支付展示参数；只接受 64 位随机公开令牌，响应不包含内部订单号、回调地址或透传参数。
  * 支付宝订单在配置了 `alipayUserId` 时，上述响应会额外带 `alipayScheme`：支付宝「转账到账户」深链，形如 `alipays://platformapi/startapp?appId=09999988&actionType=toAccount&goBack=NO&amount=1.00&userId=2088XXXXXXXXXXXX&memo=<交易号>`，金额已按 `reallyPrice` 预填、memo 为本系统交易号，用户点击后直接进入收款人与金额都已锁定的转账页。微信订单该字段为空串。
  * 深链只是支付便利通道，不参与任何判定。收银台始终并列展示二维码，到账识别仍由挂机端推送 `type` + `price` 后按原金额匹配逻辑核销，支付宝与微信两条链路完全一致。
  * `GET /api/order/check/:publicToken` - 轮询订单状态；只返回状态和剩余时间，不下发回跳地址。
  * `GET /api/order/return-url/:publicToken` - 订单支付成功后才返回服务端按 EPay 协议签名的回跳地址；历史 VMQ 订单不再提供该能力。
  * `GET /api/qrcode/generate` - 将收款支付链接极速生成为 PNG 图像输出 (`image/png`)。
  * 公开 `get`、`check`、`return-url` 路径不兼容旧 `orderId`；无效格式与不存在的令牌均返回一致的“订单不存在”业务响应。
* **安卓监控端交互**：
  * `ANY /api/monitor/heart` - 挂机 App 心跳同步，更新 `lastHeart` 时间。
  * `ANY /api/monitor/push` - 挂机 App 匹配通知栏到账信息推送至服务端，自动完成订单核销、释放价格锁并压入 Outbox 异步回调商户。
  * 监控端 V3.1.3 起（[chm413/vmqApk](https://github.com/chm413/vmqApk)）支持服务端 HTTPS（含自签证书）：监控端配置地址带 `https://` 前缀即走 TLS，默认 http 向下兼容；服务端开启 HSTS/强制 HTTPS 时监控端需升级到此版本并重新配置。

### 4. 安全响应头与跨域策略

所有响应由 `SecurityHeaders` 中间件统一附加 `X-Content-Type-Options`、`Referrer-Policy`、
`X-Frame-Options`、`Cross-Origin-Opener-Policy` 与 CSP。CSP 的 `script-src` 仅允许同源脚本与携带
本次请求 nonce 的内联脚本，因此前端入口不含无 nonce 的内联 `<script>`；支付跳转页会自动注入该 nonce。
HSTS 只在请求确实经由 HTTPS 到达时下发（直连 TLS，或 TCP 对端位于
`VMQ_TRUSTED_PROXY_CIDR` 且转发 `X-Forwarded-Proto: https`），避免强制升级中断仍走 HTTP 的挂机端。

跨域遵循默认拒绝：`VMQ_ALLOWED_ORIGIN` 留空时不下发任何 `Access-Control-Allow-Origin`，
配置值中的 `*` 会被忽略，命中白名单时才回显请求 Origin 并附加 `Vary: Origin`。

### 5. 挂机端签名协议（HMAC-SHA-256）

> 商户接入请使用 EPay V1/V2（MD5 / RSA 双向签名），见
> [EPay 商户接入与运营](docs/EPay商户接入与运营.md)。本节的 HMAC 协议只用于安卓挂机端。

通讯密钥作为 HMAC 密钥参与运算，不拼接进签名明文；结果取 64 位小写 hex，服务端以常量时间比较。
旧版 MD5 签名已停止受理，仅保留用于识别未升级的挂机端并给出明确提示。

| 场景 | 待签 canonical 串 |
| :--- | :--- |
| 心跳 | `t=<毫秒时间戳>` |
| 推送 | `type=<1\|2>&price=<两位小数>&t=<毫秒时间戳>` |

约束：

* 金额一律定标为两位小数，且签名串与请求参数必须使用同一份文本。
* 心跳与推送的 `t` 为毫秒 epoch，偏移超出 `VMQ_MONITOR_SIGN_TTL` 即按重放拒绝。
* **推送的 `t` 必须使用「到账通知产生的时刻」，重试时必须复用首次的 `t` 与原签名**。
  服务端以该时间作为付款时间：只匹配 `created_at <= t + 1m` 的订单，重试换新时间戳会让同一笔付款被当成新事件。
* 付款恰好落在订单超时关闭的瞬间时，服务端会在关闭后 10 分钟内把该订单回补为已支付（`Closed → Paid`），
  不会把真实到账记成「无订单转账」。
* 服务端与安卓挂机端（`MonitorSign.java`）共用同一组黄金向量，
  固化在 `internal/domain/payment/payment_test.go`。
* 独立复算方式：

```bash
printf '%s' 't=1773500000000' | openssl dgst -sha256 -hmac 'testkey123456' -hex
```

### 6. 商户回调契约（EPay）

* V1 回调：`GET`，参数带 `sign` 与 `sign_type=MD5`；
  V2 回调：`POST` + `application/x-www-form-urlencoded`，带 `timestamp` 与 RSA 签名。
* 成功判定：HTTP `2xx`，且响应正文为 `success`（忽略大小写与首尾空白）或空正文。
  返回其它正文会被视为失败并进入退避重试。
* 重试策略：指数退避（1m / 2m / 4m …，封顶 32m），最多 `VMQ_NOTIFICATION_MAX_ATTEMPTS` 次；
  超限后消息转终态停止重试，订单仍保持「已支付 / 通知失败」，不会回退付款事实。
* 并发投递：同一批次内按 `VMQ_NOTIFICATION_CONCURRENCY` 并发，单个商户回调变慢不会阻塞其他订单。
* 字段与签名规则见 [EPay 商户接入与运营](docs/EPay商户接入与运营.md) §3。

---

## 📝 开发者备注

变更记录见 [CHANGELOG.md](CHANGELOG.md)。

发布：推送 `V*` / `v*` 标签会自动触发 Release 构建与 GHCR 镜像发布（无需手动点 workflow）；
如需补发/重跑历史标签，可手动触发 `build-and-release` 并填入同一标签。

修改代码后建议按以下顺序自检；本仓库没有额外的集成脚本，质量门禁与发布工作流保持一致：

```bash
# 前端单测 + 类型检查与构建（同时刷新嵌入资源）
cd web && pnpm test && pnpm build && cd ..

# 后端静态检查与测试
go vet ./...
go test ./...

# 完整镜像构建（含前端构建与资源完整性校验）
docker compose build vmqfox-api
```
