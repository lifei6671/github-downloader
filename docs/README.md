# GitHub Downloader 技术文档

面向中国大陆网络环境的 GitHub 公开资源访问优化客户端。以官方域名 IP 优选、连接质量监测和故障转移为核心，第三方公开资源中转作为补充通道；首版以 Release 查询和附件下载作为完整应用场景。

## 核心决策

- [桌面软件更新](software-updates.md)使用 GitHub Releases 平台清单、项目密钥验签和 MyGo 回滚机制。

- Go 实现网络优化、应用服务和自研下载模块，MyGo 1.0 系列原生 UI（锁定 M0 验证通过的具体版本）。
- 官方直连优先：以 https://raw.hellogithub.com/hosts.json（HelloGitHub / GitHub520）作为应用内域名映射首选数据源，系统 DNS 为补充；按域名验证 IP，保留原始 HTTPS 域名及证书校验，不改变系统 DNS 或 Hosts。
- 官方网络路径无法满足请求时，参考 https://github.com/docmirror/dev-sidecar 的规则式请求转发、备选站点及故障切换设计，在 Go 应用内使用经审查的第三方公开资源通道；元数据及附件分别声明支持能力。
- 纯客户端，使用本地 DNS/候选缓存、健康记录和用户配置，不部署自有节点或在线控制面。
- 下载模块首版采用单流顺序写入，以连续已提交偏移和前缀摘要恢复；保留资源身份检查、最终校验与不覆盖保存。分块恢复、多连接与多源并行后置。
- SQLite 持久化元数据、候选地址、健康记录和任务检查点。

## 首轮开发与待验证条件

首轮先交付 CLI 闭环：加载映射 → 查询真实 Release → 经官方重定向下载附件 → 中断后续传 → 校验并保存。M0 验证最小 MyGo 窗口及打包，不以完整界面开发阻塞后续网络验证。

- M0 锁定经验证的 MyGo、Go 和直接依赖版本，记录 Windows x64 的窗口、后台更新、文件选择及打包结果。
- M1 验证附件 CDN 的实际传输，不能以 github.com 或 API 连通代替。2026-12-11 样本中 HelloGitHub 映射未包含 release-assets.githubusercontent.com；该域名按现有规则使用系统 DNS，是否需要补充候选来源由实测决定。
- M2 先验证至少一个实际附件回退服务，元数据能力另行验证。没有合格服务时明确报告不可回退，不启用占位服务，不把规则机制视为已交付回退能力。
- 元数据模块决定官方 API、官方网页、第三方元数据及缓存的顺序；共享网络层执行当前提供者范围内的连接与重试。网页解析需验证附件延迟加载；官方 API 的资产 digest 优先作为可信摘要来源。

首版仅在连接失败、传输错误、空闲超时或网络文档允许回退的服务错误后切换来源。低速切源、通用规则编辑器、远程签名配置更新、按运营方分组统计均后置；先使用经验证的内置清单、简单本地配置及按能力排列的备用源。

## 文档索引

全局开发约束见项目根目录 [AGENTS.md](../AGENTS.md)。

| 文档 | 用途 |
| --- | --- |
| [构建与命令行指南](build-and-cli.md) | 本地构建与打包、CLI 下载和续传、网络排查 |
| [产品需求与范围](product-requirements.md) | 交付范围、用户体验、优先级 |
| [系统架构](architecture.md) | 模块边界、依赖、数据与接口 |
| [官方连接优化](network-optimization.md) | 域名 IP 候选、探测、直连优先、故障转移 |
| [本机 DNS 与 IP 优选](local-dns-selection.md) | 手动启动、可选 DoH 服务与双栈优选、多来源候选、本机验证、过期与退出机制 |
| [第三方通道与元数据](source-manager.md) | 公共资源通道、元数据降级、来源信任 |
| [下载模块](download-engine.md) | HTTP 传输、续传、状态、校验 |
| [我的应用](application-library.md) | 下载历史聚合、版本跟踪、缓存、刷新预算及卡片交互 |
| [GitHub 账号授权与 Star 收藏导入](github-account-auth.md) | OAuth + PKCE 本地回调、凭据管理、认证网络隔离、API 额度与收藏批量导入（[分阶段验收记录](github-account-auth-verification.md)） |
| [研发与测试计划](development-plan.md) | 原型顺序、网络实测、发布门禁 |
| [桌面设计基准](../DESIGN.md) | UI 开发入口，确定视觉来源和导航结构 |
| [Stitch 界面索引](design/README.md) | 27 组视觉基准，按页面、主题、状态和平台选择 PNG 与对应 HTML |
| [UI 设计规范](ui-design.md) | 将 Stitch 稿转换为 MyGo 原生布局、主题、交互和验收要求 |
| [UI 数据表、设置与外部接口盘点](ui-data-inventory.md) | 页面依赖、SQLite 现状、配置字典、接口及待补能力 |
| [Go 编码与工程规范](coding-standards.md) | 模块边界、并发、错误处理、测试、版本与交付 |
| [DevSidecar 通道融合](devsidecar-proxies.md) | 四个内置附件入口、失败切换、限流、检测与真实样本 |
| [实施与验收记录](implementation-status.md) | 各阶段的实际实现、运行方式和验收证据，历史界面不作为设计依据 |

## 设计状态

本文件集为研发基线。首版作用域是应用内 GitHub 公开 Release 相关请求；系统级或浏览器全站加速属于独立产品范围，需要另行确认。MyGo 具体版本、平台支持、第三方服务清单及性能参数以 M0/M1 实测为准。国内运营商网络尚未完成实测，实际稳定性由测试数据评价。
