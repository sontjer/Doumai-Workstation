# 抖脉工作台（DouPulse Studio）— Go 轻量级本地后端

本目录提供不依赖 Electron、低内存占用的 Go 本地单机引擎（`Gin + 纯 Go SQLite + go-rod 浏览器自动化`），与前端 Web 工作台共享完全一致的 `/api/*` 接口契约。

## 本地一键编译与运行

1. 构建前端静态资源（在项目根目录执行）：
```bash
npm install
npm run build
```

2. 配置环境变量并编译运行 Go 后端（在 `go-backend` 目录执行）：
```bash
# 方式 A：接入本地化 OpenAI Responses 模型网关（如 Ollama / vLLM / LM Studio / LiteLLM）
export DOUPULSE_AI_PROVIDER="openai-responses"
export DOUPULSE_AI_BASE_URL="http://127.0.0.1:11434/v1"
export DOUPULSE_AI_PROTOCOL="responses"   # 可选 responses 或 chat-completions
export DOUPULSE_AI_MODEL="qwen2.5:14b"
# 若自定义网关需要鉴权，可配置服务端环境变量（本地免密网关留空即可）：
# export OPENAI_GATEWAY_API_KEY="your-gateway-token"

# 方式 B：或切换为 Gemini（需设置 GEMINI_API_KEY）
# export DOUPULSE_AI_PROVIDER="gemini"

export DOUPULSE_ADDR="127.0.0.1:8088"
export DOUPULSE_DATA_DIR="./data"

go mod tidy
go build -o doupulse-server .
./doupulse-server
```

3. 打开浏览器访问 `http://127.0.0.1:8088` 即可完全本地化运行（数据存储在 `./data/doupulse.db`，登录态保存在 `./data/chromium-profile`）。

## 核心特性
- **极简轻量**：纯 Go 编译单文件，常驻内存约 25–45 MB（相比 Electron 客户端减少约 85% 占用）。
- **无 CGO SQLite**：使用 `modernc.org/sqlite`，跨 Windows / macOS / Linux 零依赖直接编译。
- **抖音扫码自动化**：使用 `go-rod` 驱动本机 Chromium，仅限访问官方 `creator.douyin.com`，支持本地定时发布队列与双比例封面上传。
