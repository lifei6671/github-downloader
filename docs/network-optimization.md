# GitHub 官方连接优化与路由策略

## 1. 目标

为应用内部的 GitHub 公开资源请求提供稳定、安全、可观测的网络访问能力。核心顺序为 HelloGitHub 映射 IP 优选直连、系统 DNS 补充直连、按业务授权的第三方公开资源中转。元数据查询、发行页读取、附件下载及官方重定向均复用此能力。

官方 IP 优选是主路径；第三方中转是可用性补偿。系统不修改 Hosts、系统 DNS、系统代理或证书，不接管其他应用流量。

## 2. 域名与候选地址

按逻辑主机维护独立候选地址池，而非使用一个全站最优 IP：

| 主机示例 | 职责 |
| --- | --- |
| github.com | 仓库、Release 页面、附件下载入口 |
| api.github.com | REST 元数据 |
| release-assets.githubusercontent.com | 发行附件传输（以实际官方重定向为准） |
| objects.githubusercontent.com | 对象资源（按实际业务需要启用） |

其他官方域名由实际请求、可信配置与官方文档确定；不将整个 githubusercontent.com 任意子域或任意重定向目标自动视为可信。每跳独立校验主机、地址及 HTTPS。

### 2.1 首选数据源：HelloGitHub / GitHub520

- 固定默认地址：https://raw.hellogithub.com/hosts.json
- 上游项目：https://github.com/521xueweihan/GitHub520
- 已核对仓库公开样本：https://github.com/521xueweihan/GitHub520/blob/main/hosts.json
- 格式为 JSON 二维数组，每项依次是 IP 字符串、域名字符串，即 [["203.0.113.1","github.com"]]（仅格式示例，文档保留地址不得实际使用）。不是 domain → IP 的 JSON 对象，也不是 DNS 协议服务。
- 数据仅作为应用内部候选地址，不修改操作系统 DNS、Hosts、网卡或代理；仍由原始域名的 TLS 验证确认连接身份。

解析时按允许的精确业务域名筛选，使用 net/netip 解析 IPv4/IPv6，拒绝特殊地址、非法域名及非二元数组记录；规范化域名、去重，允许同域多 IP。非业务域名忽略。限制响应体（建议 256 KiB）、记录数（建议 2048）和单域候选数（最多 8）；格式错误、异常空结果或无有效业务记录不替换上次有效快照。不能从该表推断某 IP 一定属于 GitHub 或对当前运营商一定可达。

### 2.2 快照与更新

独立 HostsProvider 使用普通 HTTPS 客户端访问固定数据地址，通过系统 DNS 解析该数据服务自身，避免优化解析器递归依赖自身。仅接受明确批准的 HTTPS 重定向，校验证书；不通过第三方资源中转获取解析配置。启动加载 SQLite 最后有效快照，异步刷新；首次安装无快照时，在有限时间内获取，超时可直接尝试系统 DNS。支持手动刷新与条件请求（上游支持时使用 ETag/Last-Modified）。

建议刷新间隔 30 分钟、请求预算 5 秒、失败指数退避并加抖动。快照记录 source_url、fetched_at、last_confirmed_at、etag、last_modified、content_sha256 和有效记录；304 仅更新确认时间。校验通过后事务替换快照与候选映射，内存用不可变快照原子切换；失败保留原快照。源 JSON 未声明 DNS TTL，因此采用本地新鲜度策略：确认后 2 小时内视为新鲜，超过后优先刷新；最长 24 小时的陈旧快照仅在现场验证后作为低优先候选，超过则不再使用。所有时间为初始基线，M1 按上游更新节奏实测调整，不将本地哈希冒充上游签名。

### 2.3 应用内解析优先级

1. 当前健康且未过期的官方连接可复用；建立新连接时优先当前有效 HelloGitHub 快照中对应域名的候选 IP（按本机实测健康排序）。
2. 首选映射缺失、失败或过期时，使用系统 DNS A/AAAA 补充候选；在允许的陈旧窗口内可重新验证历史映射地址。已验证历史记录不得永久覆盖新快照或 DNS。
3. 可选用户显式配置的候选/可信解析服务作为补充，仍受域名、地址、证书与时间预算约束。
4. 官方候选失败后，按调用方授权进入 [第三方资源通道](source-manager.md)：附件可按清单回退；元数据的官方 API、官方网页请求只返回错误，由元数据模块选择下一提供者。

系统 DNS 不是首选映射的前置条件，也不要求用户变更 DNS。候选池按域名维护，网络切换降低历史权重或清除冷却，不保存多套网络画像；地址表变更不强制中断健康的在途连接。对未被 GitHub520 覆盖的官方重定向域名使用系统 DNS 补充。GitHub Meta API IP 网段清单不完整且变化，只可辅助核对，不枚举扫描网段或直接用作域名映射。

### 2.4 附件 CDN 验证

2026-12-11 对默认数据源的读取样本包含 github.com、api.github.com、objects.githubusercontent.com，未包含 release-assets.githubusercontent.com。这是一次观测，不作为永久域名清单或可达性保证；未覆盖域名继续使用系统 DNS。

M1 必须验证真实附件入口、逐跳重定向、最终 CDN 的连接和持续传输，记录各跳主机、候选来源、耗时及续传响应。网页/API 连通不代表附件链路可用。若实测故障主要发生在未覆盖 CDN，再评估具体补充候选来源；不提前建设通用 DNS 系统或扫描 IP 网段。上游格式样本见 https://raw.githubusercontent.com/521xueweihan/GitHub520/main/hosts.json 。

## 3. 官方 IP 探测

候选须为允许的公网 IPv4/IPv6 地址，拒绝环回、内网、链路本地、组播及其他特殊地址。通过 TCP 连接、TLS 握手、原始域名证书验证及适当的轻量 HTTP 请求判定有效性。仅 Ping 成功、443 可连接或 IP 属于 GitHub 网段均不足以判定业务可用。

请求 URL、HTTP Host、TLS SNI 与证书验证名称保持原始官方域名。不能把 URL 替换为裸 IP、关闭证书验证或将证书错误作为成功。每域名单独校验地址；不同域名即使解析到同一 IP 也不能直接继承结果。官方附件下载重定向的地址另行解析。

探测优先使用真实请求结果；主动探测只在缺少健康候选或必要刷新时执行，避免持续全量测速。API 探测避免浪费请求额度；遵守 Retry-After 与限流，不能通过更换 IP 规避限制。

## 4. 路由选择

每次公开资源请求均有明确总预算及取消上下文。复用健康官方连接；新连接优先 HelloGitHub 快照内的健康候选，映射缺失或不可用时补充系统 DNS，后台按快照更新策略刷新。

```mermaid
flowchart TD
    R[公开 GitHub 请求] --> C{已有健康官方连接或 IP?}
    C -->|是| D[官方直连]
    C -->|否| E[HelloGitHub 优先 / 系统 DNS 补充 / 候选验证]
    E --> D
    D --> F{业务请求成功?}
    F -->|是| S[返回官方结果]
    F -->|可重试连接、传输或服务错误| G{当前官方路径可重试且预算剩余?}
    G -->|是| E
    G -->|否| H{允许回退、剩余预算且有合格通道?}
    H -->|是| I[第三方公开资源中转]
    H -->|否| J[缓存或明确失败]
    I --> K{响应合法?}
    K -->|是| L[返回带来源标记的结果]
    K -->|否| J
    F -->|明确权限/限流/资源不存在| J
```

选择条件：

- 官方请求正常时，不向第三方发送请求，不同时竞速第三方。
- DNS、TCP、TLS 或传输空闲异常：同域名在预算内尝试其他已验证官方候选。
- 首版只在连接失败、传输错误、15 秒无有效数据的空闲超时或下述允许回退的服务错误后执行故障回退；持续有有效数据时不因速度低于阈值切源。低速切源作为后续实验，需先证明收益并避免反复重下。
- 明确 401/403 权限拒绝、政策限制、429 限流、官方可信 404：返回对应错误或使用已有缓存，不以第三方中转绕过限制；403 先识别限流、签名过期和权限原因。
- CDN 短期签名地址过期：回到原始官方附件入口重新解析，保留资源身份验证。
- HTTP 500/502/504 归为可重试的上游服务错误；503 优先遵守 Retry-After。无明确等待时间时使用有界退避，不把换 IP 当作服务端恢复。当前提供者的尝试次数或阶段预算用尽、完整调用仍有剩余预算时，元数据由上层选择下一提供者，附件仅在允许且服务能力匹配时回退；完整调用预算耗尽则结束。其他 5xx 返回可识别的服务错误，首版不自动重试。
- 第三方请求失败：仅尝试符合政策的其他已启用服务；全部失败后明确结束或按退避策略重试。
- 一次任务回退后避免频繁来回切换；官方健康恢复后优先用于新请求或安全的续传边界。

## 5. Go 传输实现

应用内共享 NetworkService，提供受控 HTTP 请求接口；官方 transport 使用 net/http 的自定义 DialContext，解析 addr 的逻辑主机和端口，由应用内部 HostsProvider / AddressProvider 选择候选，使用 net.JoinHostPort 连接具体 IP 与原端口，保留请求 URL、HTTP Host、TLS SNI 和证书校验域名。显式管理 Transport.Proxy（官方直连不隐式采用环境代理），不启动 DNS 监听服务或修改系统解析器。连接池按逻辑主机、路由及信任域隔离；旧路由失效时关闭对应空闲连接，活跃请求按生命周期处理，禁止跨信任域复用连接。使用 context 取消拨号及探测。IPv4/IPv6 支持按本机真实连通性择优，不仅按 DNS 顺序。

第三方 transport 使用独立客户端与普通安全 DNS，不复用官方候选映射，不携带官方 Authorization、Cookie 或临时签名查询串。所有重定向经过统一策略，防止凭据跨域与访问特殊地址。

建议接口（设计契约，具体实现可调整）：

```go
type NetworkService interface {
    Do(ctx context.Context, req Request, policy RoutePolicy) (*Response, error)
    Diagnose(ctx context.Context, host string) (Diagnosis, error)
}

type AddressProvider interface {
    Candidates(ctx context.Context, host string) ([]Candidate, error)
}

type HostsProvider interface {
    Refresh(ctx context.Context) error
    Snapshot() HostsSnapshot
}
```

Response 包含响应流、路由类型、逻辑主机、连接指标、来源及可信度。响应体由调用方关闭；网络层不负责解析 Release 或写文件。RoutePolicy 声明请求用途、提供者范围和建立连接预算：官方 API/网页不得自动转第三方，第三方元数据明确指定源，附件才可授权按有序清单回退。缓存读取由元数据模块负责。

完整元数据查询共享一个截止时间，候选尝试、提供者切换和重试消耗同一预算；网络层不另开一轮上层重试。附件建立连接预算与响应体空闲超时分开，不能在返回响应头时取消仍在使用的响应体，也不能以建连总时限截断正常大文件。流式响应已交付后不在网络层静默重放；由下载模块在安全断点重试。实现采用当前调用的 context 和明确的响应体所有权，不新增通用调度层。

## 6. 健康记录与资源预算

记录域名/IP、地址族、候选来源、TTL、TCP/TLS/首字节耗时、成功率、连续失败、冷却期限、真实业务成功时间。网络变化后清除冷却或降低历史权重，首版不持久化多套网络画像。吞吐指标来自附件真实传输，不把 TCP RTT 当作大文件速度。元数据优化关注可达性与首字节，附件优化关注持续有效吞吐；吞吐只用于展示和实测，不参与首版低速切源。

初始参数：每主机最多 8 个候选，每轮最多 2 个并发连接探测，单次拨号 3 秒、TLS 5 秒、响应头 10 秒；官方尝试总预算建议元数据 8 秒、附件建立连接 12 秒，均受调用方截止时间约束。以上为待国内网络验证的初值，预算内按剩余时间裁剪各步骤。全局探测限额与 HTTP 请求限额共享；失败指数退避加抖动，遵守 TTL 与服务政策。网络切换后降低历史权重，重新验证，不收集可识别用户的网络信息。

## 7. 诊断及验收

界面展示当前路由（官方直连/官方 IP 优选/第三方）、主机、实际连接 IP（第三方显示其自身端点）、DNS/TCP/TLS/HTTP 阶段错误、回退原因和最近测试结果。用户可重测、禁用第三方、清除健康缓存、自定义源。

对比系统 DNS 默认直连、官方 IP 优选、官方优选加第三方回退三种模式。重点指标是完整业务请求成功率、首次有效响应耗时、官方直连占比、回退成功率、无效探测次数、P95 耗时及额外流量；不以公共镜像速度或多线程数量定义成功。

参考：
- HelloGitHub 数据：https://raw.hellogithub.com/hosts.json
- GitHub520 格式：https://github.com/521xueweihan/GitHub520/blob/main/hosts.json
- GitHub IP 地址说明：https://docs.github.com/zh/authentication/keeping-your-account-and-data-secure/about-githubs-ip-addresses
- GitHub REST API 限流：https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api
- Go HTTP Transport：https://pkg.go.dev/net/http#Transport
