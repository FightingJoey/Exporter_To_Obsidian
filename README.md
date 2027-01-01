# Exporter_To_Obsidian

## 项目描述

这是一个 Go 语言编写的工具，用于将滴答清单（Dida365）的数据导出到 Obsidian 兼容的 Markdown 格式，同时支持导出 Memos（26.x）数据。项目以单二进制 `./main` 常驻运行，启动后立即执行一轮导出，之后每 5 分钟循环一次。两个模块互相隔离：任一模块失败只记录日志，不影响另一个模块，也不会导致进程退出。

## 主要功能

- 滴答清单导出：
  - 获取项目、任务（待办和已完成）、习惯数据。
  - 导出项目任务到 Markdown 文件。
  - 生成每日、每周、每月摘要，包括任务和习惯打卡。
- Memos 导出（Memos 26.10+ / `/api` REST 接口）：
  - 使用 Personal Access Token（`memos_pat_...`）+ `Authorization: Bearer` 认证。
  - 全量分页拉取（`pageSize` + `pageToken`），按 `name` 去重，只导出 `state=NORMAL` 且 `parent == null` 的顶层 Memos。
  - 按 `TZ`（默认 `Asia/Shanghai`）本地日期分组生成 `YYYY-MM-DD-Memos.md`；支持历史缺失日期补全（`MEMOS_BACKFILL=true`）。
  - 幂等写入：内容相同不写文件（保持 mtime），原子替换（临时文件 + rename）。
  - 可选下载附件到 `{MEMOS_DIR}/memos/{uid}.{ext}`（默认关闭）。
  - 429 / 5xx / 网络错误指数退避重试；401/403/404/410 明确报错且不重试。
- Docker 部署：`Dockerfile` + `docker-compose.yml`，支持 `linux/arm/v7` 交叉编译。

## 安装

### 环境要求

- Go 1.x（详见 `go.mod`）
- Docker / docker-compose（可选）

### 步骤

1. 克隆仓库：

   ```bash
   git clone <repository-url>
   ```

2. 安装依赖：

   ```bash
   go mod tidy
   ```

3. 编译与测试：

   ```bash
   go test ./...
   go build -o main ./cmd/main.go
   ```

## 配置

复制 `env.example` 为 `.env`（本地）或 `.env.production`（容器，权限 600），按需填写。不要把真实 token / 密码提交到仓库。

### 滴答清单相关变量

| 变量 | 说明 |
|---|---|
| `DIDA365_USERNAME` / `DIDA365_PASSWORD` | 滴答清单账号 |
| `OUTPUT_DIR` | 输出根目录，默认 `/output` |
| `CALENDAR_DIR` / `TASKS_DIR` / `NOTES_DIR` / `COLUMNS_DIR` / `PROJECTS_DIR` | 各导出子目录 |
| `TASKS_INBOX_PATH` | 任务收集箱路径 |

### Memos 相关变量（v1.3 起，Memos 26.x）

| 环境变量 | 必填 | 默认值 | 说明 |
|---|---|---|---|
| `MEMOS_BASE_URL` | 是（或旧变量） | 无 | Memos 访问基地址，如 `http://192.168.123.16:5230`。不得包含 `/api` 或 `/api/v1`，自动去掉结尾 `/` |
| `MEMOS_API` | 兼容 | 无 | **已废弃**。未设 `MEMOS_BASE_URL` 时解析出 `scheme://host[:port]` 作为基地址，并打印一次 `[DEPRECATED] MEMOS_API 已废弃，请改用 MEMOS_BASE_URL`；两者同时存在以 `MEMOS_BASE_URL` 为准 |
| `MEMOS_TOKEN` | 是 | 无 | Memos 新建的 Personal Access Token（`memos_pat_...`）。日志中脱敏为 `memos_pat_***` |
| `MEMOS_DIR` | 否 | `9.Archive/Memos` | 每日文件目录（相对 `OUTPUT_DIR`） |
| `TZ` | 否 | `Asia/Shanghai` | 日期分组与时间显示时区 |
| `MEMOS_PAGE_SIZE` | 否 | `100` | 分页大小，范围 1~1000 |
| `MEMOS_BACKFILL` | 否 | `true` | `true` 每轮扫描全部 Memos 补齐缺失日期；`false` 只导出当天 |
| `MEMOS_OVERWRITE_EXISTING` | 否 | `false` | 是否重写已存在的历史日期文件（设为 `true` 前必须备份库） |
| `MEMOS_DOWNLOAD_ATTACHMENTS` | 否 | `false` | 是否下载附件到库中（P1，上线验证后再开启） |
| `MEMOS_CREATOR` | 否 | 空 | 只导出指定用户，如 `users/1` |
| `MEMOS_TIMEOUT_SECONDS` | 否 | `30` | 单次 HTTP 请求超时 |
| `MEMOS_MAX_RETRIES` | 否 | `3` | 网络错误 / 429 / 5xx 重试次数 |

配置缺失或非法时不会退出进程：启动日志打印明确原因，之后每轮只跳过 Memos 模块，滴答清单继续执行，汇总日志中显示 `Memos[跳过]`。

### 日志与汇总

每轮结束输出一行汇总，便于 `docker logs` 检索：

```
数据导出完成：Memos[成功]（拉取 427 条，页数 5，新增文件 80，更新文件 0，跳过 186，删除 0，附件下载 0/失败 0）；滴答清单[成功]
```

`今日没有Memos记录` 为 INFO 日志，不算导出失败。

## Memos 26.x 迁移说明（从 v1.2 / Memos 0.21）

1. 在 Memos 网页「设置 → Access Tokens」创建 PAT（明文只显示一次）。
2. `MEMOS_BASE_URL` 使用容器可达的地址（如 `http://192.168.123.16:5230`），**不要**使用被防火墙拦截的 ZeroTier 地址 `10.191.147.1`；若容器网络不通，可在 compose 添加 `extra_hosts: ["host.docker.internal:host-gateway"]` 并使用 `http://host.docker.internal:5230`。
3. 移除旧的 `MEMOS_API` 与旧 JWT，改为 `MEMOS_BASE_URL` + `MEMOS_TOKEN=<PAT>`。
4. 首次启动会扫描全部 Memos，补齐缺失日期文件（仅新建不存在的文件，已存在历史文件与无对应数据的历史遗留文件均不修改、不删除）。
5. 升级前备份：`MEMOS` 数据库（`/mnt/disk/docker_data/memos/memos_prod.db`）、设备 compose 与 `.env`；保留 `release-v1.2` 镜像。

### 回滚步骤

1. 将 compose 中 `image` 改回 `registry.cn-hangzhou.aliyuncs.com/devqiaoyu/exporter_to_obsidian:release-v1.2`。
2. `docker-compose up -d`。
3. 新旧版本输出文件互相兼容，无需回滚 Obsidian 文件。

## 使用

### Docker 部署与发布

Amd64 本地构建：

```bash
docker build -t exporter-to-obsidian:latest .
```

`linux/arm/v7`（玩客云）构建并推送（新版本 tag 不要覆盖 `release-v1.2`）：

```bash
docker buildx build --platform linux/arm/v7 \
  -t registry.cn-hangzhou.aliyuncs.com/devqiaoyu/exporter_to_obsidian:release-v1.3 --push .
```

启动：

```bash
docker-compose up -d
```

## 项目结构

- `cmd/main.go`：程序入口、模块隔离与每轮汇总
- `internal/client/`：API 客户端（Dida365、Memos）
- `internal/config/`：环境变量解析与校验
- `internal/exporter/`：数据导出逻辑
- `internal/types/`：数据类型定义
- `internal/utils/`：工具函数
- `docs/`：导出逻辑说明
- `CHANGELOG.md`：版本变更记录
- `Dockerfile` / `docker-compose.yml`：镜像与容器编排

## 许可证

详见 LICENSE 文件。
