# M2 实施与能力核验

本页保留首轮单服务时点的核验记录。当前扩展清单和后续行为见 [DevSidecar 通道融合](2026-12-11-devsidecar-proxies.md)。

核验日期：2026-12-11。范围为官方元数据降级与单个已审查附件服务，不代表多运营商性能或完整发布验收。

## 已实现的路径

- 查询：官方 API → 官方 Release 页面和 expanded_assets 片段 → 有来源和时间戳的本地缓存。总预算 24 秒，API 子预算 8 秒；只在网络、响应体传输或允许的 5xx 后切换。401/403/404/429、显式取消与 API 结构错误不触发网页降级。
- API 支持 ETag / Last-Modified 与 304；API 和网页缓存分开保存。网页解析使用已锁定的 golang.org/x/net/html，不执行脚本。owner/repo 比较忽略大小写，tag 和文件名精确匹配；识别真实延迟附件片段，区分无附件与结构变化。
- 网页可提供官方 SHA-256；未提供的 ID、长度保持未知，不按显示的近似 MiB 数值编造。下载任务保留摘要来源与实际传输来源。
- 附件：默认官方。官方连接/允许的服务错误，或当前任务确认的响应体读取失败后，才可使用已启用的附件回退。仅支持持有可信完整 SHA-256 的附件，最终摘要相符才能发布；HTML 附件与错误 HTML 页面也由长度/摘要区分。
- 第三方使用独立连接池、固定公开 Release 路径和服务域名、每服务全流生命周期并发 1。每个连接阶段 12 秒；等待空闲服务槽时允许任务取消。429/503 遵守 Retry-After 并短期冷却。
- 开关默认关闭，显式启用后保存在 settings。CLI `fallback [on|off]` 和代理通道页控制同一偏好。`--system-dns` 当次运行只走官方系统 DNS，不继承已保存的回退偏好。

## 已审查附件服务

| 项目 | 当前值 |
| --- | --- |
| ID / 名称 | gh-proxy / GH-Proxy |
| 端点 | https://gh-proxy.org/ |
| 转换 | 将原始公开 https://github.com/.../releases/download/... URL 接在端点之后，保留原始路径编码 |
| 本项目能力 | release_asset；未接入其元数据、私有仓库、Actions 或 Git 功能 |
| 默认状态 | 关闭；需显式启用 |
| 项目并发 / 上限 | 每服务 1 个响应流；沿用引擎 20 GiB 文件上限，不表示该大小已实测 |
| 使用政策 | [服务条款](https://gh-proxy.com/terms/)；[接口说明](https://gh-proxy.com/docs/github-accelerator) |
| 验证范围 | 公开开源附件、Range、主动中断/续传、完整小文件摘要、缺失资源状态、12 MB 资产的分段读取 |

运营方文档声明支持 Range 且没有人为文件大小上限；这属于服务声明。下面记录本次实际覆盖，不将声明当作已验证的完整大文件传输能力。服务无本项目提供的 SLA，未自动启用，也未把服务声明扩展为第三方摘要信任。

### 真实网络事实

本机系统 DNS 为 gh-proxy.org 返回 198.18.x.x fake-IP。按原有策略拒绝；使用独立临时状态中的显式公网候选完成测试，保留服务域名及普通 TLS 验证。候选来自当次公开 DNS 查询，未固化到应用和文档默认配置，未修改系统 DNS、Hosts、代理或证书。

| 样本 | 实际结果 |
| --- | --- |
| 官方网页降级 | 仅在测试 HTTP wrapper 注入 API 连接失败，其他请求通过生产 NetworkService。输入 JQLANG/JQ、jq-1.8.2，读取 29 个附件，jq-1.8.2.tar.gz 的页面摘要与官方已知摘要一致 |
| 附件完整与续传 | jq-1.8.2.tar.gz，1,959,950 字节；代理返回 200，读到 16,384 字节后主动关闭；重新请求 Range 返回 206，完成并校验 |
| SHA-256 | 71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af |
| 缺失附件 | does-not-exist-20261211.tar.gz 返回 HTTP 404，没有当作成功文件 |
| 较大资产分段 | neovim v0.11.5 / nvim-win64.zip，响应总长 12,246,893 字节；bytes=0-65535 返回 206、65536 字节，Content-Range 与长度一致。未宣称完整下载和摘要验证 |
| 首轮临时 curl 测试 | 一次尾段读取提前断流，未标记完整成功。随后生产网络层的独立续传验收通过 |

普通单元测试与 CI 不依赖公网。显式实测入口：

```powershell
$env:GHD_PAGE_LIVE = '1'
# 如本机需要候选，GHD_LIVE_CANDIDATES 使用主机到公网 IP 数组的 JSON。
go test ./tests -run TestLiveOfficialPageFallback -v -count=1
$env:GHD_RELAY_LIVE = '1'
# 如本机需要候选，GHD_RELAY_IPS 使用服务公网 IP 数组的 JSON。
go test ./internal/network -run TestLiveReviewedRelayResume -v -count=1
```

两个入口均使用独立临时状态。故障注入只存在于测试 client，不改变正式程序。没有执行任何下载文件。

## 规则实现参考

参考 DevSidecar 主仓库 tree `5e71fbdfb99a43a6d95f12c4a92f126959882a79` 的 .gitmodules，定位到 ds-core commit `8882b035d859d0f9769df8eeb5d18fdb0e59f85a`，核对 [proxy.js](https://github.com/Blue-Frontier/ds-core/blob/8882b035d859d0f9769df8eeb5d18fdb0e59f85a/mitmproxy/src/lib/interceptor/impl/req/proxy.js) 的目标 URL 构造、主机替换和 backup 顺序机制。本项目只用固定 host/path + 前缀 URL 构造和一个已审查服务，Go 独立实现；没有复制源码、加载远程规则、启动 MITM 或修改证书。

## 保留的边界

- 回退只支持已有可信 SHA-256 的公开 Release 附件；缺少摘要时继续官方路径，不增加未经验证第三方文件的确认/发布流程。
- 第三方元数据、任意服务导入和通用模板编辑尚未实现。当前单服务无需来源插件框架。
- 未完成完整大文件传输、多运营商对照、远端 CI 或跨平台发布验收。M3 的资源重解析、启动补清理、磁盘余量等仍按后续阶段推进。
