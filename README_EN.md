<p align="center">
  <img src="./public/assets/sontjer-logo.png" alt="SONTJER" height="44" />
</p>

<h1 align="center">DouPulse Studio · 抖脉工作台</h1>

<p align="center">
  <strong>Local-first, single-binary creator workstation for Douyin (抖音)</strong><br />
  Creator Analytics · Local QR Login Sync · Comment Workbench · AI Batch Copywriting · Publish Scheduling
</p>

<p align="center">
  <a href="./README.md">简体中文</a> | <strong>English</strong>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/Frontend-React%2019%20%2B%20TypeScript%20%2B%20Tailwind-38bdf8" alt="Frontend" />
  <img src="https://img.shields.io/badge/Engine-Go%201.23%20%2B%20SQLite%20%2B%20Rod-00ADD8" alt="Go Engine" />
  <img src="https://img.shields.io/badge/Local--First-127.0.0.1-10b981" alt="Local First" />
</p>

---

## Key Features

- **Real Local QR Login & Session Persistence**: Launches your local Chromium/Edge browser for Douyin Creator Center QR sign-in, persists the browser profile locally, and automatically syncs your creator profile, published videos, and comments without manual account input.
- **Creator Overview & Video Library**: Track followers, likes, views, favorites, and engagement metrics with search and sorting.
- **Comment Management Workbench**: Aggregate comments across videos, filter by reply status or sentiment, save reply drafts, and generate multi-tone AI reply suggestions.
- **AI Batch Copywriting**: Generate Douyin-style Chinese titles, descriptions, hashtags, and cover hook tips directly from local video filenames.
- **Flexible AI Providers**: Supports local or custom **OpenAI Responses API / Chat Completions** gateways (Ollama, LM Studio, vLLM, One-API, including keyless local endpoints) as well as Gemini API.
- **Single-Binary Desktop Experience**: Compiles the React frontend into a single standalone Go executable via `go:embed` (`doupulse-windows-amd64.exe`). No Electron overhead—lightweight and backed by local SQLite.

---

## Project Structure

```text
.
├── src/                  # React 19 + TypeScript + Tailwind CSS frontend
├── server.ts             # Local dev/preview Express server
├── server/               # Preview storage & AI gateway helpers
├── go-backend/           # Standalone single-binary Go engine (Gin + SQLite + go-rod)
│   ├── main.go           # HTTP API, local scheduler, and embedded frontend server
│   └── internal/
│       ├── ai/           # OpenAI Responses / Chat Completions / Gemini client
│       ├── db/           # Pure-Go SQLite (WAL mode) persistence layer
│       └── douyin/       # Local browser QR login, video & comment sync engine
├── scripts/
│   ├── build-standalone.ps1  # Windows one-click single-binary build script
│   └── build-standalone.sh   # macOS / Linux one-click build script
├── .env.example          # Environment variable template
└── LICENSE               # MIT License
```

---

## Quick Start

### Option 1: Build the Standalone Single-Binary Executable (Recommended)

Prerequisites: **Node.js 20+**, **Go 1.23+**, and a local installation of Google Chrome or Microsoft Edge.

#### Windows (PowerShell)

```powershell
# 1. Enter the project directory
cd Doumai-Workstation-main

# 2. Build the frontend and compile the standalone executable
.\scripts\build-standalone.ps1
```

Once built, double-click:

```text
release\doupulse-windows-amd64.exe
```

By default, the Windows executable launches silently in the background (no console window) at `http://127.0.0.1:8088` and opens your browser automatically:
- **Single-Instance Wakeup**: If you close the browser tab, double-clicking `doupulse-windows-amd64.exe` again immediately reopens the dashboard without spawning duplicate processes.
- **Graceful Exit**: Click **退出本地服务** at the bottom-left of the sidebar to stop the background server cleanly.
- **Logs & Debug Mode**: Logs are written automatically to `./data/doupulse.log`. To build with a visible console window for debugging, run `.\scripts\build-standalone.ps1 -Console`.

#### macOS / Linux

```bash
chmod +x ./scripts/build-standalone.sh
./scripts/build-standalone.sh

# Run the compiled single binary
./release/doupulse-*
```

#### CLI Flags

```bash
./doupulse-windows-amd64.exe -addr 127.0.0.1:8088 -data ./data
# Optional: -no-browser to skip auto-opening the browser
```

### Option 2: Frontend Development Mode (Node.js + Vite)

```bash
npm install
cp .env.example .env
npm run dev
```

Open `http://localhost:3000` in your browser.

---

## Environment Variables

Secrets are loaded strictly from environment variables or process memory and are never written to source code or SQLite. See [`.env.example`](./.env.example):

| Variable | Required | Description |
| --- | --- | --- |
| `OPENAI_GATEWAY_API_KEY` | Optional | Bearer token for custom OpenAI Responses / Chat Completions gateways; leave empty for keyless local gateways (Ollama, LM Studio, local vLLM) |
| `GEMINI_API_KEY` | Optional | API key when using the built-in Gemini provider |
| `DOUPULSE_ADDR` | Optional | Go engine listen address (default: `127.0.0.1:8088`) |
| `DOUPULSE_DATA_DIR` | Optional | Directory for SQLite DB and Chromium profile (default: `./data`) |
| `DOUPULSE_CHROMIUM_PATH` | Optional | Custom path to local Chrome/Edge binary (auto-detected by default) |

---

## Security & Privacy

- **Local-First Architecture**: Your Douyin browser session, synced content, and SQLite database stay strictly on your local machine under `./data/` and are never uploaded to third-party servers.
- **Loopback Only**: The server binds to `127.0.0.1:8088` by default and enforces strict loopback origin and cross-site request checks. **Do not expose port `8088` directly to the public internet**—this app is built for single-user local desktop use without multi-user authentication.
- **Keep Personal Data Out of Git**: `.gitignore` excludes `.env*`, `data/`, `chromium-profile/`, `*.db`, and compiled binaries. Never bundle your local `./data/` directory when sharing builds.

---

## Disclaimer & License

1. **Personal Local Use Only**: DouPulse Studio is an independent open-source productivity tool and is not affiliated with, endorsed by, or sponsored by Douyin or ByteDance.
2. **Responsible Usage**: Users must comply with Douyin's Terms of Service and Creator Center policies. Do not use this project for spam, abusive automation, unauthorized scraping, or privacy violations. You assume full responsibility for how you use this software.
3. **Platform Changes**: Syncing relies on Douyin Creator Center web interfaces, which may change or trigger verification challenges over time.
4. **License**: Released under the [MIT License](./LICENSE). Issues and pull requests are welcome.
