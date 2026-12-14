![MonashMate 校园时光界面，Clayton 校区的十亿楼、办事指南和周计划](docs/screenshots/concept/clayton.png)

# MonashMate

**面向 Monash 学生的校园政策问答平台。** 学生可以查询选课、作业延期和成绩单申请要求，逐句核对出处。后端用 Go 和 CloudWeGo Eino 编排检索增强生成（RAG），在作答前核对访问权限、政策版本和有效期。

[English](README.md) · [体验](#学生体验) · [架构](#项目架构) · [引用验证](#引用验证) · [运行](#本地运行) · [截图](#运行截图)

## 学生体验

> 研究生阶段评审该怎么准备？

一条回答引用了两份文件。点击第一条引用，可以核对研究生手册中与导师确认评审日期的要求。点击第二条，能看到如何准备进度报告和下一阶段研究计划。

[![研究生阶段评审问答，右侧高亮研究生手册中的对应原句](docs/screenshots/campus/research-sources.png)](docs/screenshots/campus/research-sources.png)

- **接着问。** 从历史会话回到上次的话题，继续追问办理条件、材料和时间。
- **核对原文。** 桌面端并排展示回答和来源，手机端从底部展开。原文与回答逐字匹配时会高亮，转述则保留完整摘录供核对。
- **发现疑点。** 学生可查看核验详情并提交反馈。证据不足时，系统可以请求补充信息、限定回答范围或转交人工复核。

## 项目架构

**Next.js / React** 提供学生端和管理端。**Go / Gin** 统一校验身份与权限，将请求分发到问答、资料发布和反馈复核三个分支。

```mermaid
flowchart LR
    Web["Next.js<br/>学生端与管理端"] --> API["Go / Gin<br/>身份与权限"] --> Graph["Eino Graph<br/>意图与路由"]
    Graph --> Retrieval["跨部门并发检索<br/>Elasticsearch"] --> Facts["MySQL<br/>校验范围与版本"] --> Answer["生成与核查<br/>带引用的回答"]
    Graph --> Memory["会话与记忆<br/>Redis + MySQL"] --> Answer
    API --> Ingest["资料发布<br/>Python + Go"] --> Outbox["MySQL 事务<br/>版本、片段与事件"] --> Index["Redis Streams<br/>异步索引"] --> Activate["核对索引<br/>激活新版本"]
    API --> Review["反馈与复核<br/>执行记录"] --> Replay["用例回放<br/>比较候选策略"] --> Gate["发布回归<br/>人工审核"]

    classDef entry fill:#1d4ed8,stroke:#1e40af,color:#ffffff
    classDef chat fill:#edf4ff,stroke:#6595df,color:#153d76
    classDef publish fill:#eaf8f4,stroke:#53a495,color:#135b54
    classDef review fill:#fff6e7,stroke:#d89f4d,color:#754212
    class Web,API entry
    class Graph,Retrieval,Facts,Memory,Answer chat
    class Ingest,Outbox,Index,Activate publish
    class Review,Replay,Gate review
```

[放大架构图](docs/images/campus-workflows.zh-CN.svg) · [API 路由](internal/transport/http/router.go) · [Eino 编排](internal/campus/graph/graph.go) · [引用面板](frontend/src/components/Sources.tsx)

### 一次提问如何得到带引用的回答

1. **路由与并发。** `POST /api/v1/chat` 重新读取用户状态和授权范围。CloudWeGo Eino 并行读取会话记忆、执行[部门检索任务](internal/campus/department/fanout.go)。部门任务共享总时限，并各自设置执行时限和工具调用上限。
2. **混合检索。** 每个部门在 Elasticsearch 里先做 BM25 关键词检索，再做向量检索。[两路各取最多 20 个片段](configs/config.json)，按片段 ID 做倒数排名融合（RRF），保留前 30 个候选。
3. **核验来源。** [MySQL 批量查询](internal/campus/fact/mysql_store.go)核对所属部门、激活版本和生效区间。通过核验的片段才进入[可选重排](internal/campus/retrieval/service.go)，每次检索最多返回 5 条。[证据处理](internal/campus/evidence/processor.go)逐条检查正文哈希，再合并重复片段。
4. **生成与核查。** [上下文组装](internal/campus/context/assembler.go)合并本轮证据、Redis 会话主题和 MySQL 长期记忆。生成后，[核查模块](internal/campus/graph/verify.go)检查引用是否有效、问题是否得到覆盖，以及来源之间是否存在冲突。

### 资料发布与质量控制

| 场景 | 设计与保障 |
| --- | --- |
| 更新政策时保持资料可查 | Python 解析文档，Go 分块。MySQL 在同一事务中保存版本、片段和发布事件。[索引进程](internal/campus/publishing/processor.go)从 Redis Streams 取出任务，核对索引中的片段数量和 ID 后才激活新版本。写入失败时，现行版本在有效期内仍可查询。 |
| 验证策略变更 | 审核人从反馈创建[回放用例](internal/campus/learning/replay.go)，定义预期结论和必需来源。[11 个回归用例](testdata/eval/campus_release_v2.json)覆盖七个部门、追问、跨部门、澄清与权限拒绝。候选策略需全量通过、有改进且无退化，才可提交[人工审核](internal/campus/learning/release_regression.go)。 |

## 引用验证

**如果两路检索都把已归档的政策排在第一位，学生会看到哪一版？**

在[工作坊报名测试](internal/transport/http/handler/campus_citation_test.go)中，版本校验排除了排名第一的归档文件。接口只返回当前有效的 2026 年指南，并保留原文片段索引 `7`。

[![报名问答只引用有效的 2026 年指南，右侧原文片段显示 Section 7](docs/screenshots/campus/workshop.png)](docs/screenshots/campus/workshop.png)

回答中的 `1` 是本次回答的第一条引用。右侧的 `Section #7` 是文件中的片段索引。有章节路径时，界面优先显示章节路径。图中的“三天”来自合成测试资料。

在仓库根目录运行这条测试即可复现。测试使用本地样本模拟搜索、向量和存储服务，无需模型密钥。

```bash
go test -p 2 -count=1 -v -run '^TestCampusChatVerifiedCitationRoundTrip$' \
  ./internal/transport/http/handler
```

相关测试覆盖[跨年与权限边界](internal/campus/evidence/validation_scope_test.go)、[超时和取消](internal/campus/retrieval/budget_test.go)以及[索引失败时阻止激活](internal/campus/publishing/publishing_test.go)。

## 本地运行

完整运行环境需要 Go 1.23+、Node.js 24、Python 3、MySQL、Redis、Elasticsearch，以及可用的向量和生成模型。

<details>
<summary>配置服务并启动 API、索引进程和网页</summary>

1. 根据[运行手册](docs/migration/monashmate-preview-release.md)准备独立的数据库、迁移和索引，安装 [Python 解析依赖](workers/parser-python/README.md)，准备测试账号与[校园指南](testdata/monash-preview-en/README.md)。
2. 参考[配置文件](configs/config.json)和[环境变量](.env.example)，设置 `WATCHOPS_CAMPUS_RELEASE_MODE=campus`、`WATCHOPS_CAMPUS_KILL_SWITCH=false`，配置身份认证、存储和模型。启用外部重排时需提供对应凭据。密钥保存在本地，外部模型调用可能产生费用。
3. 将命令中的示例路径替换成本机配置文件，在仓库根目录打开三个终端。API 和索引进程使用同一份配置与环境变量。

**终端一 · Go API**

```bash
WATCHOPS_SERVER_ADDRESS=127.0.0.1:8085 go run ./cmd/server -config /path/to/local-campus.json
```

**终端二 · 索引进程**

```bash
go run ./cmd/index-worker -config /path/to/local-campus.json
```

**终端三 · 网页**

```bash
cd frontend
npm ci
BACKEND_URL=http://127.0.0.1:8085 NEXT_PUBLIC_MONASHMATE_DEMO=true \
  npm run dev -- --hostname 127.0.0.1 --port 3005
```

打开[本地学生端](http://127.0.0.1:3005/)。登录页的示例账号按钮仅填充表单，账号需由后端验证。`student` 用于问答，`jwc_admin` 管理授权部门的资料，`admin` 负责全校资料与审核。

[`/readyz`](http://127.0.0.1:8085/readyz) 检查运行依赖。[`/releasez`](http://127.0.0.1:8085/releasez) 还会检查真实模型评测报告。

</details>

[持续集成](.github/workflows/verify.yml) · [可靠性检查](docs/migration/monashmate-preview-release.md#reliability-update) · [Apache 2.0 许可证](LICENSE)

## 运行截图

### 登录与学生问答

| 选择身份 | 开始提问 |
| :---: | :---: |
| [![登录页和三种账号角色](docs/screenshots/campus/sign-in.png)](docs/screenshots/campus/sign-in.png) | [![学生问答首页、历史会话和常用问题](docs/screenshots/campus/chat-home.png)](docs/screenshots/campus/chat-home.png) |

### 移动端

学生可以从底部打开原文。遇到慢请求时，可以停止等待或在 30 秒超时后重试。切换会话后，迟到的回复不会写入新对话。

| 原文定位 | 资料不足 | 超时重试 |
| :---: | :---: | :---: |
| [![手机端原文摘录](docs/screenshots/campus/mobile-source.png)](docs/screenshots/campus/mobile-source.png) | [![缺少资料时提示复核](docs/screenshots/campus/mobile-review.png)](docs/screenshots/campus/mobile-review.png) | [![请求超时后的重试按钮](docs/screenshots/campus/mobile-timeout.png)](docs/screenshots/campus/mobile-timeout.png) |

*问答截图使用本地合成资料和模拟登录，手机视图由 Chrome 模拟。*

### 校园时光

封面和下图展示「校园时光」独立前端。学生可以用关键词搜索 8 份双语指南、收藏办事清单、安排一周计划，也可以在专注计时期间混合多种环境声。此界面使用本地指南和示例课表，未连接 Go 问答服务。

| 弗林德斯街车站 · 黄昏 | 大洋路灯塔 · 夜色 |
| :---: | :---: |
| [![黄昏时的学生首页](docs/screenshots/concept/flinders-dusk.png)](docs/screenshots/concept/flinders-dusk.png) | [![夜色中的学生首页](docs/screenshots/concept/lighthouse-night.png)](docs/screenshots/concept/lighthouse-night.png) |
| **延期申请与办事清单** | **专注计时与环境声** |
| [![延期申请指南和校方出处](docs/screenshots/concept/guide.png)](docs/screenshots/concept/guide.png) | [![专注时钟和环境声混音器](docs/screenshots/concept/focus.png)](docs/screenshots/concept/focus.png) |
