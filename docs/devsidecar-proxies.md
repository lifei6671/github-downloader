# DevSidecar 第三方下载通道融合

实施和核验日期：2026-12-11。当前仅处理应用内部公开 Release 附件，沿用官方优先和可信完整 SHA-256；元数据路径不变。

## 参考事实

本地参考项目 `F:\wx_lifeilin\github.com\dev-sidecar`，HEAD `5e71fbdfb99a43a6d95f12c4a92f126959882a79`。其 `vendor/ds-core` 子模块尚未检出，因此按 gitlink 的 `8882b035d859d0f9769df8eeb5d18fdb0e59f85a` 核对上游源码，没有修改参考项目。

- [核心配置](https://github.com/Blue-Frontier/ds-core/blob/8882b035d859d0f9769df8eeb5d18fdb0e59f85a/core/src/config/index.js)：GitHub 规则注入下载增强脚本。该版本的 GitHub 主要连接优化是 SNI 规则，不能将其直接等同于公开附件代理清单。
- [proxy.js](https://github.com/Blue-Frontier/ds-core/blob/8882b035d859d0f9769df8eeb5d18fdb0e59f85a/mitmproxy/src/lib/interceptor/impl/req/proxy.js)：原始请求身份与目标 URL 分离、proxy + backup、根据实际结果选择备用目标。
- [实际下载脚本](https://ds-official-config.bestar.de5.net/GithubEnhanced-High-Speed-Download.user.js)：当前标识 `2.6.41_3_20261010`，提供 GH-Proxy、CDN、EdgeOne、GHProxy.net 等入口。抓取内容 SHA-256：`b8ef4cc6bacc49ab140c7f05c0db7610bf0fb3f8a6bf7d420ea7833c4ddf6730`。远程内容可能变化，本应用不自动下载、执行或同步它。

核心与脚本分别声明 MPL-2.0、GPL-3.0。此次只核对机制并提取服务地址事实，Go 代码独立实现，没有复制代码或分发脚本；不接入系统代理、MITM、SNI 替换、证书关闭、通用规则或任意站点加速。

## 固定入口

| 顺序 | ID | 主机 | 运营方组 | 使用说明 |
| --- | --- | --- | --- | --- |
| 1 | gh-proxy | gh-proxy.org | gh-proxy | [GH-Proxy 条款](https://gh-proxy.com/terms/) |
| 2 | gh-proxy-cdn | cdn.gh-proxy.org | gh-proxy | 同上 |
| 3 | gh-proxy-edgeone | edgeone.gh-proxy.org | gh-proxy | 同上 |
| 4 | ghproxy-net | ghproxy.net | ghproxy-net | [公开使用页](https://ghproxy.net/) |

统一构造 `https://<host>/<原始公开 GitHub Release 附件 URL>`，保留路径编码。全部处于已有持久化 `attachment_fallback` 开关控制下，默认关闭。检测无需先启用自动回退，也不会改变该开关。

名称 CDN / EdgeOne 沿用参考脚本标签，不代表独立网络。当天公开 DNS 显示这两个入口最终解析到与主入口相同的一组地址，因此三个入口共用一个并发槽和运营方冷却。GHProxy.net 使用独立运营方组；没有公开可核验的 SLA 或固定大小/请求限额声明，不将未知限制写成无限制。沿用引擎 20 GiB 上限，但本轮只完整实测约 1.96 MB。

## 已实现策略

- 健康官方请求不访问第三方。官方 401/403/404/429 不触发回退；网络/传输故障或既定可重试服务错误才可尝试第三方。
- 固定顺序尝试可用入口。一个入口完整读完后，本进程优先复用它；普通响应头不代表完整性。原始官方 URL 仍是任务身份，任务只持久化实际来源 ID。
- 节点连接或响应体失败时短期冷却一分钟，跳过刚刚失败的节点；第三方资源 404 只拒绝该入口，不冷却整个服务。401/403/429/503 冷却同运营方全部入口，遵守 Retry-After；可以继续独立运营方，不轮换同组入口绕过限制。
- 每运营方一个响应流，从请求到 Body.Close 持有槽；官方与第三方独立连接池。每个入口至多尝试一次，官方和四个第三方建立连接阶段各最多 12 秒（合计至多 60 秒），受调用方剩余预算约束。优先尝试空闲运营方；全部繁忙时按调用方 context 排队，排队不消耗建立连接计时；返回响应头后停止建立连接计时，正常大文件不会被该计时截断。调用方取消会停止排队和后续请求。
- 响应体故障由下载器保存安全检查点，并将失败来源交给下一请求；网络层不在已交付响应中静默拼接内容。跨源续传仍须可信完整摘要，错误摘要绝不发布。
- 显式检测只读取固定 jq 样本的 16 KiB，要求 206、准确 Content-Range、长度及已核对的分段摘要。界面显示“分段可读”，不显示全文件校验成功；真实下载仍校验全文件。

没有新增源配置表、动态脚本引擎、远程更新器或竞速请求。入口为编译期清单，状态和冷却为进程内短期数据。

## 使用

代理通道页展示每个入口的实际响应、失败、分段检测结果和冷却截止时间；检测按钮明确针对一个入口，使用说明按运营方打开。

```powershell
build/github-downloader-cli.exe fallback
build/github-downloader-cli.exe fallback on
build/github-downloader-cli.exe relay-test ghproxy-net
build/github-downloader-cli.exe fallback off
```

`fallback` JSON 保留原有顶层字段并增加 `sources`。`--system-dns` 下载对照模式不继承已保存回退开关；显式 `relay-test` 是单独的用户检测操作。GUI 和 CLI 共用数据目录时需先关闭 GUI；也可用 `--data-dir` 独立状态。

本机 DNS 返回 fake-IP，真实测试使用当次公开 DNS 取得的公网候选，只写入测试临时状态，保持域名、Host、TLS 校验。没有固化公网 IP、改变系统 DNS/Hosts/代理或把 fake-IP 当公网地址接受。

## 实际验证

`TestLiveReviewedRelayResume` 在显式环境变量开启后对四个入口分别测试，屏蔽其他入口，防止某入口失败却借用其他来源冒充通过。各入口均完成：

1. 显式 Range 分段检测。
2. jq-1.8.2.tar.gz 初始 200，读取 16,384 字节后主动关闭。
3. 从同一入口 Range 206 恢复到 1,959,950 字节。
4. 全文件 SHA-256 `71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af` 匹配。
5. 不存在的附件返回 404。

四个子测试全部通过，总耗时约 60 秒；这不是多运营商或长期速度对比。自动测试另覆盖有序回退、完整传输后优选、分组 Retry-After、取消不继续发请求、响应体生命周期、坏分段拒绝、下载器跨入口安全断点/来源传播，以及 UI 显式检测不改变授权。

重现实测（普通测试默认不联网）：

```powershell
$env:GHD_RELAY_LIVE = '1'
# 如有需要，GHD_RELAY_CANDIDATES 是主机到当次公网 IP 数组的 JSON，候选只进入临时状态。
go test ./internal/network -run TestLiveReviewedRelayResume -count=1 -v
```

CLI 的一次单项实测遇到响应头超时，返回失败并记录入口冷却，没有冒充可用。四入口完整测试通过不代表每次请求都会成功。

未执行下载文件；未验证完整大文件、多运营商、远端 CI 或跨平台发布。
