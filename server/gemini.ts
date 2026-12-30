import { GoogleGenAI } from '@google/genai';
import type { AIConfig, CopyStyle, GeneratedCopyResult } from '../src/types/studio.ts';

function getGeminiClient(): GoogleGenAI {
  const apiKey = process.env.GEMINI_API_KEY;
  if (!apiKey) {
    throw new Error('服务端未检测到 GEMINI_API_KEY，请在 Settings > Secrets 中配置，或切换至本地化 OpenAI Responses 网关。');
  }
  return new GoogleGenAI({
    apiKey,
    httpOptions: {
      headers: {
        'User-Agent': 'aistudio-build',
      },
    },
  });
}

const STYLE_GUIDES: Record<CopyStyle, string> = {
  tutorial: '干货教程风：标题直接给出结果、数字或避坑痛点；简介条理清晰并引导收藏关注。',
  vlog: '日常质感 Vlog 风：自然克制、有生活温度和画面感；简介简洁真诚并抛出互动话题。',
  story: '悬念剧情/经验反转风：标题制造好奇心与反差感；简介留白引出评论区讨论。',
  review: '深度测评/好物实测风：突出真实体验、优缺点对比与适用人群，避免夸大违禁词。',
};

function sanitizeFilename(filename: string): string {
  return filename
    .replace(/\.[a-zA-Z0-9]{2,5}$/, '')
    .replace(/[_-]+/g, ' ')
    .trim()
    .slice(0, 140);
}

function stripJsonCodeFence(raw: string): string {
  const trimmed = raw.trim();
  const fenced = trimmed.match(/^```(?:json)?\s*([\s\S]*?)\s*```$/i);
  if (fenced) return fenced[1].trim();
  const firstBrace = trimmed.indexOf('{');
  const lastBrace = trimmed.lastIndexOf('}');
  if (firstBrace >= 0 && lastBrace > firstBrace) {
    return trimmed.slice(firstBrace, lastBrace + 1);
  }
  return trimmed;
}

export function validateAiGatewayBaseUrl(rawUrl: string): string {
  const trimmed = rawUrl.trim().replace(/\/+$/, '');
  if (!trimmed) {
    throw new Error('本地或自定义 AI 网关 Base URL 不能为空。');
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error('AI 网关 Base URL 格式无效，请输入完整 http:// 或 https:// 地址。');
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error('AI 网关 Base URL 仅支持 http:// 或 https:// 协议。');
  }
  if (parsed.username || parsed.password) {
    throw new Error('请勿在 Base URL 中内嵌账号密码。');
  }
  const host = parsed.hostname.toLowerCase();
  // Block cloud metadata & link-local SSRF targets
  if (
    host === '169.254.169.254' ||
    host === 'metadata.google.internal' ||
    host === '0.0.0.0' ||
    host.startsWith('169.254.') ||
    host.startsWith('fe80:') ||
    host.startsWith('fc00:') ||
    host.startsWith('fd00:')
  ) {
    throw new Error('该网关主机地址属于受限内网元数据网段，已被安全策略拦截。');
  }
  return parsed.toString().replace(/\/+$/, '');
}

function extractOpenAIResponsesText(payload: unknown): string {
  if (!payload || typeof payload !== 'object') return '';
  const obj = payload as Record<string, unknown>;

  // 1. Direct convenience field in OpenAI Responses API
  if (typeof obj.output_text === 'string' && obj.output_text.trim()) {
    return obj.output_text.trim();
  }

  // 2. Standard OpenAI Responses API output[] array
  if (Array.isArray(obj.output)) {
    const chunks: string[] = [];
    for (const item of obj.output) {
      if (!item || typeof item !== 'object') continue;
      const entry = item as Record<string, unknown>;
      if (typeof entry.text === 'string') {
        chunks.push(entry.text);
      }
      if (Array.isArray(entry.content)) {
        for (const part of entry.content) {
          if (!part || typeof part !== 'object') continue;
          const p = part as Record<string, unknown>;
          if (
            (p.type === 'output_text' || p.type === 'text' || !p.type) &&
            typeof p.text === 'string'
          ) {
            chunks.push(p.text);
          }
        }
      }
    }
    if (chunks.length > 0) return chunks.join('').trim();
  }

  // 3. OpenAI Chat Completions fallback shape
  if (Array.isArray(obj.choices) && obj.choices.length > 0) {
    const first = obj.choices[0] as Record<string, unknown>;
    const msg = first?.message as Record<string, unknown> | undefined;
    if (typeof msg?.content === 'string') {
      return msg.content.trim();
    }
  }

  return '';
}

async function callOpenAIResponsesGateway(params: {
  config: AIConfig;
  gatewayToken?: string;
  systemInstruction: string;
  userPrompt: string;
  schemaName: string;
  schema: Record<string, unknown>;
}): Promise<string> {
  const baseUrl = validateAiGatewayBaseUrl(params.config.baseUrl);
  const model = params.config.model.trim();
  if (!model) {
    throw new Error('请先在 AI 配置中填写模型名称（例如 qwen2.5:14b、gpt-4.1-mini 等）。');
  }

  const endpoint =
    params.config.protocol === 'chat-completions'
      ? `${baseUrl}/chat/completions`
      : `${baseUrl}/responses`;

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  };
  const gatewayKey = params.gatewayToken?.trim() || process.env.OPENAI_GATEWAY_API_KEY?.trim();
  if (gatewayKey) {
    headers.Authorization = `Bearer ${gatewayKey}`;
  }

  const body =
    params.config.protocol === 'chat-completions'
      ? {
          model,
          messages: [
            {
              role: 'system',
              content: `${params.systemInstruction}\n请只输出合法的 JSON 对象，不要包含额外解释文本。`,
            },
            { role: 'user', content: params.userPrompt },
          ],
          response_format: { type: 'json_object' },
        }
      : {
          model,
          instructions: `${params.systemInstruction}\n请严格按照 JSON Schema 输出纯 JSON。`,
          input: params.userPrompt,
          text: {
            format: {
              type: 'json_schema',
              name: params.schemaName,
              strict: true,
              schema: params.schema,
            },
          },
        };

  const timeoutMs = Math.min(Math.max((params.config.timeoutSec || 45) * 1000, 5000), 120000);
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  try {
    const resp = await fetch(endpoint, {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
      signal: controller.signal,
    });
    const rawBody = await resp.text();
    if (!resp.ok) {
      let detail = rawBody.slice(0, 260);
      try {
        const parsedErr = JSON.parse(rawBody);
        detail = parsedErr?.error?.message || parsedErr?.message || detail;
      } catch {
        // Keep raw snippet
      }
      if (resp.status === 404 && params.config.protocol === 'responses') {
        throw new Error(
          `网关返回 404（${endpoint}）。若你的本地模型网关尚未支持 OpenAI Responses 接口，可在「AI 模型配置」中将协议切换为 Chat Completions (/chat/completions)。详情：${detail}`
        );
      }
      throw new Error(`AI 网关请求失败 (${resp.status})：${detail}`);
    }

    const json = JSON.parse(rawBody);
    const text = extractOpenAIResponsesText(json);
    if (!text) {
      throw new Error('AI 网关返回了空响应，请检查模型名称与网关日志。');
    }
    return stripJsonCodeFence(text);
  } catch (err) {
    if (err instanceof Error && err.name === 'AbortError') {
      throw new Error(`连接 AI 网关超时（>${Math.round(timeoutMs / 1000)}s），请确认本地模型服务已启动。`);
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

async function runStructuredJsonAI(params: {
  aiConfig: AIConfig;
  gatewayToken?: string;
  systemInstruction: string;
  userPrompt: string;
  schemaName: string;
  schema: Record<string, unknown>;
}): Promise<string> {
  const fullSystem = params.aiConfig.customInstructions?.trim()
    ? `${params.systemInstruction}\n创作者自定义人设与规则：${params.aiConfig.customInstructions.trim().slice(0, 400)}`
    : params.systemInstruction;

  if (params.aiConfig.provider === 'openai-responses') {
    return callOpenAIResponsesGateway({
      config: params.aiConfig,
      gatewayToken: params.gatewayToken,
      systemInstruction: fullSystem,
      userPrompt: params.userPrompt,
      schemaName: params.schemaName,
      schema: params.schema,
    });
  }

  const ai = getGeminiClient();
  const interaction = await ai.interactions.create({
    model: 'gemini-helium',
    system_instruction: fullSystem,
    input: params.userPrompt,
    store: false,
    generation_config: {
      thinking_level: 'low',
    },
    response_format: {
      type: 'text',
      mime_type: 'application/json',
      schema: params.schema,
    },
  });

  const rawText = interaction.output_text?.trim();
  if (!rawText) {
    throw new Error('AI 未返回有效内容，请稍后重试。');
  }
  return stripJsonCodeFence(rawText);
}

export async function testAIConnection(
  aiConfig: AIConfig,
  gatewayToken?: string
): Promise<{
  ok: boolean;
  provider: string;
  endpoint: string;
  model: string;
  latencyMs: number;
  sampleOutput: string;
}> {
  const started = Date.now();
  const schema = {
    type: 'object',
    properties: {
      status: { type: 'string' },
      greeting: { type: 'string' },
    },
    required: ['status', 'greeting'],
    additionalProperties: false,
  };

  const jsonText = await runStructuredJsonAI({
    aiConfig,
    gatewayToken,
    systemInstruction: '你是连接测试助手，请用极简中文返回 JSON。',
    userPrompt: '返回 status 为 "ok" 以及一句 12 字以内的中文连通确认 greeting。',
    schemaName: 'gateway_health_check',
    schema,
  });

  const parsed = JSON.parse(jsonText) as { greeting?: string };
  const baseUrl =
    aiConfig.provider === 'openai-responses'
      ? validateAiGatewayBaseUrl(aiConfig.baseUrl)
      : 'Gemini Interactions API (内置)';

  return {
    ok: true,
    provider: aiConfig.provider,
    endpoint:
      aiConfig.provider === 'openai-responses'
        ? `${baseUrl}/${aiConfig.protocol === 'chat-completions' ? 'chat/completions' : 'responses'}`
        : baseUrl,
    model: aiConfig.provider === 'openai-responses' ? aiConfig.model : 'gemini-helium',
    latencyMs: Date.now() - started,
    sampleOutput: String(parsed.greeting || '连通测试成功').slice(0, 60),
  };
}

export async function generateCopyFromFilename(params: {
  aiConfig: AIConfig;
  gatewayToken?: string;
  filename: string;
  style?: CopyStyle;
  extraContext?: string;
  durationSec?: number;
}): Promise<GeneratedCopyResult> {
  const cleanName = sanitizeFilename(params.filename);
  const styleKey: CopyStyle =
    params.style && STYLE_GUIDES[params.style]
      ? params.style
      : params.aiConfig.defaultStyle || 'tutorial';
  const durationHint =
    params.durationSec && params.durationSec > 0
      ? `视频时长约 ${Math.round(params.durationSec)} 秒。`
      : '';
  const extraHint = params.extraContext?.trim()
    ? `创作者补充说明：${params.extraContext.trim().slice(0, 300)}`
    : '';

  const schema = {
    type: 'object',
    properties: {
      title: {
        type: 'string',
        description: '抖音视频主标题，12到28个汉字，简洁有力',
      },
      description: {
        type: 'string',
        description: '视频文字简介，45到120个汉字，包含价值点与评论区互动引导',
      },
      tags: {
        type: 'array',
        items: { type: 'string' },
        description: '4到5个精准抖音话题标签，不含#号',
      },
      hookTip: {
        type: 'string',
        description: '一句简短的封面文案或前3秒钩子建议（25字内）',
      },
    },
    required: ['title', 'description', 'tags', 'hookTip'],
    additionalProperties: false,
  };

  const rawText = await runStructuredJsonAI({
    aiConfig: params.aiConfig,
    gatewayToken: params.gatewayToken,
    systemInstruction:
      '你是资深抖音短视频内容运营与文案策划专家。根据创作者上传的视频文件名，生成符合抖音推荐机制、自然克制且有点击欲望的中文标题、文字简介和话题标签。禁止使用虚假夸大或敏感违禁词，标题控制在 12-28 字以内，简介控制在 45-120 字，标签提供 4-5 个不带 # 号的精准中文话题词。',
    userPrompt: `视频文件名：${cleanName}\n目标风格：${STYLE_GUIDES[styleKey]}\n${durationHint}\n${extraHint}\n请严格按 JSON Schema 返回结果。`,
    schemaName: 'douyin_single_copy',
    schema,
  });

  const parsed = JSON.parse(rawText) as Partial<GeneratedCopyResult>;
  return {
    title: String(parsed.title || cleanName).slice(0, 55),
    description: String(parsed.description || '').slice(0, 500),
    tags: Array.isArray(parsed.tags)
      ? parsed.tags
          .map((t) => String(t).replace(/^#+/, '').trim())
          .filter(Boolean)
          .slice(0, 6)
      : [],
    hookTip: String(parsed.hookTip || '').slice(0, 80),
  };
}

export async function batchGenerateCopyFromFilenames(
  aiConfig: AIConfig,
  items: Array<{
    id: string;
    filename: string;
    style?: CopyStyle;
  }>,
  gatewayToken?: string
): Promise<Array<{ id: string } & GeneratedCopyResult>> {
  const normalized = items.slice(0, 12).map((item) => ({
    id: item.id,
    cleanName: sanitizeFilename(item.filename),
    style:
      item.style && STYLE_GUIDES[item.style]
        ? item.style
        : aiConfig.defaultStyle || 'tutorial',
  }));

  const promptLines = normalized
    .map(
      (it, idx) =>
        `${idx + 1}. id="${it.id}" | 文件名="${it.cleanName}" | 风格="${STYLE_GUIDES[it.style]}"`
    )
    .join('\n');

  const schema = {
    type: 'object',
    properties: {
      results: {
        type: 'array',
        items: {
          type: 'object',
          properties: {
            id: { type: 'string' },
            title: { type: 'string' },
            description: { type: 'string' },
            tags: { type: 'array', items: { type: 'string' } },
            hookTip: { type: 'string' },
          },
          required: ['id', 'title', 'description', 'tags', 'hookTip'],
          additionalProperties: false,
        },
      },
    },
    required: ['results'],
    additionalProperties: false,
  };

  const rawText = await runStructuredJsonAI({
    aiConfig,
    gatewayToken,
    systemInstruction:
      '你是资深抖音短视频批量运营专家。请为列表中的每一条视频文件名分别生成差异化的抖音标题（12-28字）、文字简介（45-120字）、4-5个不含#号的话题标签和一句简短封面建议。务必保持返回的 id 与输入一一对应，禁止雷同敷衍。',
    userPrompt: `请为以下 ${normalized.length} 条待发布视频批量生成抖音发布文案：\n${promptLines}`,
    schemaName: 'douyin_batch_copy',
    schema,
  });

  const parsed = JSON.parse(rawText) as {
    results?: Array<{ id: string } & Partial<GeneratedCopyResult>>;
  };
  const list = Array.isArray(parsed.results) ? parsed.results : [];
  return list.map((row) => ({
    id: String(row.id),
    title: String(row.title || '').slice(0, 55),
    description: String(row.description || '').slice(0, 500),
    tags: Array.isArray(row.tags)
      ? row.tags
          .map((t) => String(t).replace(/^#+/, '').trim())
          .filter(Boolean)
          .slice(0, 6)
      : [],
    hookTip: String(row.hookTip || '').slice(0, 80),
  }));
}

export async function generateCommentReplyDrafts(params: {
  aiConfig: AIConfig;
  gatewayToken?: string;
  videoTitle: string;
  commentContent: string;
  sentiment: string;
  tone: 'friendly' | 'witty' | 'helpful';
}): Promise<string[]> {
  const toneMap = {
    friendly: '真诚亲切、拉近粉丝距离、自然口语化',
    witty: '轻松幽默、有梗但不冒犯、适合引发二次互动',
    helpful: '专业解答、信息明确、可顺带引导看主页或后续视频',
  };

  const schema = {
    type: 'object',
    properties: {
      drafts: {
        type: 'array',
        items: { type: 'string' },
        description: '3条不同表达方式的快捷回复草稿',
      },
    },
    required: ['drafts'],
    additionalProperties: false,
  };

  const rawText = await runStructuredJsonAI({
    aiConfig: params.aiConfig,
    gatewayToken: params.gatewayToken,
    systemInstruction:
      '你是抖音 UP 主的评论区互动助手。请针对粉丝评论起草 3 条简短、自然、像真人 UP 主回复的中文候选回复（每条 12-55 字），不带引号或编号前缀。',
    userPrompt: `所属视频：${params.videoTitle.slice(0, 80)}\n粉丝评论：${params.commentContent.slice(0, 300)}\n评论情绪：${params.sentiment}\n回复语气：${toneMap[params.tone]}`,
    schemaName: 'douyin_reply_drafts',
    schema,
  });

  const parsed = JSON.parse(rawText) as { drafts?: string[] };
  return Array.isArray(parsed.drafts)
    ? parsed.drafts.map((d) => String(d).trim()).filter(Boolean).slice(0, 3)
    : [];
}
