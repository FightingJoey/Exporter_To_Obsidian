# Memos 导出逻辑（v1.3，适配 Memos 26.x）

本文档说明 `exporter-to-obsidian` v1.3 的 Memos 导出流程。旧版（Memos 0.21，`/api/v1/memo` + JWT，固定 10 条）已移除。

## 整体架构

1. **config**（`internal/config/memos.go`）：解析环境变量并校验，token 脱敏。
2. **MemosClient**（`internal/client/memos.go`）：调用 Memos 26.x REST 接口，分页、去重、重试、下载附件。
3. **MemosExporter**（`internal/exporter/memos.go`）：按本地日期分组渲染每日文件，补缺、幂等写入、附件落盘。
4. **cmd/main.go**：模块隔离执行（滴答清单与 Memos 互不影响），每轮输出汇总日志。单轮异常不退出进程。

## 数据获取流程

### 鉴权

- `Authorization: Bearer <MEMOS_TOKEN>`，`MEMOS_TOKEN` 为 Personal Access Token（`memos_pat_...`，在 Memos「设置 → Access Tokens」创建）。
- token 只出现在请求头中，不进入 URL；日志中统一脱敏为 `memos_pat_***`。

### 列表请求

```
GET {MEMOS_BASE_URL}/api/memos?pageSize={N}&orderBy=create_time%20desc&filter=...&pageToken=...
```

- `filter` 默认 `parent == null`；`MEMOS_CREATOR` 非空时追加 ` && creator == "users/1"`。
- 分页：携带上一页 `nextPageToken` 作为 `pageToken`，直到 `nextPageToken` 为空。
- 兜底：最多 200 页、10000 条，超过打印 `[WARN]` 并截断；空页但仍有 token、token 重复出现时终止并报错。
- 去重：按 `name` 去重（保留首次出现）；客户端兜底只保留 `state == NORMAL`（空值视为 NORMAL）且 `parent` 为空的顶层 Memos。
- 日志：`获取到 427 条Memos记录（共 5 页）`。

### 错误与重试

- 网络错误 / 超时 / 429 / 5xx：指数退避 1s、2s、4s（429 优先使用 `Retry-After`），最多 `MEMOS_MAX_RETRIES` 次。
- 401/403/404/410：不重试，输出明确中文提示后本轮 Memos 失败。
- JSON 解析失败：记录状态码与响应前 200 字符，本轮失败。
- 任意一页失败：本轮不写任何文件（原子性）。

## 每日文件生成

- 按 `createTime` 换算到 `TZ`（默认 `Asia/Shanghai`）后的本地日期分组，文件名 `YYYY-MM-DD-Memos.md`，目录 `{OUTPUT_DIR}/{MEMOS_DIR}`（默认 `9.Archive/Memos`，0755）。
- 一天内按 `createTime` 倒序排列，时间相同按 `name` 升序。
- `content` 原样输出，仅去掉末尾空白/换行；不重复拼接 `tags`；空内容且无附件的记录跳过。
- 格式：

```markdown
---
obsidianUIMode: preview
cssclasses: 
  - noyaml
---

#### **22:44:41**

{content}

**附件：**
- 文件名 ([链接](...))

---

```

- 写入策略：
  - 当日文件：每轮重新生成；内容与磁盘一致则不写（保持 mtime），不同则原子替换（临时文件 + rename，0644）。
  - 历史文件：`MEMOS_OVERWRITE_EXISTING=false`（默认）只在文件不存在时创建，已存在文件完全不读写；`true` 时重建所有有 Memos 的日期，但不删除任何无对应 Memos 的历史文件。
  - `MEMOS_BACKFILL=false` 时只导出当天。
  - 某天无 Memos：不创建文件；当天无数据记录 INFO 日志 `今日没有Memos记录`，不算失败。
- 日志统计：新增 / 更新 / 跳过 / 删除（恒为 0）。

## 附件处理（`MEMOS_DOWNLOAD_ATTACHMENTS`，默认 `false`）

- 下载：`GET {MEMOS_BASE_URL}/file/attachments/{uid}/{filename}`（带 Bearer）。
- 保存路径：`{OUTPUT_DIR}/{MEMOS_DIR}/memos/{uid}.{ext}`，`ext` 取原文件名扩展名，无扩展名按 MIME 映射。
- 已存在且大小 > 0 跳过（`MEMOS_OVERWRITE_EXISTING=true` 时重下）；先写临时文件再 rename。
- 下载失败仅 `[WARN]` 并继续；401/403 时记录一次 `附件下载未授权，请确认 /file/attachments 是否支持 Bearer`，本轮不再尝试。
- 元数据 `size` 已知时校验下载字节数，不一致则告警并跳过写入。
- 附件列表：开启下载写库内相对链接 `memos/{uid}.{ext}`；关闭下载写完整 URL `{MEMOS_BASE_URL}/file/attachments/{uid}/{filename}`。
- 正文中的 `![[memos/{uid}]]` 原样保留。

## 环境变量

见 README 的「Memos 相关变量」表。旧变量 `MEMOS_API` 仅做兼容解析（打印一次废弃提示），新部署应使用 `MEMOS_BASE_URL`。
