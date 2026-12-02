# Game Room Server

一个用 Go + Gin 实现的游戏房间管理服务 Demo（v0.2.0）。聚焦房间核心链路：创建房间、玩家加入、玩家退出，以及并发加入时的容量安全，并内置一个无需前端构建的 Web 控制台。

![RoomUp 房间页](docs/preview.png)

> 当前版本使用进程内存存储，重启后数据会清空。MySQL 持久化和 Redis 缓存属于下一阶段，见 [Roadmap](#roadmap)。

## 已实现功能

- 创建房间，创建者自动成为房主和第一位玩家
- 玩家加入房间，支持 2–8 人容量限制
- 玩家退出房间；房主退出后自动转移房主，最后一人退出后房间自动解散
- 每个房间独立加锁，使用 `sync.RWMutex` 保证并发加入不超员
- 内置响应式 Web 控制台：创建/加入房间、复制邀请链接、成员列表 3 秒自动刷新、退出房间
- 前端通过 `go:embed` 打包进二进制，不需要 Node.js、npm 或额外静态文件服务
- Gin HTTP API、统一 JSON 错误格式、请求体大小限制
- 健康检查、HTTP 超时配置、优雅关闭
- 房间逻辑与 HTTP 层的单元测试，包含 100 个 Goroutine 并发抢 4 个席位的测试
- GitHub Actions 持续集成

## 技术栈

| 组件 | 用途 |
| --- | --- |
| Go 1.24+ | 服务端语言 |
| Gin v1.11 | HTTP 路由与 JSON 响应 |
| `sync.RWMutex` | 房间表与房间成员的并发控制 |
| `go:embed` | 将 HTML / CSS / JS 内嵌进二进制 |
| 原生 HTML + CSS + JavaScript | 零构建依赖的 Web 控制台 |
| `testing` + `httptest` | 单元测试与 HTTP 接口测试 |

## 目录结构

```text
.
├── cmd/server/main.go              # 程序入口、优雅关闭
├── internal/room/
│   ├── errors.go                  # 领域错误与校验错误
│   ├── model.go                   # Room / Player / Snapshot 与加锁逻辑
│   ├── service.go                 # 创建、加入、退出、查询
│   └── service_test.go            # 容量、并发、房主转移等测试
├── internal/httpapi/
│   ├── handler.go                 # HTTP handler 与错误映射
│   ├── router.go                  # 路由、中间件、Server 配置
│   ├── web.go                     # go:embed 静态资源与页面路由
│   ├── handler_test.go            # API 与内嵌前端测试
│   └── web/
│       ├── index.html             # Web 控制台页面
│       └── assets/
│           ├── app.js             # 创建/加入/轮询/复制邀请链接
│           └── styles.css         # 响应式界面样式
├── docs/
│   ├── landing.png                # 大厅界面截图
│   └── preview.png                # 房间界面截图
├── requests.http                  # 可直接执行的 API 请求集合
├── .github/workflows/ci.yml       # GitHub Actions
├── Makefile
└── go.mod
```

## 快速开始

### 环境要求

- Go 1.24 或更高版本

```bash
go version
```

### 启动服务

```bash
go mod download
go run ./cmd/server
```

默认监听 `http://localhost:8080`。启动后直接用浏览器打开：

```text
http://localhost:8080
```

不需要安装 Node.js，也不需要单独启动前端开发服务器。健康检查仍然可用：

```bash
curl http://localhost:8080/healthz
# {"status":"ok"}
```

修改端口：

```bash
# macOS / Linux
PORT=8081 go run ./cmd/server
```

```powershell
# Windows PowerShell
$env:PORT = "8081"; go run ./cmd/server
```

Windows 下如果 `go` 不在 `PATH`，把 Go 安装目录中的 `bin` 加入 `PATH` 后重开终端。

## Web 控制台

打开 `http://localhost:8080` 即可使用：

- **创建房间**：填写昵称、房间名称和人数上限，创建后自动进入房间并成为房主
- **邀请队友**：复制房间码或邀请链接；队友打开链接后输入昵称即可加入
- **自动同步**：房间页每 3 秒拉取一次最新成员，无需手动刷新
- **退出房间**：房主退出后自动转移房主，最后一人退出后房间解散
- **刷新恢复**：昵称、玩家 ID 和当前房间保存在浏览器 `localStorage` 中，刷新页面可回到原房间
- **本地多开测试**：同一浏览器共享玩家 ID；模拟第二名玩家时请使用无痕窗口或另一个浏览器

![RoomUp 大厅](docs/landing.png)

前端资源编译时嵌入 Go 二进制，部署时仍然只需要一个可执行文件：

```text
GET /              -> Web 控制台
GET /assets/*      -> 内嵌的 CSS / JavaScript
```

## API

Base URL：`http://localhost:8080`

所有写接口接收 `application/json`，错误统一返回：

```json
{
  "error": {
    "code": "ROOM_FULL",
    "message": "room is full"
  }
}
```

### 创建房间

`POST /api/v1/rooms`

创建者会自动加入房间并成为房主。`maxPlayers` 省略时默认为 4。

```bash
curl -X POST http://localhost:8080/api/v1/rooms \
  -H "Content-Type: application/json" \
  -d '{
    "name": "周末开黑房",
    "maxPlayers": 4,
    "ownerId": "player_1",
    "ownerName": "Alice"
  }'
```

`201 Created`：

```json
{
  "room": {
    "id": "room_5d0c...",
    "name": "周末开黑房",
    "maxPlayers": 4,
    "playerCount": 1,
    "ownerId": "player_1",
    "status": "waiting",
    "players": [
      {
        "id": "player_1",
        "name": "Alice",
        "status": "online",
        "joinedAt": "2026-12-02T03:00:00Z"
      }
    ],
    "createdAt": "2026-12-02T03:00:00Z"
  }
}
```

### 加入房间

`POST /api/v1/rooms/:roomId/join`

```bash
curl -X POST http://localhost:8080/api/v1/rooms/ROOM_ID/join \
  -H "Content-Type: application/json" \
  -d '{"playerId": "player_2", "playerName": "Bob"}'
```

成功返回 `200 OK` 和最新的 `room`。房间已满返回 `409 ROOM_FULL`；重复加入返回 `409 PLAYER_ALREADY_JOINED`。

### 查询房间

`GET /api/v1/rooms/:roomId`

```bash
curl http://localhost:8080/api/v1/rooms/ROOM_ID
```

### 退出房间

`POST /api/v1/rooms/:roomId/leave`

```bash
curl -X POST http://localhost:8080/api/v1/rooms/ROOM_ID/leave \
  -H "Content-Type: application/json" \
  -d '{"playerId": "player_2"}'
```

退出后房间仍存在：

```json
{
  "room": { "...": "最新房间快照" },
  "dissolved": false
}
```

最后一名玩家退出后，房间被解散：

```json
{
  "room": null,
  "dissolved": true
}
```

### 健康检查

`GET /healthz` → `200 {"status":"ok"}`

### 参数限制

| 字段 | 规则 |
| --- | --- |
| `name` | 去除首尾空格后 1–64 个字符 |
| `maxPlayers` | 2–8，省略时为 4 |
| `ownerId` / `playerId` | 1–64 字节，只允许字母、数字、`_`、`-` |
| `ownerName` / `playerName` | 去除首尾空格后 1–32 个字符 |

### 错误码

| HTTP 状态 | code | 说明 |
| --- | --- | --- |
| 400 | `INVALID_REQUEST` | JSON 格式错误或字段校验失败 |
| 404 | `ROOM_NOT_FOUND` | 房间不存在或已解散 |
| 404 | `PLAYER_NOT_IN_ROOM` | 退出时玩家不在房间 |
| 404 | `NOT_FOUND` | 路由不存在 |
| 405 | `METHOD_NOT_ALLOWED` | HTTP 方法不允许 |
| 409 | `ROOM_FULL` | 房间人数已满 |
| 409 | `PLAYER_ALREADY_JOINED` | 同一玩家重复加入 |
| 500 | `INTERNAL_ERROR` | 服务内部错误 |

## 并发设计

当前版本使用内存存储，但并发安全是按可扩展的方式实现的：

1. **Service 层锁**：`Service.mu` 保护 `rooms` 映射，读操作用 `RLock`，创建/删除房间用 `Lock`。
2. **房间层锁**：每个 `Room` 有独立的 `sync.RWMutex`，保护玩家集合、房主和容量判断。不同房间的加入请求不会互相阻塞。
3. **容量原子性**：`len(players) >= maxPlayers` 的判断和写入发生在同一个房间写锁临界区，因此并发加入不可能超员。
4. **固定加锁顺序**：始终先持有 Service 锁，再获取 Room 锁；`Leave` 删除空房间时也只按该顺序获取，避免死锁。
5. **防止房间“复活”**：最后一名玩家退出时在房间锁内置 `closed` 标记，删除映射期间若有加入请求竞争，会得到 `ROOM_NOT_FOUND`，不会向正在解散的房间写入玩家。
6. **房主转移**：房主退出后，最早加入的剩余玩家自动成为新房主。

对应的关键测试：`TestConcurrentJoinCannotOverfill`。100 个 Goroutine 同时加入一个 5 人房（已有房主，仅剩 4 个空位），断言恰好 4 个成功、96 个收到 `ROOM_FULL`，且最终人数不超过上限。

## 测试

```bash
# 全部单元测试
go test ./...

# 竞态检测（需要 CGO 与 gcc；Linux/macOS 通常已具备）
go test -race ./...

# 只跑并发加入测试
go test -v ./internal/room -run TestConcurrentJoinCannotOverfill
```

Windows 上如果没有 gcc，`-race` 会提示 `requires cgo`。可以先运行 `go test ./...`；CI 会在 Ubuntu 上执行 `go test -race ./...`。

### 测试覆盖点

- 创建房间、默认容量、字段校验
- 人数限制、重复加入、房间不存在
- 100 个 Goroutine 并发加入不超员
- 退出房间、房主自动转移、最后一人退出自动解散
- 多房间隔离
- HTTP 创建 → 加入 → 满员 → 退出 → 解散完整链路
- 非法 JSON、错误码映射、健康检查、404/405
- 首页与内嵌 CSS / JavaScript 可正常访问，未知静态资源返回 404

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `8080` | HTTP 监听端口 |

## Roadmap

当前版本刻意只做内存版核心链路。后续可扩展：

- [ ] MySQL 持久化房间与玩家信息（迁移脚本、Repository 接口）
- [ ] Redis 缓存房间状态与在线玩家，设置 TTL
- [ ] 显式解散房间接口与房主权限校验
- [ ] 房间列表、分页与状态过滤
- [ ] WebSocket 实时通知（玩家加入/退出/房间解散）
- [ ] JWT 鉴权与请求限流
- [ ] Prometheus 指标、结构化日志、Docker Compose
- [ ] MySQL/Redis 集成测试

## License

本 Demo 未附带开源许可证，如需公开发布请按需补充。
