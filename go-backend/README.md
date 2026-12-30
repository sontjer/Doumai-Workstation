# 抖脉工作台（DouPulse Studio）— 单文件独立程序构建指南

本目录基于 **Go 1.23 + Gin + 纯 Go SQLite + go-rod + `//go:embed`** 构建，可将整个 React 前端界面直接打包进**单个可执行文件**中（无需 Node.js、无需 Electron、无需附带 `dist` 目录），双击即可在本地启动并自动打开浏览器。

## 一键打包成独立可执行程序

### macOS / Linux
在项目根目录执行：
```bash
chmod +x scripts/build-standalone.sh
./scripts/build-standalone.sh
```
生成产物：`release/doupulse-<os>-<arch>`（单文件可直接拷到任意目录运行）。

### Windows (PowerShell)
在项目根目录执行：
```powershell
.\scripts\build-standalone.ps1
```
生成产物：`release\doupulse-windows-amd64.exe`（双击运行即可自动打开本地工作台）。

## 运行参数（可选）

```bash
# 自定义监听地址、数据存储目录或禁止自动打开浏览器
./doupulse-server -addr 127.0.0.1:8088 -data ./data
./doupulse-server -no-browser
```

启动后访问 `http://127.0.0.1:8088`，即可在左侧 **「AI 模型配置」** 中直接设置你的本地模型网关 Base URL（OpenAI Responses `/responses` 或 `/chat/completions`）、模型名称与访问 Key。数据自动保存在可执行程序同级的 `./data/doupulse.db` 中。
