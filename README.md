<p align="center">
  <img src="./public/assets/sontjer-logo.png" alt="SONTJER" height="44" />
</p>

<h1 align="center">抖脉工作台 · DouPulse Studio</h1>

<p align="center">
  <strong>面向抖音自媒体创作者的本地化单文件运营工作台</strong><br />
  数据总览 · 真实扫码同步 · 评论区工作台 · AI 批量文案 · 定时发布排期
</p>

<p align="center">
  <strong>简体中文</strong> | <a href="./README_EN.md">English</a>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/Frontend-React%2019%20%2B%20TypeScript%20%2B%20Tailwind-38bdf8" alt="Frontend" />
  <img src="https://img.shields.io/badge/Engine-Go%201.23%20%2B%20SQLite%20%2B%20Rod-00ADD8" alt="Go Engine" />
  <img src="https://img.shields.io/badge/Local--First-127.0.0.1-10b981" alt="Local First" />
</p>

---

## 核心特性

- **真机扫码接入与会话持久化**：通过本机浏览器打开抖音创作者中心扫码登录，自动持久化本地浏览器配置，同步真实 UP 主资料、已发布作品数据与评论列表，无需手动填写昵称或抖音号。
- **作品与数据总览**：集中查看粉丝数、获赞、播放、收藏与互动数据，支持搜索与排序筛选。
- **评论管理工作台**：聚合作品评论，支持按回复状态与情绪筛选、草稿暂存及 AI 一键生成多风格快捷回复。
- **AI 批量起标题与简介**：支持根据本地视频文件名一键生成符合抖音风格的中文标题、简介、话题标签和封面钩子建议。
- **灵活的 AI 模型引擎**：支持本地或自定义 **OpenAI Responses API / Chat Completions** 兼容网关（如 Ollama、LM Studio、vLLM、One-API 等，支持无密钥本地调用），同时兼容 Gemini API。
- **极简本地单文件运行**：前端打包后通过 `go:embed` 直接内嵌进单个 Go 可执行程序（`doupulse-windows-amd64.exe`），双击即可运行，无需 Electron，占用低、数据完全保存在本地 SQLite 数据库。

---

## 目录结构

```text
.
├── src/                  # React 19 + TypeScript + Tailwind 前端界面
├── server.ts             # 本地开发/预览 Express 服务端
├── server/               # 预览模式数据存储与 AI 调用模块
├── go-backend/           # Go 单文件本地引擎（Gin + SQLite + go-rod）
│   ├── main.go           # HTTP API、定时排期与内嵌前端静态托管
│   └── internal/
│       ├── ai/           # OpenAI Responses / Chat Completions / Gemini 客户端
│       ├── db/           # 纯 Go SQLite (WAL 模式) 持久化层
│       └── douyin/       # 本机浏览器扫码登录、作品与评论同步引擎
├── scripts/
│   ├── build-standalone.ps1  # Windows 一键编译单文件 .exe 脚本
│   └── build-standalone.sh   # macOS / Linux 一键编译脚本
├── .env.example          # 环境变量示例模板
└── LICENSE               # MIT 开源协议
```

---

## 快速开始

### 方式一：编译本地单文件可执行程序（推荐）

编译环境要求：**Node.js 20+** 与 **Go 1.23+**，以及本机已安装的 Chrome 或 Microsoft Edge 浏览器。

#### Windows (PowerShell)

```powershell
# 1. 拉取或解压源码进入项目目录
cd Doumai-Workstation-main

# 2. 一键构建前端并编译单文件可执行程序
.\scripts\build-standalone.ps1
```

编译完成后，直接双击运行：

```text
release\doupulse-windows-amd64.exe
```

程序默认以**无黑框静默后台模式**启动本地服务 `http://127.0.0.1:8088` 并自动打开浏览器：
- **随时重新唤起**：关闭浏览器标签页后，再次双击 `doupulse-windows-amd64.exe` 会直接重新打开工作台，不会重复启动进程。
- **一键优雅退出**：在网页左下角侧边栏点击「退出本地服务」即可安全停止后台进程。
- **日志与调试**：运行日志自动写入 `./data/doupulse.log`；如需带命令行窗口调试，可运行 `.\scripts\build-standalone.ps1 -Console` 编译调试版。

#### macOS / Linux

```bash
chmod +x ./scripts/build-standalone.sh
./scripts/build-standalone.sh

# 运行生成的单文件程序
./release/doupulse-*
```

#### 常用启动参数

```bash
./doupulse-windows-amd64.exe -addr 127.0.0.1:8088 -data ./data
# 可选：-no-browser 启动时不自动打开浏览器
```

### 方式二：前端开发模式（Node.js + Vite）

```bash
npm install
cp .env.example .env
npm run dev
```

访问 `http://localhost:3000` 即可进入开发预览界面。

---

## 环境变量说明

所有密钥均通过环境变量或运行时内存读取，不会写入源码或数据库。参考 [`.env.example`](./.env.example)：

| 变量名 | 是否必填 | 说明 |
| --- | --- | --- |
| `OPENAI_GATEWAY_API_KEY` | 可选 | 自定义 OpenAI Responses / Chat Completions 网关的 Bearer Token；连接本地 Ollama / LM Studio 时可留空 |
| `GEMINI_API_KEY` | 可选 | 使用内置 Gemini 模式时配置 |
| `DOUPULSE_ADDR` | 可选 | Go 引擎监听地址，默认 `127.0.0.1:8088` |
| `DOUPULSE_DATA_DIR` | 可选 | SQLite 与浏览器配置存放目录，默认 `./data` |
| `DOUPULSE_CHROMIUM_PATH` | 可选 | 手动指定本机 Chrome / Edge 可执行文件路径（默认自动检测） |

---

## 安全与隐私说明

- **本地优先（Local-First）**：你的抖音登录 Cookie、作品缓存和 SQLite 数据库全部保存在本机 `./data/` 目录下，不会上传至任何第三方服务器。
- **仅限本机回环使用**：服务默认仅绑定 `127.0.0.1:8088`，并内置来源校验与跨站请求拦截。**请勿将本程序端口直接暴露到公网**，本工具面向个人单机使用，未设计多用户账号鉴权体系。
- **请勿提交个人数据**：`.gitignore` 已屏蔽 `.env*`、`data/`、`chromium-profile/`、`*.db`、`*.exe` 等目录和文件；二次开发或自行打包分发时，请务必不要打包你本机的 `data/` 目录。

---

## 免责声明与开源协议

1. **仅供个人学习与本地辅助管理使用**：本项目为开源的个人自媒体效率工具，与抖音（Douyin）或字节跳动（ByteDance）无任何官方关联。
2. **合规使用**：请严格遵守抖音平台服务条款与创作者中心规范，合理控制同步频率，禁止用于任何违规批量营销、骚扰、恶意爬虫或侵犯他人隐私的行为。使用本项目产生的任何后果由使用者自行承担。
3. **接口变动提示**：作品与评论同步依赖创作者中心网页端结构，如平台升级导致字段变化或触发风控验证，需按最新页面结构调整或手动完成校验。
4. **开源协议**：本项目基于 [MIT License](./LICENSE) 开源，欢迎提交 Issue 与 Pull Request。
