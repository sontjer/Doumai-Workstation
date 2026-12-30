import { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  FileCode2,
  RefreshCw,
  Save,
  Server,
} from 'lucide-react';
import type { BridgeConfig } from '../types/studio';
import { studioApi } from '../services/api';

interface GoBridgeViewProps {
  bridgeConfig: BridgeConfig;
  onConfigUpdated: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
}

export function GoBridgeView({
  bridgeConfig,
  onConfigUpdated,
  onNotify,
}: GoBridgeViewProps) {
  const [goServerUrl, setGoServerUrl] = useState(bridgeConfig.goServerUrl);
  const [chromiumPath, setChromiumPath] = useState(bridgeConfig.chromiumPath);
  const [dataDir, setDataDir] = useState(bridgeConfig.dataDir);
  const [headless, setHeadless] = useState(bridgeConfig.headless);
  const [saving, setSaving] = useState(false);

  const [probeState, setProbeState] = useState<'idle' | 'checking' | 'online' | 'offline'>('idle');
  const [probeMessage, setProbeMessage] = useState('');

  const [goFiles, setGoFiles] = useState<string[]>([]);
  const [activeFile, setActiveFile] = useState<string>('');
  const [fileContent, setFileContent] = useState<string>('');
  const [loadingFile, setLoadingFile] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setGoServerUrl(bridgeConfig.goServerUrl);
    setChromiumPath(bridgeConfig.chromiumPath);
    setDataDir(bridgeConfig.dataDir);
    setHeadless(bridgeConfig.headless);
  }, [bridgeConfig]);

  useEffect(() => {
    studioApi
      .listGoFiles()
      .then((res) => {
        setGoFiles(res.files);
        if (res.files.length > 0) {
          const defaultFile = res.files.includes('README.md')
            ? 'README.md'
            : res.files[0];
          setActiveFile(defaultFile);
        }
      })
      .catch(() => {
        setGoFiles([]);
      });
  }, []);

  useEffect(() => {
    if (!activeFile) return;
    setLoadingFile(true);
    studioApi
      .getGoFileContent(activeFile)
      .then((res) => setFileContent(res.content))
      .catch(() => setFileContent('// 无法读取该文件内容'))
      .finally(() => setLoadingFile(false));
  }, [activeFile]);

  const handleSaveConfig = async () => {
    setSaving(true);
    try {
      await studioApi.updateBridgeConfig({
        goServerUrl,
        chromiumPath,
        dataDir,
        headless,
      });
      await onConfigUpdated();
      onNotify('本地 Go 引擎桥接配置已保存。', 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存配置失败', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleProbeLocalGo = async () => {
    setProbeState('checking');
    setProbeMessage('');
    try {
      const cleaned = goServerUrl.replace(/\/+$/, '');
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), 3000);
      const res = await fetch(`${cleaned}/api/health`, { signal: controller.signal });
      clearTimeout(timer);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const json = await res.json();
      setProbeState('online');
      setProbeMessage(`已连通本机 Go 引擎（${json.engine || 'go-gin-sqlite-rod'}）`);
    } catch {
      setProbeState('offline');
      setProbeMessage(
        '未检测到本机运行的 Go 进程。请先按下方源码指南在本机执行 go build 并启动 doupulse-server。'
      );
    }
  };

  const handleCopyCode = async () => {
    if (!fileContent) return;
    try {
      await navigator.clipboard.writeText(fileContent);
      setCopied(true);
      onNotify(`已复制 ${activeFile} 内容到剪贴板。`, 'success');
      setTimeout(() => setCopied(false), 1800);
    } catch {
      onNotify('剪贴板复制失败，请手动选中复制。', 'error');
    }
  };

  return (
    <div className="space-y-6">
      {/* Architecture & Bridge Settings */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5 space-y-5">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-white/[0.08] pb-4">
          <div>
            <h3 className="text-sm font-semibold text-white">
              Go 轻量级本地引擎配置（Gin + SQLite + go-rod）
            </h3>
            <p className="text-xs text-[#64748B] mt-1">
              替代笨重 Electron 客户端，编译后单文件即可在本地常驻运行，负责本机 Chromium 扫码保活、SQLite 持久化与定时发布调度
            </p>
          </div>

          <button
            type="button"
            onClick={handleProbeLocalGo}
            disabled={probeState === 'checking'}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer"
          >
            <RefreshCw
              className={`w-3.5 h-3.5 ${probeState === 'checking' ? 'animate-spin' : ''}`}
            />
            检测本机 Go 服务连通性
          </button>
        </div>

        {probeMessage && (
          <div
            className={`px-4 py-3 rounded-lg text-xs border ${
              probeState === 'online'
                ? 'bg-[#22C55E]/10 border-[#22C55E]/30 text-[#86EFAC]'
                : 'bg-[#F59E0B]/10 border-[#F59E0B]/30 text-[#FCD34D]'
            }`}
          >
            {probeMessage}
          </div>
        )}

        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div>
            <label className="block text-xs text-[#94A3B8] mb-1.5">
              本机 Go 监听地址（仅限回环）
            </label>
            <input
              type="text"
              value={goServerUrl}
              onChange={(e) => setGoServerUrl(e.target.value)}
              placeholder="http://127.0.0.1:8088"
              className="w-full px-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
            />
          </div>

          <div>
            <label className="block text-xs text-[#94A3B8] mb-1.5">
              本地 SQLite 与登录态目录
            </label>
            <input
              type="text"
              value={dataDir}
              onChange={(e) => setDataDir(e.target.value)}
              placeholder="./data"
              className="w-full px-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
            />
          </div>

          <div>
            <label className="block text-xs text-[#94A3B8] mb-1.5">
              自定义本机 Chrome / Chromium 路径（选填）
            </label>
            <input
              type="text"
              value={chromiumPath}
              onChange={(e) => setChromiumPath(e.target.value)}
              placeholder="留空则由 go-rod 自动探测系统浏览器"
              className="w-full px-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
            />
          </div>
        </div>

        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pt-2">
          <label className="inline-flex items-center gap-2 text-xs text-[#CBD5E1] cursor-pointer">
            <input
              type="checkbox"
              checked={headless}
              onChange={(e) => setHeadless(e.target.checked)}
              className="accent-[#FE2C55] cursor-pointer"
            />
            <span>定时发布时默认启用无头模式（扫码登录时会自动弹出可见窗口）</span>
          </label>

          <button
            type="button"
            onClick={handleSaveConfig}
            disabled={saving}
            className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer"
          >
            <Save className="w-3.5 h-3.5" />
            {saving ? '保存中...' : '保存桥接配置'}
          </button>
        </div>
      </section>

      {/* Go Source Browser */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl overflow-hidden">
        <div className="px-5 py-4 border-b border-white/[0.08] flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Server className="w-4 h-4 text-[#25F4EE]" />
            <h3 className="text-sm font-semibold text-white">
              配套 Go 本地后端源码包（go-backend）
            </h3>
          </div>
          <button
            type="button"
            onClick={handleCopyCode}
            disabled={!fileContent}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md transition-colors whitespace-nowrap cursor-pointer"
          >
            {copied ? (
              <Check className="w-3.5 h-3.5 text-[#22C55E]" />
            ) : (
              <Copy className="w-3.5 h-3.5" />
            )}
            {copied ? '已复制当前源码' : '复制当前文件内容'}
          </button>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-12 min-h-[420px]">
          <div className="lg:col-span-3 border-b lg:border-b-0 lg:border-r border-white/[0.08] bg-[#0F131B] p-3 space-y-1">
            {goFiles.map((file) => (
              <button
                key={file}
                type="button"
                onClick={() => setActiveFile(file)}
                className={`w-full flex items-center gap-2 px-3 py-2 rounded-md text-left text-xs font-mono transition-colors cursor-pointer ${
                  activeFile === file
                    ? 'bg-[#1A202C] text-white'
                    : 'text-[#94A3B8] hover:text-white hover:bg-white/[0.03]'
                }`}
              >
                <FileCode2 className="w-3.5 h-3.5 shrink-0 text-[#64748B]" />
                <span className="truncate">{file}</span>
              </button>
            ))}
          </div>

          <div className="lg:col-span-9 bg-[#0B0D11] p-4 overflow-x-auto max-h-[520px] overflow-y-auto">
            {loadingFile ? (
              <div className="text-xs text-[#64748B] font-mono">读取源码中...</div>
            ) : (
              <pre className="text-xs font-mono text-[#CBD5E1] leading-relaxed whitespace-pre">
                <code>{fileContent}</code>
              </pre>
            )}
          </div>
        </div>
      </section>
    </div>
  );
}
