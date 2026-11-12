# MonashMate 管理端首轮流程契约

本契约只覆盖部门制度版本治理和校级人工复核追溯。所有接口使用现有 `/api/v1` 成功/错误信封及 Campus Bearer 认证。

## 部门制度版本治理

| 操作 | 接口 | 权限 | 行为 |
| --- | --- | --- | --- |
| 查询文档 | `GET /api/v1/documents?dept_id=...` | 部门或系统管理员 | 部门管理员只取得授权部门的文档摘要。摘要中的 version/status 是最新提交版本；effective_version 是后端按当前时间确认的有效版本号，暂无有效版本时为 null。 |
| 查询版本历史 | `GET /api/v1/documents/{id}/versions` | 文档所属部门管理员或系统管理员 | 按提交时间倒序返回版本 ID、版本号、状态、原文件名、生效时间、失效时间及替代关系。前端从 `status=active` 判断当前生效版本。 |
| 上传新文档 | `POST /api/v1/documents/upload`，multipart `file`、`dept_id` | 部门或系统管理员 | 创建逻辑文档及 `1.0` 待发布版本，返回 `job_id`。 |
| 上传新版本 | `POST /api/v1/documents/upload`，multipart `file`、`dept_id`、`document_id`、`version` | 文档所属部门管理员或系统管理员 | 原文档下创建待发布版本；版本号不得与已有版本重复。当前生效版本作为 `supersedes_version_id`。 |
| 查询作业 | `GET /api/v1/documents/jobs/{job_id}` | 作业所属部门管理员或系统管理员 | 查询异步索引与激活状态。旧生效版本在新版本完成激活前继续可用。 |

版本创建使用已有 Fact Plane 事务写入 Version、Chunk、Outbox；激活由现有发布链处理。管理页面不得把最新 `pending` 版本标成当前生效版本。

## 校级人工复核追溯

| 操作 | 接口 | 权限 | 行为 |
| --- | --- | --- | --- |
| 查询复核案例 | `GET /api/v1/admin/hitl?status=...` | 系统管理员 | 列出真实 HITL Case、原因、涉及部门、证据 ID 和状态。 |
| 查询原问题与执行记录 | `GET /api/v1/admin/hitl/{id}/trace` | 系统管理员 | 通过 Case 的 `trace_id` 读取原问题、执行状态、结果、路由、证据摘要及验证摘要；案例不存在时返回 404。 |
| 审核与解决 | `POST /api/v1/admin/hitl/{id}/review`、`POST /api/v1/admin/hitl/{id}/resolve` | 系统管理员 | 沿用现有 HITL 状态转换。 |

Trace 详情是只读投影；审核操作不会直接修改制度版本或绕过 Fact Validation。系统管理员可通过 `GET /api/v1/admin/hitl/{id}/evidence/{evidence_id}` 查看该案例的可引用片段。接口仅解析已采纳且可引用的 Trace 证据，并匹配 Chunk、文档、版本及部门。历史版本片段用于复核，不代表当前可用于问答。

登录和 `GET /api/v1/auth/me` 增加 `campus_role`、`department_ids`、`global_scope`，保留旧版 `role` 和 `dept_id`。
