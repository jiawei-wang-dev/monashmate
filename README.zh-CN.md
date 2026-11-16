# MonashMate 校园行政助手

[English](README.md) | 简体中文

**面向校园行政问答，引用制度前先核对部门权限和当前有效版本。**

`Go` · `Gin` · `CloudWeGo Eino` · `MySQL` · `Elasticsearch` · `Redis Streams` · `Next.js`

[架构设计](#架构设计) · [快速启动](#快速启动) · [核心流程](#核心流程) · [功能演示](#功能演示) · [代码导航](#代码导航)

## 核心能力

| 工程问题 | MonashMate 的处理方式 |
| --- | --- |
| 搜索结果看起来相关，却可能已过期或超出用户权限。 | Elasticsearch 先按部门召回，MySQL 再核对部门、版本和有效时间，通过后才允许候选进入证据。 |
| 新制度在向量生成或索引写入时可能失败。 | 待发布版本、片段和 Outbox 同事务保存。索引校验通过后再激活新版，发布期间继续使用仍有效的旧版。 |
| 跨部门问题容易被响应最慢的部门拖住。 | 并发执行部门任务，为各部门设置时间和工具预算。全局流程根据已有证据决定完整回答、有限回答或转人工。 |
| 单条问答变好，其他场景可能退化。 | 用诊断回放定位问题，再跑版本化发布回归。至少改善一例，且无回归和权限泄漏，才具备人工审核资格。 |

## 架构设计

校园问答常见的错误包括引用过期制度、检索到其他部门的材料，以及把只覆盖一部分问题的证据写成完整结论。MonashMate 将这些风险分别交给路由、事实校验和回答验证处理。

```mermaid
flowchart LR
    UI["Next.js 前端"] --> API["Go / Gin API"]
    API --> Intent["Eino Graph：意图识别和部门路由"]
    Intent --> Memory["会话焦点和记忆"]
    Intent --> Dept["并行执行部门任务"]
    Dept --> ES["共享 Elasticsearch 索引"]
    Dept --> SQL["MySQL 制度事实层"]
    Memory --> Context["上下文组装"]
    Dept --> Context
    Context --> Verify["生成、验证和整理答案"]
    Verify --> Result["带引用的回答、澄清或转人工"]
```

## 快速启动

本仓库包含 Go 后端和 `frontend/` 下的 Next.js 前端。完整体验需要准备本地测试 MySQL、Redis、Elasticsearch、Python 解析环境、模型凭证、演示账号和政策数据。环境变量见 [示例配置](.env.example)，存储与发布流程见 [预览和发布手册](docs/migration/monashmate-preview-release.md)。

在配置完成后，分别启动 API 和发布进程：

```bash
WATCHOPS_SERVER_ADDRESS=127.0.0.1:8085 go run ./cmd/server -config /path/to/local-campus.json
go run ./cmd/index-worker -config /path/to/local-campus.json
```

从仓库根目录启动前端开发服务器：

```bash
cd frontend
npm ci
BACKEND_URL=http://127.0.0.1:8085 NEXT_PUBLIC_MONASHMATE_DEMO=true npm run dev -- --hostname 127.0.0.1 --port 3005
```

访问 [本地预览](http://127.0.0.1:3005/)。

![MonashMate 登录页与三个演示账号入口](docs/screenshots/sign-in.png)

在本地演示模式下，点击学生、部门管理员或系统管理员的账号卡片，即可一键填入登录表单，再点击 **Sign in**。

## 核心流程

### 问答与验证

1. 识别意图，并在用户权限范围内确定需要执行的部门。信息不足时先澄清。
2. 在部门范围内执行 BM25 和向量检索。BM25 擅长匹配制度名、数字和条款编号，向量检索帮助找回语义相近的表述。RRF 融合两路排名，配置允许时可追加重排。
3. MySQL 校验候选制度的部门和当前有效性。全局 Graph 汇总证据并生成答案，验证引用和问题覆盖度。证据不足时可提供有限回答或转人工。

### 制度版本发布

```mermaid
flowchart LR
    Upload["上传政策"] --> Parse["Python 解析与 Go 切分"]
    Parse --> Write["MySQL 同事务写入待发布版本、片段和 Outbox"]
    Write --> Stream["Redis Stream"]
    Stream --> Index["生成向量、写入 ES 并校验"]
    Index --> Activate["MySQL 事务激活新版"]
```

待发布版本、片段和 Outbox 事件一起提交，后台发布进程完成索引写入和校验后才申请激活。激活事务同时检查生效和过期时间，并切换当前版本。新版发布失败时，原来仍然有效的版本可以继续服务。

### 反馈、回放与策略审核

Business Trace 记录一次问答的执行和证据决策。反馈可按意图、检索、知识或回答生成问题归因。管理员可以从反馈建立回放，修订正确预期，并对比两套策略的结果。

可选自动化目前聚合单个部门重复出现的回答生成问题，创建回放草稿和预定义的证据摘录候选。案例经人工确认后可自动运行诊断对比。正式发布审核还要求通过版本化回归套件，覆盖七个部门、追问、跨部门、澄清和越权拒绝，且无回归、无权限泄漏，并至少改善一例。审批会生成发布审核记录，策略切换仍需后续发布决策。当前自动化范围限于预定义候选。

### 混合检索的执行顺序

当前 Campus 服务依次执行 BM25 和查询向量检索，两路都带部门过滤。RRF 按片段 ID 合并两路结果，对每路出现的位置累加 `1 / (k + rank)`。这种融合只使用名次，因此无需直接比较量纲不同的 BM25 和向量分数。仓库配置的两路候选上限均为 20，RRF 的 `k` 为 60，最终最多返回 5 条。

融合后，服务批量回查 MySQL，丢弃无效候选，并用 MySQL 的正文和元数据替换搜索索引中的内容。配置启用重排时，重排器只接收这一批已校验候选。向量请求失败或维度不符会使本次检索报错。检索表现可参照受控语料的历史评测及其适用范围。 [检索实现](internal/campus/retrieval/service.go) · [默认配置](configs/config.json) · [受控评测报告](docs/migration/gate-11a6-post-parser-retrieval-evaluation.md)

## 功能演示

### 学生问答

支持查看历史会话、展开政策摘录和官方链接，以及提交回答反馈。

![学生问答与展开的政策引用](docs/screenshots/student-chat.jpg)

### 知识库

按部门浏览政策，支持标题、文件名和发布状态筛选。列表分别展示当前生效版本和最新提交，点击即可查看版本历史或提交新版。

[![知识库按七个部门展示 36 份当前生效政策](docs/screenshots/knowledge-library.jpg)](docs/screenshots/knowledge-library.jpg)

点击图片查看完整列表。

### 审核队列

系统管理员可以按待审核、待解决和已关闭筛选案例，打开详情查看问题、执行记录和证据，再作出审核决定。

![审核队列中的待解决案例](docs/screenshots/review-queue.jpg)

### 质量改进

管理员可以从反馈创建回放、指定预期结果和必需来源，并比较当前策略与候选策略的表现。

![质量改进工作台中的反馈、回放和候选策略](docs/screenshots/quality-improvement.jpg)

| 本地预览账号 | 可体验的功能 |
| --- | --- |
| `student` | 校园问答、政策引用、历史会话、偏好管理和反馈 |
| `jwc_admin` | 在授权部门范围内管理政策、上传文档和维护版本 |
| `admin` | 管理全校知识库、审核问答、运行质量评估和查看系统概况 |

截图来自本地运行的系统。管理员共用的知识库只展示一次。当前端启用演示模式且后端已预置账号时，登录页可一键填入演示账号。

## 评测与可观测性

- `/readyz` 检查运行依赖是否就绪，`/releasez` 另查真实模型评测证据。
- 存储发布检查逐条核对 MySQL 当前有效片段与 ES 索引中的部门、文档、版本、片段 ID 和内容哈希。
- Prometheus 指标、业务 Trace、回放及集成测试用于排查执行和发布失败，并复验权限边界。

部门 Agent 在同一 Go 进程内执行，按任务隔离范围和预算。发布回归采用仓库内版本化用例，受控检索评测另有独立报告。自动学习当前使用预定义证据摘录候选，候选通过回归后进入人工审核。 [正式回归用例](testdata/eval/campus_release_v2.json) · [自动学习实现](internal/campus/portal/automation.go)

## 代码导航

| 功能 | 当前实现与设计取舍 | 代码入口 |
| --- | --- | --- |
| 登录与部门授权 | 登录时用 bcrypt 校验密码并签发 HMAC 签名令牌。后续请求验签后重新读取用户状态和权限范围，使禁用账号、撤销部门权限能影响下一次请求。前端菜单按角色展示，服务端独立检查权限。 | [鉴权服务](internal/campus/auth/service.go) · [HTTP 路由](internal/transport/http/router.go) |
| 跨部门问答 | 全局 Graph 按范围构造部门任务，通过并发上限和整体期限控制扇出。部门执行器有自己的超时和工具预算，支持 ReAct；全局流程汇总证据并决定回答、澄清或转人工。 | [Graph](internal/campus/graph/graph.go) · [部门调度](internal/campus/department/fanout.go) · [部门执行](internal/campus/department/runner.go) |
| 知识库与索引发布 | 文档、版本、片段分别建模。异步发布进程消费 Redis Stream，写入后校验片段数量和 ID，再请求激活。消费组可认领超时未确认消息，失败重试耗尽后进入死信队列。 | [入库](internal/campus/ingestion/service.go) · [发布处理](internal/campus/publishing/processor.go) · [消费与重试](internal/campus/publishing/worker.go) |
| 会话、证据与验证 | Redis 会话焦点辅助追问，MySQL 记忆补充背景。上下文组装记录取舍，最终引用取自证据白名单。验证器检查主张、引用、覆盖与冲突，并可走受控的重新生成分支。 | [会话存储](internal/campus/session/redis_store.go) · [上下文](internal/campus/context/assembler.go) · [验证](internal/campus/graph/verify.go) |
| 审核队列与质量改进 | 单条问答审核保存处理状态。策略回放另行保存预期、结果与评审决定。正式发布回归必须覆盖完整套件，避免单条案例通过就获得发布资格。 | [人工复核](internal/campus/learning/hitl.go) · [回放](internal/campus/learning/replay.go) · [发布门槛](internal/campus/learning/release_regression.go) |

## 可靠性验收

当前前端使用 Next.js 16 和 React 19。GitHub Actions 检查 Go 测试与竞态、前端构建和依赖审计、容器镜像，以及隔离的 MySQL/Redis 行为。[发布手册](docs/migration/monashmate-preview-release.md#reliability-update)说明了 0011 迁移、持久化回归任务、模型评测报告和入口限流。

聊天历史按配置的 Redis 保存期限保留，每个会话上限 2,000 条消息，前端支持分页加载。回放可以指定必需短语和禁止结论，后台未采集的指标明确显示“未统计”。

## 相关资料

- [英文校园政策预览资料](testdata/monash-preview-en/README.md)
- [正式回归用例](testdata/eval/campus_release_v2.json)
- [旧版 WatchOps-Lite 排障运行时中文文档](README_CN.md)
- [许可证](LICENSE)
