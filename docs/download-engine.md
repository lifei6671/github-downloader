# 自研附件下载模块

## 1. 职责及范围

下载模块是 GitHub 网络优化服务的文件传输使用方。首版采用 Go 标准库，自研单流、HTTP Range 续传、暂停恢复、重试和文件校验。官方 IP 优选与第三方回退由共享 NetworkService 管理，不重复实现网络决策。

| 优先级 | 能力 |
| --- | --- |
| P0 | 单流下载、可靠续传、任务持久化、来源切换与文件校验 |
| P1 | 单源多连接、带宽限制与队列增强 |
| P2 | 多源动态并行，仅在独立实验确认收益与安全后启用 |

核心产品验收不依赖多源分块。自研的目的在于控制请求路由、资源身份、恢复与错误处理；以较小实现范围降低维护负担。

## 2. 接口及调用关系

```go
type Engine interface {
    Enqueue(ctx context.Context, req Request) (TaskID, error)
    Pause(ctx context.Context, id TaskID) error
    Resume(ctx context.Context, id TaskID) error
    Retry(ctx context.Context, id TaskID) error
    Cancel(ctx context.Context, id TaskID) error
    Snapshot(ctx context.Context, id TaskID) (Snapshot, error)
    Shutdown(ctx context.Context) error
}

type ResourceResolver interface {
    Resolve(ctx context.Context, resource Resource) (ResolvedResource, error)
}
```

启动时注入 NetworkService、ResourceResolver 与 CheckpointStore。ResourceResolver 获取可信资源身份及规范原始 URL；NetworkService 负责官方连接、重定向和第三方端点。临时签名 URL 过期时，从原始 URL 发起新请求，必要时调用 ResourceResolver 确认身份，不持久化签名地址。

Enqueue 的 context 只控制入队，长期任务使用引擎管理的 context。Pause/Cancel 等待工作协程退出；UI 通过快照或有界事件订阅获知状态。下载模块独立于 MyGo 及 GitHub 具体 API 类型。

## 3. 传输策略

1. 取得规范 URL，尽力获取官方 Asset ID、大小、更新时间及可信摘要。
2. 调用 NetworkService，优先使用官方连接优化路径获取附件。
3. 单工作协程顺序写入任务代次临时文件；定期提交连续前缀检查点。
4. 网络中断时在安全断点重新请求；路由层优先切换官方候选，再按政策回退第三方。
5. 完成后校验长度、摘要，安全发布最终文件。

同一官方域名的不同 IP 是不同网络路径，不是不同资源发布者。只要资源验证器或可信摘要证明身份一致，允许安全续传；不因 IP 变化机械丢弃进度。

当前已接入的回退仅支持已有可信 SHA-256 的附件，传输层通过来源感知的 DoAsset 扩展返回来源 ID；普通 HTTP 客户端仍可执行单源直接传输。响应体读取失败单独分类，磁盘写入失败不作为切换到第三方的依据。

跨官方/第三方信任域或不同第三方来源续传，需要可信全文件摘要且大小、身份相容；否则创建新代次从头下载。缺少可信摘要的第三方文件须明确确认来源风险；同尺寸旧文件及篡改可能不可检测。即使本地 SHA-256 正常，也不显示官方验证成功。

## 4. HTTP 与断点续传

通过共享网络服务获取响应流；下载模块持有响应体关闭责任。传输空闲超时应适用于没有收到有效数据的情况，而不是以固定总时长终止正常大文件。

- 请求 Range: bytes=start-end 或 bytes=start-，内部统一使用半开区间 [start,end)。
- 使用 Accept-Encoding: identity，并禁用下载 transport 自动压缩；拒绝非 identity 的分块响应。
- 校验 206、Content-Range 起止、总长度及真实响应字节数。200 忽略 Range 时不得按续传偏移写入，须按资源身份决定完整重下。
- HEAD、Accept-Ranges、Content-Length 只是提示；真实 GET/Range 响应决定能力。416 需重新确认资源长度与身份，不能直接认定完成。
- 同一来源优先使用强 ETag 作为 If-Range 验证器，日期仅在符合 HTTP 语义时使用。既无可信摘要、也无可靠同源验证器时，断点恢复应从头下载。
- 拒绝错误网页、异常编码、提前 EOF 和超出预期长度的响应。未知大小采用单流并执行文件上限、磁盘余量检查。
- 429/403 限流、权限错误按网络策略处理；不轮换地址或第三方绕过政策。

## 5. 任务生命周期

```mermaid
stateDiagram-v2
    [*] --> Queued
    Queued --> Resolving
    Resolving --> Downloading
    Downloading --> Refreshing: 临时地址失效
    Refreshing --> Downloading: 身份不变
    Downloading --> Invalidating: 资源变化或不安全跨源
    Refreshing --> Invalidating: 身份变化
    Invalidating --> Resolving: 新代次
    Downloading --> Pausing
    Pausing --> Paused
    Paused --> Downloading: 身份和端点仍有效
    Paused --> Resolving: 需要重新确认
    Downloading --> Verifying
    Verifying --> Finalizing
    Finalizing --> Completed
    Verifying --> Invalidating: 校验失败并隔离
    Resolving --> Failed
    Downloading --> Failed
    Refreshing --> Failed
    Invalidating --> Failed
    Finalizing --> Failed
    Failed --> Recovering: retry
    Recovering --> Paused: 安全恢复断点
    Recovering --> Resolving: 需要重新解析
    Recovering --> Verifying: 文件已完整
    Recovering --> Finalizing: 待发布
    Downloading --> Canceling
    Paused --> Canceling
    Canceling --> Canceled
```

图为行为阶段，所有非终态的暂停、取消、失败及重启由一个任务控制器序列化；不为每个过渡阶段创建独立组件、后台服务或持久化工作流。解析/刷新期间暂停回到 Paused，验证期间取消或暂停需等待工作停止，恢复时全量重算摘要。校验失败进入 Invalidating，确保该代次不可发布后进入 Failed，由显式 Retry 建立新代次。最终发布是短临界区，进入前可取消，进入后以发布结果为准。

进程启动将持久化的活动任务置为 Recovering，协调文件、检查点和待发布记录；已暂停任务保持暂停。默认恢复到 Paused，由用户继续；已记录待发布的任务仅在核验后补记完成。取消中的任务完成清理，不恢复下载。

## 6. 检查点与一致性

每个任务代次独占一个临时文件，名称包含任务 ID 与 generation。首版采用单工作协程顺序写入，每个任务只保存一条当前检查点：generation、committed_offset、prefix_sha256、来源身份及验证器。其中 committed_offset 表示连续前缀 [0, committed_offset)，prefix_sha256 为该前缀的本地 SHA-256，不作为官方真实性证明。下载时增量计算摘要，约 2 秒且有新数据时提交一次；暂停退出时强制提交。没有固定分块表、稀疏区间或分块级重试。

提交由写入协程串行执行：暂停继续写入 → 对当前偏移和前缀摘要取一致快照 → 文件 Sync → SQLite 事务更新同一条检查点 → 继续写入及发布持久化进度。文件先于数据库持久化；失败不得推进已提交偏移，未提交尾部允许重下。任务进度不能从临时文件长度推断。

异常恢复先读取检查点；文件长度不足 committed_offset、前缀摘要不匹配或资源身份不满足第 3/4 节续传条件时，建立新代次从头下载，不尝试修补未知坏块。有效时回读并验证 [0, committed_offset)，截断多余尾部，再从 committed_offset 请求续传；恢复回读同时重建增量哈希状态。恢复检查是 O(已提交字节) 磁盘 IO，显示恢复状态并支持取消。干净暂停后的短时继续可在文件身份和检查点可信条件下走快速路径。最终校验仍全量执行。

## 7. 资源失效与清理

停止旧代次工作并等待文件句柄释放；在一个 SQLite 事务中递增任务 generation、更新临时路径和资源身份，并将检查点重置为空前缀。新代次使用全新临时文件。旧工作结果携带 generation，拒绝过期提交；首版单工作协程无需额外 attempt 调度系统。

代次切换后直接删除本任务旧临时文件，失败记录诊断，启动恢复时补清理；不建立历史代次表或常驻清理服务。只处理已知任务目录下、任务 ID 及代次可确认归属的临时文件，不扫描清理任意下载文件。数据库已切换而新文件尚未创建时，可在空检查点下重新创建；非空检查点缺失文件时按恢复失败建立新代次。

校验失败记录诊断和来源，并标记 Failed，使该代次不可发布；用户显式重试时建立新代次，优先官方单源。待发布文件保留到发布恢复核验完成，不能按旧临时文件清理。取消任务清理失败时保持可识别记录供启动补清理，不误报文件已经删除。不得删除用户最终文件或其他任务文件。

## 8. 完整性及发布

确保文件完整覆盖预期范围，停止写入并 Sync，流式计算 SHA-256 与长度。只有可信官方摘要匹配才显示官方完整性已验证。未提供可信摘要时记录本地摘要及来源并显示未获官方验证。校验失败不发布，不凭整文件摘要猜测哪个分块错误。

持久化待发布状态、最终路径、已校验文件的长度和本地全文件摘要后，在同一文件系统安全地不覆盖发布，再提交 Completed。恢复待发布任务时核对临时文件或最终文件与记录的长度和摘要；只有能够确认发布成功才补记完成，冲突或不明确状态不自动覆盖。本地发布摘要只用于恢复一致性，官方验证状态仍取决于可信摘要。剔除路径分隔符、控制字符、保留文件名，防止路径穿越与符号链接风险；不自动执行附件。

## 9. 初始预算与限制

P0 默认单任务单流，最多 3 个活动下载任务；全局在途网络请求建议 8 个（包含探测），共享网络预算优先。传输空闲超时 15 秒；有限重试、指数退避及抖动。持续收到有效数据时不因低速自动切源。建议默认单文件上限 20 GiB（用户可在支持范围内调整），未知长度逐步检查，磁盘空间保留至少 256 MiB 或用户更严格设置；参数在 M1/M2 测试后确定。P1 限速采用共享令牌桶或等效整形器，所有网络下载字节计入；已启用任务、源、主机、全局及服务政策限额取最严格值，不提前建设多层调度框架。

## 10. 后续并行实验

单源多连接和多源并行均不得阻碍网络优化首版发布。若引入并行，须使用不重叠区间、单一写入所有者、attempt ID 和代次隔离，先完成故障及篡改测试。多源模式仅在拥有可信摘要且官方路径已不满足质量目标、第三方政策允许时评估；默认不开启。在配对样本中相对可靠单源模式取得稳定端到端收益且额外流量可控，才考虑启用。不得将多源带宽简单相加作为实际性能保证。
