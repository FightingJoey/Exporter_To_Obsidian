# exporter-to-obsidian 需求文档：适配 Memos 26.x 并恢复数据导出（v1.3）

- 文档版本：v1.0（2027-01-01）
- 目标项目：`exporter-to-obsidian`（Go，入口 `./main`，当前镜像 `registry.cn-hangzhou.aliyuncs.com/devqiaoyu/exporter_to_obsidian:release-v1.2`）
- 部署环境：玩客云 onecloud，armv7l / 32 位，IP `192.168.123.16`，容器 `exporter_to_obsidian`
- 关联变更：设备上的 Memos 已从 `0.21.0` 升级到 `26.11.3`（2027-01-01 00:08 完成），旧 API 已不可用，导致 Memos 导出中断
- 交付目标版本：`release-v1.3`（包含 `linux/arm/v7` 镜像）

---

## 1. 背景与问题

`exporter-to-obsidian` 每 5 分钟循环执行一次，把 **滴答清单（Dida365）** 和 **Memos** 的数据导出到挂载为 `/output` 的 Obsidian 库（`/mnt/disk/data/Documents/Note`）。

Memos 升级到 `26.11.3` 后出现三类不兼容：

| 问题 | 实测现象（2027-01-01 00:20 核查） |
|---|---|
| 旧接口已被移除 | `GET /api/v1/memo` 返回 **HTTP 410**：`API v1 has been removed. Use /api/... for REST and /memos.api.<Service>/<Method> for Connect.` |
| 旧令牌已失效 | 原环境变量里的 JWT（`aud=user.access-token`）访问 `/api/memos` 返回 **HTTP 401** `authentication required` |
| 网络路径不通 | `MEMOS_API=http://10.191.147.1:5230/api/v1/memo`，容器访问 ZeroTier 地址 `10.191.147.1:5230` 超时（被防火墙拦截；日志显示自 2026-10-03 起持续失败） |

当前 `docker logs exporter_to_obsidian` 中的典型报错：

```
2026/10/03 18:55:48 导出Memos数据失败: 导出Memos每日摘要失败: 今日没有Memos记录
2026/10/03 19:00:48 导出滴答清单数据失败: 创建滴答清单客户端失败: 登录失败，状态码: 429, 响应:
2026/10/03 19:00:48 获取到 10 条Memos记录
```

同时旧实现只取 **最近 10 条** Memos，不会翻页，因此从未把历史缺失日期补齐。

### 1.1 设备上 Memos 的数据基线（供验收对照）

- 数据库：`/mnt/disk/docker_data/memos/memos_prod.db`（SQLite）
- 有效 Memos：**427 条**（`row_status='NORMAL'`），日期范围 **2024-06-24 ~ 2026-12-31**（`Asia/Shanghai`）
- 按本地日期分组：**251 个日期**
- Obsidian 已导出文件：`/mnt/disk/data/Documents/Note/9.Archive/Memos/` 下 **186 个** `YYYY-MM-DD-Memos.md`
- **缺失日期 80 天、涉及 165 条 Memos**（主要集中在 2024-06 ~ 2025-05 早期，以及 2026-02-09 / 02-17 / 02-25 / 02-27 / 03-01）
- 另有 **15 个文件** 在数据库中已找不到对应 Memos（历史遗留），**要求保留、不得删除**
- 附件：`attachment` 表 **17 条**，合计 **10,395,163 字节**，存放于数据库 blob 中

---

## 2. 目标与非目标

### 目标

1. 适配 Memos 26.10+ 的 REST API（`/api/...`）与 Personal Access Token（`memos_pat_...`）。
2. 支持完整分页，取消“只取 10 条”的限制；支持历史缺失日期补全。
3. 保持 Obsidian 每日摘要文件格式与现有文件兼容，不破坏用户已有笔记。
4. 配置向后兼容、错误可诊断，单个模块失败不影响另一个模块。
5. 不回归滴答清单（Dida365）导出功能。

### 非目标

- 不修改、不降级 Memos 服务端；不实现 Memos 写入/同步，只做只读导出。
- 不删除 `/output` 下任何已有文件；不重命名用户库中其他目录。
- 不修复滴答清单自身的 429 登录问题（属于另一条链路，本次仅要求“不把 Memos 的错误扩大到滴答清单”，见 7.2）。
- 不把目标放到 Memos 26.12.0-rc（当前为 RC，设备运行 26.11.3 稳定版）。

---

## 3. 接口变更说明（旧 → 新）

| 项 | 旧版（Memos 0.21） | 新版（Memos 26.11.3） |
|---|---|---|
| 列表接口 | `GET /api/v1/memo`（疑似单页、默认 10 条） | `GET /api/memos` |
| 认证 | 旧 JWT access token（约 1 天过期） | Personal Access Token，前缀 `memos_pat_`；在 Memos 网页「设置 → Access Tokens」创建，明文只显示一次，默认永不过期 |
| 认证头 | `Authorization: Bearer <token>` | 不变，`Authorization: Bearer memos_pat_...` |
| 分页 | 无 / 固定条数 | 查询参数 `pageSize`（默认 50，最大 1000）、`pageToken`；响应 `nextPageToken` |
| 过滤 | 无 | `filter` 使用 CEL 表达式；顶层 Memos：`parent == null`；可选 `creator == "users/1"` |
| 排序 | 未说明 | `orderBy=create_time desc`（默认） |
| 响应结构 | 旧格式 | `{ "memos": [ ... ], "nextPageToken": "..." }` |
| 时间字段 | 无统一说明 | `createTime` / `updateTime` 为 RFC3339 UTC 字符串，如 `2026-12-31T08:39:27Z` |
| 资源名 | 数字/旧 uid | `name` 为 `memos/{uid}`；附件 `name` 为 `attachments/{uid}` |
| 附件下载 | 旧资源链接 | 二进制文件：`GET /file/attachments/{uid}/{filename}`（来自二进制路由；`/api/attachments/{uid}` 只返回元数据，`content` 仅用于上传） |
| 状态字段 | 无 | `state`：`NORMAL`（默认）/ `ARCHIVED`；`visibility`：`PRIVATE` / `PROTECTED` / `PUBLIC` / `SPACE` |

### 3.1 新版 Memos 列表响应字段（最小必需集）

```json
{
  "memos": [
    {
      "name": "memos/7nnQHhiVgMqwZG53Tw5N5Z",
      "creator": "users/1",
      "content": "#NAS\n...",
      "visibility": "PRIVATE",
      "state": "NORMAL",
      "pinned": false,
      "attachments": [
        {
          "name": "attachments/SFpbUErU78cfAKYcy6WpRc",
          "filename": "069ec183-f8c9-4b21-9358-d1a9729a5a01.jpg",
          "type": "image/jpeg",
          "size": "1469741"
        }
      ],
      "tags": ["NAS"],
      "createTime": "2026-12-31T02:06:27Z",
      "updateTime": "2026-12-31T02:06:27Z"
    }
  ],
  "nextPageToken": ""
}
```

说明：

- `content` 已经包含用户手写的 `#标签` 文本，`tags` 只是解析结果；**输出时不要再次拼接 `tags`**，否则会重复。
- 时间统一为 UTC，落盘按 `TZ=Asia/Shanghai` 换算日期与 `HH:mm:ss`。
- 只导出 `state == NORMAL` 且 `parent == null` 的顶层 Memos（默认 `state` 就是 `NORMAL`；评论不单独导出）。
- 错误响应统一为 `{"code":16,"message":"authentication required","details":[]}` 这类结构。

### 3.2 参考文档

- API Access（PAT 创建方式、26.10+ 使用 `/api`）：<https://usememos.com/docs/integrations/api-access>
- List Memos：<https://usememos.com/docs/api/latest/memoservice/ListMemos>
- List Attachments：<https://usememos.com/docs/api/latest/attachmentservice/ListAttachments>
- Get Attachment：<https://usememos.com/docs/api/latest/attachmentservice/GetAttachment>

---

## 4. 功能需求

### FR-1 配置项（P0）

新增/调整环境变量，保持旧变量可兼容：

| 环境变量 | 必填 | 默认值 | 说明 |
|---|---|---|---|
| `MEMOS_BASE_URL` | 推荐设置 | 无 | Memos 访问基地址，如 `http://192.168.123.16:5230`。**不得包含 `/api` 或 `/api/v1`**；自动去掉结尾 `/` |
| `MEMOS_API` | 兼容 | 无 | 旧变量。若未设 `MEMOS_BASE_URL` 而设了此项（如 `http://10.191.147.1:5230/api/v1/memo`），解析出 `scheme://host[:port]` 作为 base URL，并打印一次 `[DEPRECATED] MEMOS_API 已废弃，请改用 MEMOS_BASE_URL`；两者同时存在时以 `MEMOS_BASE_URL` 为准 |
| `MEMOS_TOKEN` | 是 | 无 | Memos 新建的 PAT（`memos_pat_...`）。启动时只校验非空，禁止打印完整值 |
| `OUTPUT_DIR` | 否 | `/output` | Obsidian 库根目录（沿用） |
| `MEMOS_DIR` | 否 | `9.Archive/Memos` | Memos 每日文件目录（沿用） |
| `TZ` | 否 | `Asia/Shanghai` | 日期分组与时间显示时区；使用 `time.LoadLocation` |
| `MEMOS_PAGE_SIZE` | 否 | `100` | 分页大小，范围 1~1000 |
| `MEMOS_BACKFILL` | 否 | `true` | `true`：每轮扫描全部 Memos，补齐缺失日期的文件；`false`：只导出当天 |
| `MEMOS_OVERWRITE_EXISTING` | 否 | `false` | 是否重写“已存在”的历史日期文件；`true` 时按新格式全量重建（首次启用前必须备份） |
| `MEMOS_DOWNLOAD_ATTACHMENTS` | 否 | `false` | 是否把附件下载到库中（见 FR-4，P1）；默认关闭，上线验证后再打开 |
| `MEMOS_CREATOR` | 否 | 空 | 可选，如 `users/1`；非空时 filter 追加 `creator == "users/1"`，只导出该用户 Memos |
| `MEMOS_TIMEOUT_SECONDS` | 否 | `30` | 单次 HTTP 请求总超时 |
| `MEMOS_MAX_RETRIES` | 否 | `3` | 网络错误 / 429 / 5xx 重试次数 |

要求：

- 必填项缺失或 base URL 非法时：**不要退出循环、不要 panic**；打印明确错误，并跳过 Memos 模块，滴答清单继续执行。
- 所有日志与错误信息中，token 需脱敏（如 `memos_pat_***`），禁止出现完整 `Authorization` 头。

### FR-2 拉取 Memos（P0）

- 请求：
  ```
  GET {MEMOS_BASE_URL}/api/memos?pageSize={MEMOS_PAGE_SIZE}&orderBy=create_time%20desc&filter=...
  ```
  - filter 默认 `parent == null`；当 `MEMOS_CREATOR` 非空时追加 ` && creator == "users/1"`（`POST` 时做 URL 编码，空格用 `%20` 或 `+` 均可，但必须正确编码引号）。
  - 分页：携带上一页的 `nextPageToken` 作为 `pageToken`，直到 `nextPageToken` 为空；若返回空页或 token 重复出现需终止并报错，避免死循环。
  - 兜底上限：单次同步最多 10000 条、最多 200 页，超过打印警告并截断。
  - 按 `name` 去重（防分页重叠）。
- 鉴权：`Authorization: Bearer <MEMOS_TOKEN>`。
- 容错：GET 幂等，网络错误 / 超时 / 429 / 5xx 做指数退避重试（1s、2s、4s，尊重 `Retry-After`，最多 `MEMOS_MAX_RETRIES` 次）；401/403/404/410 不重试，直接给出明确错误。
- **原子性**：任意一页失败则本轮 Memos 导出整体失败，**不得写入半份每日文件**（保留上一版文件不动）。
- 日志需包含：请求页数、拉取总数、过滤后的顶层 Memos 数，例如：`获取到 427 条Memos记录（共 5 页）`。

### FR-3 生成每日摘要文件（P0）

- 按 Memos 的 `createTime` 换算到 `TZ` 后的**本地日期**分组；目录 `{OUTPUT_DIR}/{MEMOS_DIR}` 不存在时自动创建（0755）。
- 文件名：`YYYY-MM-DD-Memos.md`（与现有 186 个文件一致）。
- 一天内按 `createTime` **倒序**（新 → 旧）排列；时间完全相同按 `name` 排序保证确定性。
- 文件内容模板（与现有最新文件完全一致）：

```markdown
---
obsidianUIMode: preview
cssclasses: 
  - noyaml
---

#### **22:44:41**

{第一条 memo 的 content}

---

#### **12:51:44**

{第二条 memo 的 content}

---
```

格式细则：

- `#### **HH:mm:ss**` 使用 24 小时制、不足两位补零。
- `{content}` 原样输出，仅去掉末尾多余空白/换行；不要把 `tags` 再拼一遍，不要改写正文。
- 每条 Memos 以一行 `---` 结束，后面保留一个空行（与现有文件一致）。
- 附件列表（若该 Memos 有附件）追加在正文之后、`---` 之前，格式见 FR-4。
- 空 content 且无附件的 Memos 跳过，不生成空标题块。
- 某天没有 Memos：不创建文件；日志输出 `今日没有Memos记录` 为 **INFO**，不得记为“导出失败”。

写入策略：

- 当日文件（`今天` 本地日期）：每轮按当天全部 Memos 重新生成，内容与磁盘相同则**不写**（保持 mtime）；不同才原子替换（临时文件 + rename）。
- 历史日期文件：
  - `MEMOS_OVERWRITE_EXISTING=false`（默认）：只在文件不存在时创建，已存在的 **完全不读写**。补齐 80 个缺失日期（165 条）即可。
  - `MEMOS_OVERWRITE_EXISTING=true`：按新格式重建所有有 Memos 的日期（251 个日期 / 427 条）；**不得删除**没有对应 Memos 的 15 个历史文件。
- 文件权限：0644；目录 0755。写入保持 utf-8 无 BOM、LF 换行。
- 幂等：同一数据重复运行不应产生任何文件变更或 mtime 变化；日志输出实际“新增/更新/跳过/删除 0”的数量。

### FR-4 附件处理（P1）

现状：原导出只在附件列表里输出 `- 文件名 ([链接]())`，链接为空；正文可能含 `![[memos/{uid}]]`（如 `2025-12-26-Memos.md`），但库中无对应附件文件，Obsidian 无法显示。

要求：

- 新增 `MEMOS_DOWNLOAD_ATTACHMENTS`（默认 `false`；上线验收通过后在 compose 中置 `true`）：
  - 对每条 Memos 的 `attachments` 逐一下载：`GET {MEMOS_BASE_URL}/file/attachments/{uid}/{filename}`，带 `Authorization: Bearer`。
  - 保存路径：`{OUTPUT_DIR}/{MEMOS_DIR}/memos/{uid}.{ext}`（`uid` 取 `attachment.name` 去掉 `attachments/` 前缀；`ext` 取原文件名扩展名，无扩展名时按 MIME 映射）。
    - 这样正文里的 `![[memos/{uid}]]` 在 Obsidian 中可按无扩展名 wikilink 自动解析到 `memos/{uid}.jpg`。
  - 已存在且大小 > 0 的文件跳过（除非 `MEMOS_OVERWRITE_EXISTING=true`）；先写临时文件再 rename；下载失败仅 WARN 并继续，不使整轮失败。
  - 下载前可先校验 `size` 字段（响应里是十进制字符串）；若返回 401/403，记录一次明确提示（`附件下载未授权，请确认 /file/attachments 是否支持 Bearer`），后续本轮不再重复尝试。
- 附件列表输出（无论是否下载）：

```markdown
**附件：**
- 069ec183-f8c9-4b21-9358-d1a9729a5a01.jpg ([链接](memos/SFpbUErU78cfAKYcy6WpRc.jpg))
```

  - 未开启下载时，链接写为完整 URL：`{MEMOS_BASE_URL}/file/attachments/{uid}/{filename}`（文件名做 URL 编码）。
- 正文中的 `![[memos/{uid}]]` 原样保留，不做替换。

### FR-5 错误处理、日志与模块隔离（P0）

| 场景 | 行为 |
|---|---|
| 401 | 日志：`Memos 认证失败(401)：MEMOS_TOKEN 无效或已过期，请在 Memos「设置 → Access Tokens」重新生成 PAT 并更新配置`；跳过 Memos 本轮，不重试 |
| 403 | 日志权限不足（附响应 message），不重试 |
| 404 | 日志：`接口 404，请检查 MEMOS_BASE_URL 是否指向正确的 Memos 实例`，不重试 |
| 410 | 日志：`接口已废弃(410)，当前版本仍调用旧 API，请升级 exporter`（正常不应触发，用于兜底），不重试 |
| 429 | 读取 `Retry-After` 退避重试（最多 `MEMOS_MAX_RETRIES`），仍失败则本轮失败并记录 |
| 5xx / 超时 / 连接拒绝 | 指数退避重试；最终失败日志带 URL（不含 token）与底层错误 |
| JSON 解析失败 | 记录状态码与响应前 200 字符，本轮失败，不写文件 |
| 滴答清单失败 | 记录错误后继续执行 Memos；反之亦然 |

- 所有日志沿用 Go 标准时间前缀（`2027/01/01 00:30:00`），中文描述，单行、便于 `docker logs` 检索。
- 每轮结束日志汇总：`数据导出完成：Memos[成功/失败]（拉取 N 条，页数 P，新增文件 A，更新文件 U，跳过 S，附件下载 D/失败 F）；滴答清单[成功/失败]`。
- 进程常驻循环保持不变（约每 5 分钟一轮，启动后立即跑一轮）；单轮异常不得导致进程退出或容器反复重启。
- 与滴答清单输出保持互不影响：任何 Memos 失败不得跳过/中断滴答清单步骤，反之亦然。

### FR-6 构建与部署（P0）

- Go 静态编译，交叉编译 `GOOS=linux GOARCH=arm GOARM=7`；保留单二进制 `./main` 与现有镜像入口。
- 新镜像 tag：`registry.cn-hangzhou.aliyuncs.com/devqiaoyu/exporter_to_obsidian:release-v1.3`（不要覆盖 `release-v1.2`，保留回滚）。
- 设备 compose 文件：`/mnt/disk/docker_data/exporter_to_obsidian/docker-compose.yml`
  - `image` 改为 `release-v1.3`；
  - Memos 相关改为：`MEMOS_BASE_URL=http://192.168.123.16:5230`、`MEMOS_TOKEN=<新 PAT>`（移除旧 JWT）、保留 `MEMOS_DIR` / `OUTPUT_DIR` / `TZ`；
  - **网络要求**：容器内必须能访问 `MEMOS_BASE_URL`。当前 `10.191.147.1:5230` 已被防火墙拦截（超时），禁止再使用 ZeroTier IP；优先使用宿主机局域网 IP `192.168.123.16`，如容器网络策略不通可改用同一 Docker 网络服务名或 `host.docker.internal`（compose 增加 `extra_hosts: ["host.docker.internal:host-gateway"]`）。
  - 建议把 `MEMOS_TOKEN`、`DIDA365_PASSWORD` 等敏感值移到同目录 `.env`（权限 600）并用 `env_file` 加载，compose 中不出现明文（当前 `.env.production` 已为 600，compose 里仍有明文口令，本次一并整理）。
- 升级前备份：`docker inspect exporter_to_obsidian`、compose 文件、Memos 库 `/mnt/disk/docker_data/memos/memos_prod.db`（或当晚已有备份）；升级后保留 `release-v1.2` 镜像。
- 回滚：把 compose 的 image 改回 `release-v1.2` 并 `docker-compose up -d`；新旧版本输出文件互相兼容，无需回滚 Obsidian 文件。

### FR-7 滴答清单模块（保持不变）

- 输出目录、文件格式、登录逻辑不做改动；仅要求 Memos 故障不影响它的执行。
- 已知独立问题（本次**不要求修复**，供排期参考）：日志中滴答清单每约 24 小时重新登录一次，且 2026-10-03 出现 `登录失败，状态码: 429`；可另开需求做登录频率控制与 429 退避。

---

## 5. 输出格式样例

### 5.1 多条目（与现有 `2026-11-11-Memos.md` 一致）

```markdown
---
obsidianUIMode: preview
cssclasses: 
  - noyaml
---

#### **22:44:41**

#AI #思考 
正文内容……

---

#### **12:51:44**

#随手记 #育儿
正文内容……

**附件：**
- 02f8f071-af65-4ed4-885b-bbca71102ab5.jpg ([链接](memos/hT7yTvcSdoXScWhsdwiidR.jpg))

---
```

### 5.2 单条目（与现有 `2026-12-25-Memos.md` 一致）

```markdown
---
obsidianUIMode: preview
cssclasses: 
  - noyaml
---

#### **13:44:37**

#随手记 #奇思妙想 
正文内容……

---
```

---

## 6. 验收标准与测试

### 6.1 单元/模拟测试（建议 `httptest`）

1. 3 页分页（pageSize=2）能拉全 5 条并去重；`nextPageToken` 为空时停止。
2. 请求必须带 `Authorization: Bearer <token>`，且不落在 URL query 中。
3. 时区边界：`2026-12-31T16:30:00Z` 归入 `2027-01-01-Memos.md`，标题时间 `00:30:00`。
4. 401 / 410 / 404 不重试；429 / 500 按次数重试并最终失败，且不写任何文件。
5. 输出 golden file 与 5.1/5.2 模板逐字节一致（除正文内容）。
6. 幂等：相同数据第二次运行不写文件、mtime 不变。
7. 补缺：仅生成缺失日期，不删除无数据的历史文件。
8. 附件下载成功写 `memos/{uid}.{ext}`，已存在跳过；下载失败只告警。

### 6.2 设备联调验收（192.168.123.16）

1. 连通性（先不用改代码，验证 URL 与 PAT）：
   ```bash
   docker exec exporter_to_obsidian wget -qO- --header="Authorization: Bearer $MEMOS_TOKEN" \
     "http://192.168.123.16:5230/api/memos?pageSize=1"
   ```
   期望 HTTP 200 且返回 JSON（无 token 时为 401 JSON，而不是超时或 410）。
2. 新版本首次运行日志应包含：拉取 **427 条** Memos、文件新增 **80 个**（缺失日期，165 条）、附件成功 **17 个**（若开启下载），无 ERROR。
3. 抽检：
   - `2026-12-31-Memos.md` 与数据库当日 Memos 内容、时间一致；
   - 新补出的 `2024-06-24-Memos.md`、`2026-02-09-Memos.md` 内容、顺序正确；
   - 原有 `2025-07-24-Memos.md` 等历史文件在默认模式下**未被改动**；15 个无数据文件仍在。
4. 连续运行两轮：第二轮日志显示新增 0、更新 0、跳过 251；vault 内 `git status --short`（库为 git 仓库）无意外变更。
5. 故障注入：
   - 把 `MEMOS_TOKEN` 改成非法值 → 日志出现 401 提示，不写文件，滴答清单仍正常执行；进程不退出；
   - 把 `MEMOS_BASE_URL` 改成不可达地址 → 超时重试后失败，日志明确，不写半份文件。
6. 资源：`docker stats --no-stream exporter_to_obsidian` 内存 < 30 MiB；全量一轮耗时 < 15 秒（427 条 + 17 个附件，约 10.4 MB）。
7. 回归：滴答清单 `9.Archive/Dida365/` 下文件生成逻辑不变（若因 Dida 自身 429 失败，需在日志中能区分是 Dida 而非 Memos）。

### 6.3 数据安全要求

- 部署与测试前备份 compose 与 Memos 数据库；
- 任何写入只允许发生在 `{OUTPUT_DIR}/{MEMOS_DIR}/` 以及（开启附件下载时）`{MEMOS_DIR}/memos/`，**禁止**删除、移动其他目录文件；
- 日志、镜像、文档中不得写入真实 token、密码；交付时 compose 示例用占位符。

---

## 7. 交付物清单

1. 代码：Memos 客户端重写（新接口、PAT、分页、重试）、每日文件生成与补缺逻辑、附件下载、配置解析与日志；单元测试。
2. 镜像：`release-v1.3`（含 `linux/arm/v7`），推送至阿里云镜像仓库。
3. 文档：README 增加环境变量说明、Memos 26.x 迁移说明、回滚步骤；CHANGELOG 记录 v1.3。
4. 验收记录：设备联调第 6.2 节各项命令与日志片段（token 脱敏）。

---

## 8. 已知事实与边界备忘（给开发核对用）

- 当前运行容器环境变量（脱敏）：`MEMOS_API=http://10.191.147.1:5230/api/v1/memo`、`MEMOS_TOKEN=<旧 JWT>`、`MEMOS_DIR=9.Archive/Memos`、`OUTPUT_DIR=/output`、`TZ=Asia/Shanghai`，挂载 `/mnt/disk/data/Documents/Note -> /output`，镜像 `release-v1.2`。
- Memos 数据库附件存储在 SQLite `attachment.blob` 列（`storage_type` 为空），HTTP 下载应走 `/file/attachments/{uid}/{filename}`；`/api/attachments/{uid}` 读取时 `content` 为空/仅上传用。
- 旧导出日志里“获取到 10 条Memos记录”是固定页大小导致，**不是**数据库只有 10 条。
- 现有 186 个文件中存在两种历史格式：较新的（2026 年）为 frontmatter + `#### **HH:mm:ss**`；2025 年上半年的部分文件为 `- HH:mm` 列表式。默认补缺/增量**不重写**旧文件；仅当 `MEMOS_OVERWRITE_EXISTING=true` 时统一为新格式，执行前备份。
- 当前 Memos 访问模式为 `private`，但 PAT 以所属用户身份访问 `/api/memos` 可读取该用户的私有 Memos，无需把实例改成公开。
- Memos 26.12 尚为 RC，接口仍有变更（如 413/权限细节）；本需求锁定 26.11.3 行为，不做 26.12 适配。
