import { useEffect, useState } from 'react';
import {
  CheckCircle2,
  Cpu,
  Eye,
  EyeOff,
  Globe,
  KeyRound,
  Loader2,
  Play,
  Save,
  Trash2,
} from 'lucide-react';
import type { AIConfig, AIProvider, CopyStyle, OpenAIProtocol } from '../types/studio';
import { studioApi } from '../services/api';

interface AiConfigViewProps {
  aiConfig: AIConfig;
  onConfigUpdated: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
}

const LOCAL_PRESETS: Array<{
  label: string;
  baseUrl: string;
  model: string;
  protocol: OpenAIProtocol;
}> = [
  {
    label: 'Ollama 本机',
    baseUrl: 'http://127.0.0.1:11434/v1',
    model: 'qwen2.5:14b',
    protocol: 'responses',
  },
  {
    label: 'LM Studio 本机',
    baseUrl: 'http://127.0.0.1:1234/v1',
    model: 'qwen2.5-14b-instruct',
    protocol: 'responses',
  },
  {
    label: 'vLLM / SGLang 本机',
    baseUrl: 'http://127.0.0.1:8000/v1',
    model: 'Qwen/Qwen2.5-14B-Instruct',
    protocol: 'responses',
  },
  {
    label: 'LiteLLM / One-API 网关',
    baseUrl: 'http://127.0.0.1:4000/v1',
    model: 'gpt-4.1-mini',
    protocol: 'responses',
  },
];

const STYLE_OPTIONS: Array<{ value: CopyStyle; label: string }> = [
  { value: 'tutorial', label: '干货教程' },
  { value: 'vlog', label: '日常 Vlog' },
  { value: 'story', label: '悬念反转' },
  { value: 'review', label: '好物测评' },
];

export function AiConfigView({
  aiConfig,
  onConfigUpdated,
  onNotify,
}: AiConfigViewProps) {
  const [provider, setProvider] = useState<AIProvider>(aiConfig.provider);
  const [baseUrl, setBaseUrl] = useState(aiConfig.baseUrl);
  const [protocol, setProtocol] = useState<OpenAIProtocol>(aiConfig.protocol);
  const [model, setModel] = useState(aiConfig.model);
  const [defaultStyle, setDefaultStyle] = useState<CopyStyle>(aiConfig.defaultStyle);
  const [customInstructions, setCustomInstructions] = useState(aiConfig.customInstructions);
  const [timeoutSec, setTimeoutSec] = useState(aiConfig.timeoutSec);
  const [gatewayKeyInput, setGatewayKeyInput] = useState('');
  const [showGatewayKey, setShowGatewayKey] = useState(false);

  const [saving, setSaving] = useState(false);
  const [clearingKey, setClearingKey] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{
    ok: boolean;
    message: string;
    detail?: string;
  } | null>(null);

  useEffect(() => {
    setProvider(aiConfig.provider);
    setBaseUrl(aiConfig.baseUrl);
    setProtocol(aiConfig.protocol);
    setModel(aiConfig.model);
    setDefaultStyle(aiConfig.defaultStyle);
    setCustomInstructions(aiConfig.customInstructions);
    setTimeoutSec(aiConfig.timeoutSec);
  }, [aiConfig]);

  const resolvedEndpoint =
    provider === 'gemini'
      ? 'Gemini Interactions API · gemini-helium（服务端内置）'
      : `POST ${baseUrl.replace(/\/+$/, '') || 'http://127.0.0.1:11434/v1'}/${
          protocol === 'chat-completions' ? 'chat/completions' : 'responses'
        }`;

  const handleSave = async () => {
    setSaving(true);
    try {
      const res = await studioApi.updateAIConfig({
        provider,
        baseUrl,
        protocol,
        model,
        defaultStyle,
        customInstructions,
        timeoutSec,
        ...(gatewayKeyInput.trim() ? { gatewayApiKey: gatewayKeyInput.trim() } : {}),
      });
      setGatewayKeyInput('');
      setShowGatewayKey(false);
      await onConfigUpdated();
      onNotify(res.message, 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存 AI 配置失败', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleClearGatewayKey = async () => {
    setClearingKey(true);
    try {
      await studioApi.updateAIConfig({ clearGatewayKey: true });
      setGatewayKeyInput('');
      await onConfigUpdated();
      onNotify('已清除服务端运行时缓存的网关 Key。', 'info');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '清除网关 Key 失败', 'error');
    } finally {
      setClearingKey(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await studioApi.testAIConnection({
        provider,
        baseUrl,
        protocol,
        model,
        timeoutSec,
        ...(gatewayKeyInput.trim() ? { gatewayApiKey: gatewayKeyInput.trim() } : {}),
      });
      setTestResult({
        ok: true,
        message: `连通成功 · ${res.model} · 耗时 ${res.latencyMs}ms`,
        detail: `${res.endpoint} — 返回：${res.sampleOutput}`,
      });
      onNotify('AI 模型网关连通测试通过。', 'success');
    } catch (err) {
      const message = err instanceof Error ? err.message : '连通测试失败';
      setTestResult({
        ok: false,
        message: '连通测试未通过',
        detail: message,
      });
      onNotify(message, 'error');
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="space-y-6">
      {/* Provider Selection */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5 space-y-4">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-white">选择 AI 推理后端</h3>
            <p className="text-xs text-[#64748B] mt-0.5">
              用于根据上传的视频文件名自动生成标题、简介、话题标签及评论快捷回复
            </p>
          </div>
          <span className="font-mono text-xs text-[#25F4EE] truncate max-w-md">
            {resolvedEndpoint}
          </span>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <button
            type="button"
            onClick={() => setProvider('openai-responses')}
            className={`text-left p-4 rounded-xl border transition-colors cursor-pointer space-y-1.5 ${
              provider === 'openai-responses'
                ? 'bg-[#1A202C] border-[#25F4EE]/60'
                : 'bg-[#0B0D11] border-white/[0.08] hover:border-white/20'
            }`}
          >
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm font-semibold text-white">
                <Cpu className="w-4 h-4 text-[#25F4EE]" />
                <span>本地 / 自定义 OpenAI Responses 网关</span>
              </div>
              {provider === 'openai-responses' && (
                <span className="text-xs font-medium text-[#25F4EE]">当前选中</span>
              )}
            </div>
            <p className="text-xs text-[#94A3B8] leading-relaxed">
              自定义本地或自托管模型网关 Base URL（如 Ollama、LM Studio、vLLM、LiteLLM），原生支持 OpenAI Responses API（<code className="font-mono text-[#E2E8F0]">/responses</code>）与结构化 JSON 输出。
            </p>
          </button>

          <button
            type="button"
            onClick={() => setProvider('gemini')}
            className={`text-left p-4 rounded-xl border transition-colors cursor-pointer space-y-1.5 ${
              provider === 'gemini'
                ? 'bg-[#1A202C] border-[#FE2C55]/70'
                : 'bg-[#0B0D11] border-white/[0.08] hover:border-white/20'
            }`}
          >
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm font-semibold text-white">
                <Globe className="w-4 h-4 text-[#FE2C55]" />
                <span>内置 Gemini 模型（开箱即用）</span>
              </div>
              {provider === 'gemini' && (
                <span className="text-xs font-medium text-[#FE2C55]">当前选中</span>
              )}
            </div>
            <p className="text-xs text-[#94A3B8] leading-relaxed">
              通过服务端 Interactions API 直接调用 <code className="font-mono text-[#E2E8F0]">gemini-helium</code>，无需配置本地模型服务即可立即体验单条与批量文案生成。
            </p>
          </button>
        </div>
      </section>

      {/* Local / OpenAI Responses Gateway Configuration */}
      {provider === 'openai-responses' && (
        <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5 space-y-5">
          <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3 border-b border-white/[0.08] pb-4">
            <div>
              <h3 className="text-sm font-semibold text-white">
                本地化模型网关与 OpenAI Responses 参数
              </h3>
              <p className="text-xs text-[#64748B] mt-0.5">
                快捷填入常见本机模型引擎地址，或输入你的自建 OpenAI 兼容网关 Base URL
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {LOCAL_PRESETS.map((preset) => (
                <button
                  key={preset.label}
                  type="button"
                  onClick={() => {
                    setBaseUrl(preset.baseUrl);
                    setModel(preset.model);
                    setProtocol(preset.protocol);
                  }}
                  className="px-2.5 py-1.5 text-xs text-[#CBD5E1] hover:text-white bg-[#0B0D11] hover:bg-[#1A202C] border border-white/10 rounded-md transition-colors whitespace-nowrap cursor-pointer"
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-12 gap-4">
            <div className="md:col-span-6">
              <label className="block text-xs text-[#94A3B8] mb-1.5">
                模型网关 Base URL（包含 /v1）
              </label>
              <input
                type="text"
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
                placeholder="例如：http://127.0.0.1:11434/v1"
                className="w-full px-3.5 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>

            <div className="md:col-span-4">
              <label className="block text-xs text-[#94A3B8] mb-1.5">
                模型名称（Model ID）
              </label>
              <input
                type="text"
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder="例如：qwen2.5:14b / gpt-4.1-mini"
                className="w-full px-3.5 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>

            <div className="md:col-span-2">
              <label className="block text-xs text-[#94A3B8] mb-1.5">
                超时（秒）
              </label>
              <input
                type="number"
                min={5}
                max={120}
                value={timeoutSec}
                onChange={(e) => setTimeoutSec(Number(e.target.value) || 45)}
                className="w-full px-3 py-2 text-xs font-mono tabular-nums bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-12 gap-4 items-start">
            <div className="md:col-span-5 space-y-1.5">
              <label className="block text-xs text-[#94A3B8]">请求协议格式</label>
              <div className="grid grid-cols-2 gap-1 p-1 bg-[#0B0D11] border border-white/[0.08] rounded-lg">
                <button
                  type="button"
                  onClick={() => setProtocol('responses')}
                  className={`py-1.5 px-3 text-xs font-mono rounded-md transition-colors cursor-pointer whitespace-nowrap ${
                    protocol === 'responses'
                      ? 'bg-[#1A202C] text-[#25F4EE] font-medium'
                      : 'text-[#94A3B8] hover:text-white'
                  }`}
                >
                  OpenAI Responses
                </button>
                <button
                  type="button"
                  onClick={() => setProtocol('chat-completions')}
                  className={`py-1.5 px-3 text-xs font-mono rounded-md transition-colors cursor-pointer whitespace-nowrap ${
                    protocol === 'chat-completions'
                      ? 'bg-[#1A202C] text-white font-medium'
                      : 'text-[#94A3B8] hover:text-white'
                  }`}
                >
                  Chat Completions
                </button>
              </div>
            </div>

            <div className="md:col-span-7 space-y-1.5">
              <div className="flex items-center justify-between gap-2 text-xs">
                <label className="text-[#94A3B8] inline-flex items-center gap-1.5">
                  <KeyRound className="w-3.5 h-3.5 text-[#64748B]" />
                  <span>模型网关访问 Key（Bearer Token，免密本地网关可留空）</span>
                </label>
                {aiConfig.gatewayKeySource === 'runtime' && (
                  <button
                    type="button"
                    onClick={handleClearGatewayKey}
                    disabled={clearingKey}
                    className="inline-flex items-center gap-1 text-[11px] text-[#EF4444] hover:underline whitespace-nowrap shrink-0 cursor-pointer"
                  >
                    <Trash2 className="w-3 h-3" />
                    清除已存 Key
                  </button>
                )}
              </div>

              <div className="relative">
                <input
                  type={showGatewayKey ? 'text' : 'password'}
                  autoComplete="off"
                  value={gatewayKeyInput}
                  onChange={(e) => setGatewayKeyInput(e.target.value)}
                  placeholder={
                    aiConfig.gatewayKeyMasked
                      ? `已配置（${aiConfig.gatewayKeyMasked}），重新输入可覆盖`
                      : '输入自建或第三方 OpenAI Responses 网关访问 Key（如 sk-...）'
                  }
                  className="w-full pl-3.5 pr-10 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
                />
                <button
                  type="button"
                  onClick={() => setShowGatewayKey((v) => !v)}
                  aria-label={showGatewayKey ? '隐藏密钥' : '显示密钥'}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-[#64748B] hover:text-white cursor-pointer"
                >
                  {showGatewayKey ? (
                    <EyeOff className="w-3.5 h-3.5" />
                  ) : (
                    <Eye className="w-3.5 h-3.5" />
                  )}
                </button>
              </div>

              <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-[#64748B]">
                <span>
                  当前鉴权状态：
                  {aiConfig.gatewayKeySource === 'runtime' ? (
                    <span className="text-[#22C55E] font-mono">
                      已配置运行时 Key（{aiConfig.gatewayKeyMasked}）
                    </span>
                  ) : aiConfig.gatewayKeySource === 'env' ? (
                    <span className="text-[#25F4EE] font-mono">
                      服务端环境变量（{aiConfig.gatewayKeyMasked}）
                    </span>
                  ) : (
                    <span className="text-[#94A3B8]">免密直连模式</span>
                  )}
                </span>
                <span aria-hidden="true">·</span>
                <span>仅留存服务端内存，不写入浏览器缓存或明文配置</span>
              </div>
            </div>
          </div>
        </section>
      )}

      {/* Copywriting Persona & Defaults */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5 space-y-4">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-semibold text-white">
              抖音文案默认偏好与创作者人设指令
            </h3>
            <p className="text-xs text-[#64748B] mt-0.5">
              全局生效于单条/批量文件名生文与评论区回复草稿，适用于所有模型后端
            </p>
          </div>
          <div className="flex items-center gap-1 p-1 bg-[#0B0D11] border border-white/[0.08] rounded-lg self-start">
            {STYLE_OPTIONS.map((opt) => (
              <button
                key={opt.value}
                type="button"
                onClick={() => setDefaultStyle(opt.value)}
                className={`px-2.5 py-1 text-xs rounded-md transition-colors whitespace-nowrap cursor-pointer ${
                  defaultStyle === opt.value
                    ? 'bg-[#1A202C] text-white font-medium'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>

        <div>
          <label className="block text-xs text-[#94A3B8] mb-1.5">
            附加提示词 / 频道口吻约束（选填）
          </label>
          <textarea
            rows={3}
            maxLength={400}
            value={customInstructions}
            onChange={(e) => setCustomInstructions(e.target.value)}
            placeholder="例如：我是数码摄影领域创作者，标题保持克制专业，不要使用过多感叹号和夸张营销词，每条视频固定附带一个摄影相关话题。"
            className="w-full px-3.5 py-2.5 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60 resize-none leading-relaxed"
          />
        </div>

        {testResult && (
          <div
            className={`px-4 py-3 rounded-lg border text-xs space-y-1 ${
              testResult.ok
                ? 'bg-[#22C55E]/10 border-[#22C55E]/30 text-[#86EFAC]'
                : 'bg-[#EF4444]/10 border-[#EF4444]/30 text-[#FCA5A5]'
            }`}
          >
            <div className="flex items-center gap-1.5 font-medium">
              {testResult.ok && <CheckCircle2 className="w-3.5 h-3.5" />}
              <span>{testResult.message}</span>
            </div>
            {testResult.detail && (
              <div className="font-mono text-[11px] opacity-90 break-all">
                {testResult.detail}
              </div>
            )}
          </div>
        )}

        <div className="pt-2 flex flex-wrap items-center justify-end gap-3">
          <button
            type="button"
            onClick={handleTest}
            disabled={testing}
            className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
          >
            {testing ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <Play className="w-3.5 h-3.5" />
            )}
            {testing ? '测试连通中...' : '测试当前配置连通性'}
          </button>

          <button
            type="button"
            onClick={handleSave}
            disabled={saving}
            className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
          >
            <Save className="w-3.5 h-3.5" />
            {saving ? '保存中...' : '保存 AI 配置'}
          </button>
        </div>
      </section>
    </div>
  );
}
