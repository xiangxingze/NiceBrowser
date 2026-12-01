# NiceBrowser v2.0

指纹浏览器自研平台（**Tauri 薄壳 + Go 统一核心引擎 Sidecar + Go 中心服务端 + React 统一前端**），详细架构见 [技术方案.md](./技术方案.md)。

## 已实现功能清单

- **本地桌面核心引擎 (`cmd/agent/`, `internal/`)**：
  - Profile 持久化生命周期管理与状态机（`stopped / starting / running / stopping / error`）
  - 独立持久化目录 `browser_data/` + `.lock` 进程防双开与异常重启清理
  - 1 Profile = 1 本地回环代理网关（`internal/proxygw`：SOCKS5/HTTP 鉴权剥离、探活、Fail-Closed 防真实 IP 泄露、实时流量统计）
  - GeoIP 自动对齐（`internal/geoip`：支持 MaxMind `.mmdb` 与代理探测出口自动对齐时区/语言/国家）
  - Camoufox 在线/离线内核安装器（`internal/kernel/installer.go`）与 Chromium 驱动预留
  - Cookie 导入导出（`internal/storage/cookies.go`：直写 `cookies.sqlite`，支持 JSON / Netscape / Header）
  - 加密快照创建/回滚（AES-256-GCM + `tar.zst`）与整包导入导出（`.nbp`）
  - 本地零外联指纹自检页（`GET /probe`）与规则一致性校验器（`internal/fingerprint/validator.go`）
  - 多窗口群控同步广播（`internal/syncer`）与 SSE 实时事件推送（`GET /api/v1/events`）
- **中心控制面 (`cmd/server/`)**：
  - RBAC 权限校验（`owner / admin / operator / viewer`）、节点心跳注册、分布式租约锁、零知识加密快照云端同步与服务端审计日志
- **桌面端与前端 (`apps/desktop/`, `apps/web/`)**：
  - Tauri v2 薄壳：随机端口 + 一次性 `agent_token` 注入、OS Keychain 主密钥托管、系统托盘、文件对话框、数据目录直达
  - React + TypeScript 控制台：环境管理（搜索/过滤/批量操作/克隆/导入导出）、详情弹窗（指纹校验/加密快照/Cookie 管理）、代理测速、群控同步、内核安装与审计日志
- **辅助工具与集群编排**：
  - `tools/fp-generator/`：独立指纹配置生成 CLI
  - `deploy/`：PVE/Docker 服务端与 Xvfb+noVNC Worker 编排文件

## 统一编译与启动说明

安装 **Go 1.23+**、**Rust (rustup + MSVC Build Tools)** 与 **Node.js 20+** 后按顺序执行：

```powershell
# 1. 拉取 Go 依赖并编译桌面端 Sidecar（Windows x86_64 示例）
go mod tidy
go build -o apps/desktop/src-tauri/binaries/nicebrowser-agent-x86_64-pc-windows-msvc.exe ./cmd/agent

# 2. 安装前端与桌面端依赖
npm --prefix apps/web install
npm --prefix apps/desktop install

# 3. 启动桌面端开发模式或打安装包
npm --prefix apps/desktop run dev
npm --prefix apps/desktop run build
```

服务端与 Docker 集群部署参见 `deploy/docker-compose.yml`。
