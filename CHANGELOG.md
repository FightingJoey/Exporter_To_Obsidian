# Changelog

## v1.3 (2027-01-01)

适配 Memos 26.x，恢复 Memos → Obsidian 导出；滴答清单导出逻辑保持不变。

### 主要变更

- **Memos 客户端重写**：由旧 `GET /api/v1/memo`（JWT）改为 `GET /api/memos`（Personal Access Token `memos_pat_...`，`Authorization: Bearer`）。
- **完整分页**：`pageSize`（默认 100，最大 1000）+ `pageToken` / `nextPageToken`，最多 200 页 / 10000 条；按 `name` 去重；空页带 token、token 重复时终止并报错；取消原来“只取 10 条”的限制。
- **过滤**：服务端 `filter=parent == null`（可选追加 `creator == "users/..."`），客户端兜底过滤 `state == NORMAL` 与顶层 Memos。
- **每日摘要文件**：按 `TZ`（默认 `Asia/Shanghai`）本地日期分组，输出格式与现有 `YYYY-MM-DD-Memos.md` 保持一致；同日按 `createTime` 倒序、`name` 兜底排序；跳过空内容且无附件的 Memos；不重复拼接 `tags`。
- **补缺与幂等**：新增 `MEMOS_BACKFILL`（默认 `true`，补齐缺失日期）与 `MEMOS_OVERWRITE_EXISTING`（默认 `false`，不触碰已存在历史文件）；当日文件内容相同时不写文件（保持 mtime）；原子写入（临时文件 + rename）；不删除任何历史遗留文件。
- **附件处理（P1）**：新增 `MEMOS_DOWNLOAD_ATTACHMENTS`（默认 `false`）；下载路径 `GET /file/attachments/{uid}/{filename}` 保存到 `{MEMOS_DIR}/memos/{uid}.{ext}`；已存在且非空跳过；失败仅 WARN；401/403 只提示一次；附件列表链接在开启/关闭下载时分别使用库内相对路径和完整 URL。
- **配置**：新增 `MEMOS_BASE_URL`、`MEMOS_PAGE_SIZE`、`MEMOS_BACKFILL`、`MEMOS_OVERWRITE_EXISTING`、`MEMOS_DOWNLOAD_ATTACHMENTS`、`MEMOS_CREATOR`、`MEMOS_TIMEOUT_SECONDS`、`MEMOS_MAX_RETRIES`、`TZ`；兼容旧 `MEMOS_API`（打印一次废弃提示）。必填缺失或非法时仅跳过 Memos 模块，不退出进程。所有日志中 token 脱敏。
- **容错**：网络错误 / 超时 / 429 / 5xx 按 1s、2s、4s 指数退避重试（429 尊重 `Retry-After`）；401/403/404/410 不重试并输出明确中文提示；任意一页失败则本轮不写任何文件。
- **模块隔离与日志**：滴答清单与 Memos 互为独立；每轮输出汇总日志 `数据导出完成：Memos[...]（拉取 N 条，页数 P，新增文件 A，更新文件 U，跳过 S，删除 0，附件下载 D/失败 F）；滴答清单[...]`。
- **测试**：新增 `httptest` 模拟测试，覆盖分页去重、鉴权头、时区边界、401/410/404 不重试、429/500 重试、golden 文件、幂等 mtime、补缺不删旧文件、附件下载。
- **文档与部署示例**：README 增加环境变量表、Memos 26.x 迁移与回滚步骤；`docker-compose.yml` 示例更新为 `release-v1.3` 并移除明文凭据。
- **镜像**：`registry.cn-hangzhou.aliyuncs.com/devqiaoyu/exporter_to_obsidian:release-v1.3`（含 `linux/arm/v7`），不覆盖 `release-v1.2`。
