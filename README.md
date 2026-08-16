# hualong-patrol

华隆保护站巡护调度后端服务。按管护片区、瞭望塔、防火物资库、生态护林员四类资源自动生成次日巡护候选排班，调度员确认后下发至巡护队；覆盖双人成组巡护、瞭望塔火情/越界十分钟上报 SLA、物资库存安全线自动申领、片区断网本地缓存与按时间戳重传去重、以及多队抢占车辆/物资时按紧急等级优先锁定与候补短信通知等核心业务。

## 技术栈

- Go 1.26（标准库自包含，无第三方依赖）
- HTTP 接入 + 应用编排 + 领域状态机 + 文件持久化 + 后台任务

## 项目结构

```
cmd/server/main.go              程序入口，加载配置、播种数据、启动后台任务与 HTTP 服务
internal/domain                 领域模型与状态机（巡护任务、排班、瞭望信号、申领单、资源）
internal/store                  并发安全、文件持久化的聚合仓储与幂等去重
internal/conflict               车辆/物资的紧急等级优先锁与候补队列、短信通知
internal/recovery               片区断网本地缓存、按时间戳重传、超时人工复核
internal/scheduler              候选生成、确认（双人成组校验）、资源锁定下发
internal/worker                 后台库存巡检自动申领与离线重传
internal/httpapi                HTTP 路由与处理
config.json                     服务与后台任务配置
Dockerfile                      多阶段构建（Go 1.26 构建 + alpine 运行）
```

## 启动方式

```bash
# 本地运行（默认监听 51845）
go run ./cmd/server

# 指定配置
go run ./cmd/server -config config.json
```

服务启动后会在 `:51845` 监听，首次启动自动播种两个片区、瞭望塔、物资库、护林员与巡检车的演示数据，运行状态写入 `patrol-state.json`。

## 主要接口

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| GET  | `/api/healthz` | 健康检查 |
| POST | `/api/schedules/candidates` | 按四类资源生成候选巡护任务 |
| POST | `/api/schedules/confirm` | 确认候选任务，校验双人成组并生成排班 |
| POST | `/api/schedules/{id}/dispatch` | 按紧急等级锁定车辆/物资并下发 |
| GET  | `/api/schedules` | 列出排班 |
| POST | `/api/records` | 提交巡护坐标与影像（在线直存/离线缓存） |
| GET  | `/api/records` | 列出巡护记录 |
| POST | `/api/signals` | 瞭望塔上报火情/越界信号 |
| POST | `/api/signals/{id}/report` | 信号上报（十分钟 SLA，超时置为 overdue） |
| POST | `/api/zones/{id}/offline` | 标记片区断网，切换为本地缓存 |
| POST | `/api/zones/{id}/online` | 片区恢复，按时间戳顺序重传去重 |
| GET  | `/api/requisitions` | 列出物资申领单 |

### 请求示例

```bash
# 生成候选
curl -s -X POST http://localhost:51845/api/schedules/candidates | jq

# 确认（task_ids 取候选返回值）
curl -s -X POST http://localhost:51845/api/schedules/confirm \
  -H 'Content-Type: application/json' \
  -d '{"task_ids":["task-1","task-2"],"dispatcher":"ops"}' | jq

# 下发
curl -s -X POST http://localhost:51845/api/schedules/sched-1/dispatch | jq

# 提交巡护记录
curl -s -X POST http://localhost:51845/api/records \
  -H 'Content-Type: application/json' \
  -d '{"task_id":"task-1","team_id":"team-a","zone_id":"zone-a","latitude":30.123456,"longitude":120.654321,"timestamp":"2026-08-17T02:00:00Z","image_ref":"img-1","source":"live"}' | jq
```

## 端口

默认 `51845`，可在 `config.json` 的 `server.port` 修改。

## 测试方法

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发/取消行为（资源锁优先级与候补）、幂等去重与失败恢复（断网缓存重传、去重失败转人工复核），且不依赖任何外部服务。

## Docker

```bash
# 构建（支持 amd64 / arm64）
docker build -t hualong-patrol:latest .

# 运行并映射端口
docker run --rm -p 51845:51845 hualong-patrol:latest

# 多架构构建
docker buildx build --platform linux/amd64,linux/arm64 -t hualong-patrol:latest .
```

镜像为两阶段构建：`golang:1.26` 构建静态二进制，`alpine:3.20` 运行镜像仅保留可执行文件与配置，`EXPOSE 51845`。
