import fs from 'fs';
import path from 'path';
import type {
  AIConfig,
  BridgeConfig,
  CopyStyle,
  CreatorAccount,
  PublishedVideo,
  PublishTask,
  StudioStateResponse,
  VideoComment,
} from '../src/types/studio.ts';
import { validateAiGatewayBaseUrl } from './gemini.ts';

type InternalStore = StudioStateResponse;

const DATA_DIR = path.resolve(process.cwd(), 'data');
const STORE_FILE = path.resolve(DATA_DIR, 'studio-store.json');

// Kept strictly in server process memory — never persisted to plaintext JSON files or returned to browser
let runtimeGatewayToken = '';
let runtimePrivateCookie = '';

export function setRuntimePrivateCookie(cookie: string): void {
  runtimePrivateCookie = cookie.trim();
}

export function clearRuntimePrivateCookie(): void {
  runtimePrivateCookie = '';
}

export function hasRuntimePrivateCookie(): boolean {
  return runtimePrivateCookie.length > 0;
}

function maskToken(token: string): string {
  const t = token.trim();
  if (!t) return '';
  if (t.length <= 6) return '****';
  const prefix = t.slice(0, 3);
  const suffix = t.slice(-4);
  return `${prefix}****${suffix}`;
}

export function getEffectiveGatewayToken(): string {
  return runtimeGatewayToken || process.env.OPENAI_GATEWAY_API_KEY?.trim() || '';
}

export function getGatewayKeyStatus(): {
  hasGatewayKeyEnv: boolean;
  gatewayKeySource: 'runtime' | 'env' | 'none';
  gatewayKeyMasked: string;
} {
  const envToken = process.env.OPENAI_GATEWAY_API_KEY?.trim() || '';
  if (runtimeGatewayToken) {
    return {
      hasGatewayKeyEnv: Boolean(envToken),
      gatewayKeySource: 'runtime',
      gatewayKeyMasked: maskToken(runtimeGatewayToken),
    };
  }
  if (envToken) {
    return {
      hasGatewayKeyEnv: true,
      gatewayKeySource: 'env',
      gatewayKeyMasked: maskToken(envToken),
    };
  }
  return {
    hasGatewayKeyEnv: false,
    gatewayKeySource: 'none',
    gatewayKeyMasked: '',
  };
}

const AVATAR_URL = '/src/assets/images/creator_avatar_1798631023620.jpg';
const COVER_V_DESK = '/src/assets/images/cover_vertical_desk_1798631023806.jpg';
const COVER_H_DESK = '/src/assets/images/cover_wide_desk_1798631025790.jpg';
const COVER_V_COFFEE = '/src/assets/images/cover_vertical_coffee_1798631023937.jpg';
const COVER_V_CITY = '/src/assets/images/cover_vertical_city_1798631025856.jpg';

function createInitialStore(): InternalStore {
  const now = new Date();
  const fmt = (d: Date) => d.toISOString();
  const daysAgo = (n: number) => {
    const d = new Date(now.getTime() - n * 86400_000);
    return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  };
  const tomorrowEvening = new Date(now.getTime() + 26 * 3600_000);
  tomorrowEvening.setMinutes(0, 0, 0);

  return {
    account: {
      id: 'dy_creator_01',
      connected: true,
      connectionMode: 'demo',
      nickname: '林栖影像志',
      douyinId: 'linqi_studio',
      avatar: AVATAR_URL,
      signature: '独立视频创作者 · 分享极简桌面搭建、城市夜拍调色与高效剪辑工作流',
      verifiedLabel: '优质数码与影像创作者',
      region: '上海 · 徐汇',
      followers: 128460,
      followersDelta7d: 3840,
      following: 216,
      totalLikes: 1842900,
      totalViews7d: 642800,
      engagementRate: 8.64,
      videoCount: 84,
      lastSyncedAt: fmt(now),
      cookieMasked: '本地示范账号（可切换扫码 / Cookie 真实接入）',
      dailyTrend: [
        { date: daysAgo(13), views: 34200, newFollowers: 182, likes: 2480 },
        { date: daysAgo(12), views: 41800, newFollowers: 224, likes: 3120 },
        { date: daysAgo(11), views: 38900, newFollowers: 196, likes: 2740 },
        { date: daysAgo(10), views: 56400, newFollowers: 348, likes: 4610 },
        { date: daysAgo(9), views: 49200, newFollowers: 290, likes: 3920 },
        { date: daysAgo(8), views: 62500, newFollowers: 412, likes: 5180 },
        { date: daysAgo(7), views: 58300, newFollowers: 365, likes: 4820 },
        { date: daysAgo(6), views: 79400, newFollowers: 518, likes: 6890 },
        { date: daysAgo(5), views: 94200, newFollowers: 642, likes: 8140 },
        { date: daysAgo(4), views: 88600, newFollowers: 570, likes: 7420 },
        { date: daysAgo(3), views: 102400, newFollowers: 710, likes: 9280 },
        { date: daysAgo(2), views: 118500, newFollowers: 824, likes: 10640 },
        { date: daysAgo(1), views: 96800, newFollowers: 638, likes: 8510 },
        { date: daysAgo(0), views: 62900, newFollowers: 418, likes: 5620 },
      ],
    },
    videos: [
      {
        id: 'aweme_745201901',
        title: '把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块',
        description:
          '很多朋友问我平时拍口播和产品特写怎么在暗调桌面下保留层次感。今天把单灯主光 + 钨丝暖色轮廓灯的机位与色温参数全部拆解出来，小房间也能拍出电影质感。',
        tags: ['桌面改造', '摄影布光', '自媒体工作流', '极简桌搭'],
        coverVertical: COVER_V_DESK,
        coverHorizontal: COVER_H_DESK,
        durationSec: 164,
        publishedAt: '2026-12-27 19:30',
        views: 286400,
        likes: 21840,
        commentsCount: 642,
        favorites: 8420,
        shares: 3190,
        completionRate: 46.8,
        avgWatchSec: 94.2,
        category: '数码桌搭',
      },
      {
        id: 'aweme_745184210',
        title: '雨夜上海 35mm 扫街实拍：暗部不发灰的 3 个调色关键步骤',
        description:
          '雨后柏油路面的红蓝反光是夜拍最容易拍脏的地方。分享我在达芬奇里压低高光溢出、分离冷暖色阶的实操节点，原片与成片对比都在视频后半段。',
        tags: ['城市夜拍', '达芬奇调色', '扫街摄影', '上海夜景'],
        coverVertical: COVER_V_CITY,
        coverHorizontal: COVER_H_DESK,
        durationSec: 118,
        publishedAt: '2026-12-24 20:15',
        views: 194200,
        likes: 16320,
        commentsCount: 418,
        favorites: 6150,
        shares: 2480,
        completionRate: 51.4,
        avgWatchSec: 73.6,
        category: '摄影调色',
      },
      {
        id: 'aweme_745098332',
        title: '清晨 6 点的手冲咖啡慢镜头：如何用一盏窗光拍出高级蒸汽感',
        description:
          '不买昂贵影视灯也能拍出质感生活 Vlog。重点在于逆侧光夹角与深色岩板吸光背景，顺手整理了今天的埃塞俄比亚瑰夏冲煮粉水比。',
        tags: ['手冲咖啡', 'Vlog拍摄技巧', '治愈系短片', '居家摄影'],
        coverVertical: COVER_V_COFFEE,
        coverHorizontal: COVER_H_DESK,
        durationSec: 76,
        publishedAt: '2026-12-20 12:00',
        views: 112600,
        likes: 9840,
        commentsCount: 236,
        favorites: 3420,
        shares: 980,
        completionRate: 62.1,
        avgWatchSec: 54.8,
        category: '生活影像',
      },
      {
        id: 'aweme_744981105',
        title: '抛弃笨重客户端：我用 Go 自建本地短视频素材库与排期系统',
        description:
          '每次传多条视频都要手动写标题、切双比例封面、翻评论区，太消耗创作精力。聊聊我是怎么把素材归档、AI 辅助起标题和定时发布收进一个轻量本地工具里的。',
        tags: ['效率工具', '自媒体运营', '短视频剪辑', '创作者日常'],
        coverVertical: COVER_V_DESK,
        coverHorizontal: COVER_H_DESK,
        durationSec: 205,
        publishedAt: '2026-12-15 18:45',
        views: 89400,
        likes: 7120,
        commentsCount: 389,
        favorites: 4960,
        shares: 1840,
        completionRate: 41.2,
        avgWatchSec: 108.5,
        category: '效率工作流',
      },
    ],
    comments: [
      {
        id: 'cmt_9001',
        videoId: 'aweme_745201901',
        videoTitle: '把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块',
        authorName: '阿哲拍片日记',
        authorLocation: '浙江',
        content: '这个胡桃木桌面配钨丝台灯质感太稳了！请问右侧夹在桌边的怪手支架承重多少？挂微单加监听屏会点头吗？',
        likes: 186,
        createdAt: '2026-12-28 09:14',
        sentiment: 'question',
        replyStatus: 'pending',
        draftReply: '',
      },
      {
        id: 'cmt_9002',
        videoId: 'aweme_745201901',
        videoTitle: '把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块',
        authorName: 'Kiko是剪辑师',
        authorLocation: '广东',
        content: '终于看到不堆满花里胡哨 RGB 灯带的真实创作者桌面了，直接抄作业！已三连收藏。',
        likes: 342,
        createdAt: '2026-12-27 21:42',
        sentiment: 'positive',
        replyStatus: 'replied',
        draftReply: '',
        sentReply: '谢谢认可！克制一点的暖光长时间剪片眼睛确实舒服很多。',
        repliedAt: '2026-12-27 22:05',
      },
      {
        id: 'cmt_9003',
        videoId: 'aweme_745201901',
        videoTitle: '把 2 平米暗房改造成极简剪辑桌，这条布光方案省了 4000 块',
        authorName: '老周玩器材',
        authorLocation: '北京',
        content: '后半段介绍色温参数那几秒字太小了，手机竖屏根本看不清数值，建议下次放大一点字幕。',
        likes: 64,
        createdAt: '2026-12-28 11:20',
        sentiment: 'negative',
        replyStatus: 'drafted',
        draftReply: '收到反馈！确实是这次横屏剪完直接适配竖屏字号偏小了，参数我补在置顶评论里，下期一定放大字号。',
      },
      {
        id: 'cmt_9004',
        videoId: 'aweme_745184210',
        videoTitle: '雨夜上海 35mm 扫街实拍：暗部不发灰的 3 个调色关键步骤',
        authorName: '晚风与胶片',
        authorLocation: '江苏',
        content: '请问达芬奇里的青红分离是用色相 vs 色相曲线拉的，还是用色轮偏色做的呀？求出一期节点截图。',
        likes: 129,
        createdAt: '2026-12-25 14:08',
        sentiment: 'question',
        replyStatus: 'pending',
        draftReply: '',
      },
      {
        id: 'cmt_9005',
        videoId: 'aweme_745184210',
        videoTitle: '雨夜上海 35mm 扫街实拍：暗部不发灰的 3 个调色关键步骤',
        authorName: '林深见鹿',
        authorLocation: '上海',
        content: '开头那个雨后车灯倒影一出来鸡皮疙瘩都起来了，这才是高级的夜景氛围感！',
        likes: 215,
        createdAt: '2026-12-24 22:50',
        sentiment: 'positive',
        replyStatus: 'pending',
        draftReply: '',
      },
      {
        id: 'cmt_9006',
        videoId: 'aweme_745098332',
        videoTitle: '清晨 6 点的手冲咖啡慢镜头：如何用一盏窗光拍出高级蒸汽感',
        authorName: '豆子不焦',
        authorLocation: '四川',
        content: '背景用了黑色岩板这个思路太妙了，以前拍蒸汽总是白茫茫一片根本显不出来。',
        likes: 94,
        createdAt: '2026-12-21 08:32',
        sentiment: 'positive',
        replyStatus: 'pending',
        draftReply: '',
      },
      {
        id: 'cmt_9007',
        videoId: 'aweme_744981105',
        videoTitle: '抛弃笨重客户端：我用 Go 自建本地短视频素材库与排期系统',
        authorName: '全栈小陈',
        authorLocation: '深圳',
        content: 'Electron 动不动占 1G 内存确实受不了，Go + SQLite 跑本地太香了！双封面自动上传稳不稳？',
        likes: 158,
        createdAt: '2026-12-16 10:15',
        sentiment: 'question',
        replyStatus: 'pending',
        draftReply: '',
      },
      {
        id: 'cmt_9008',
        videoId: 'aweme_744981105',
        videoTitle: '抛弃笨重客户端：我用 Go 自建本地短视频素材库与排期系统',
        authorName: '运营阿敏',
        authorLocation: '杭州',
        content: '希望支持导入 10 条视频按文件名一键生成标题和标签，不然每天上传素材还是手忙脚乱。',
        likes: 82,
        createdAt: '2026-12-16 16:40',
        sentiment: 'neutral',
        replyStatus: 'pending',
        draftReply: '',
      },
    ],
    tasks: [
      {
        id: 'task_1001',
        videoFilename: '20261230_极简双屏剪辑工作站_线缆隐藏与色彩校准实录.mp4',
        videoSizeBytes: 248_520_100,
        durationSec: 148,
        resolution: '1920x1080',
        title: '双屏剪辑台桌面理线实录：0 露出线缆 + 10 分钟校色避坑',
        description:
          '把桌面下方的电源、采集卡和音频接口全部收进走线槽后，整个工作区清爽了不止一倍。附带我平时给副屏做色彩一致性的低成本校色流程，剪辑党建议收藏。',
        tags: ['桌面理线', '剪辑工作站', '显示器校色', '极简办公'],
        coverVertical: COVER_V_DESK,
        coverHorizontal: COVER_H_DESK,
        copyStyle: 'tutorial',
        visibility: 'public',
        originalDeclared: true,
        allowDownload: true,
        location: '上海市 · 徐汇区',
        scheduledAt: tomorrowEvening.toISOString(),
        status: 'scheduled',
        aiGenerated: true,
        logs: [
          {
            timestamp: fmt(now),
            message: '素材校验通过：视频文件、3:4 竖版封面与 16:9 横版封面已就绪，等待定时触发。',
            level: 'info',
          },
        ],
        createdAt: fmt(now),
        updatedAt: fmt(now),
      },
      {
        id: 'task_1002',
        videoFilename: '冬日手冲瑰夏_92度分段注水实拍_120fps升格.mov',
        videoSizeBytes: 184_200_000,
        durationSec: 68,
        resolution: '1080x1920',
        title: '92°C 分段注水实拍：120 帧慢镜头下的冬日手冲治愈瞬间',
        description:
          '三段式注水如何控制萃取尾段不发涩？这次用 120 帧升格记录了闷蒸膨胀到油脂滴落的全过程，戴上耳机感受白噪音。',
        tags: ['手冲咖啡', '升格慢镜头', '冬日Vlog', '咖啡日常'],
        coverVertical: COVER_V_COFFEE,
        coverHorizontal: '',
        copyStyle: 'vlog',
        visibility: 'public',
        originalDeclared: true,
        allowDownload: false,
        location: '',
        scheduledAt: null,
        status: 'draft',
        aiGenerated: true,
        logs: [
          {
            timestamp: fmt(now),
            message: '已保存为本地草稿（提醒：横版 16:9 封面尚未补充，中视频推荐补齐）。',
            level: 'info',
          },
        ],
        createdAt: fmt(now),
        updatedAt: fmt(now),
      },
    ],
    bridgeConfig: {
      mode: 'embedded',
      goServerUrl: 'http://127.0.0.1:8088',
      headless: false,
      chromiumPath: '',
      dataDir: './data',
    },
    aiConfig: createDefaultAIConfig(),
  };
}

function createDefaultAIConfig(): AIConfig {
  return {
    provider: 'gemini',
    baseUrl: 'http://127.0.0.1:11434/v1',
    protocol: 'responses',
    model: 'qwen2.5:14b',
    defaultStyle: 'tutorial',
    customInstructions: '',
    timeoutSec: 45,
  };
}

let cachedStore: InternalStore | null = null;

function ensureDataDir() {
  if (!fs.existsSync(DATA_DIR)) {
    fs.mkdirSync(DATA_DIR, { recursive: true });
  }
}

export function loadStore(): InternalStore {
  if (cachedStore) return cachedStore;
  ensureDataDir();
  if (fs.existsSync(STORE_FILE)) {
    try {
      const raw = fs.readFileSync(STORE_FILE, 'utf-8');
      const parsed = JSON.parse(raw) as InternalStore & { _privateCookie?: string };
      if (parsed && parsed.account && Array.isArray(parsed.videos)) {
        let hadLegacyCookie = false;
        if ('_privateCookie' in parsed) {
          delete parsed._privateCookie;
          hadLegacyCookie = true;
        }
        if (!parsed.aiConfig) {
          parsed.aiConfig = createDefaultAIConfig();
        }
        cachedStore = parsed;
        if (hadLegacyCookie) {
          saveStore(cachedStore);
        }
        return cachedStore;
      }
    } catch {
      // Fall back to fresh initial store if JSON was corrupted
    }
  }
  cachedStore = createInitialStore();
  saveStore(cachedStore);
  return cachedStore;
}

export function saveStore(store: InternalStore): void {
  ensureDataDir();
  cachedStore = store;
  const sanitized = { ...store } as InternalStore & { _privateCookie?: string };
  delete sanitized._privateCookie;
  const tmpFile = path.resolve(DATA_DIR, `studio-store.${Date.now()}.tmp`);
  fs.writeFileSync(tmpFile, JSON.stringify(sanitized, null, 2), 'utf-8');
  fs.renameSync(tmpFile, STORE_FILE);
}

export function getPublicState(): StudioStateResponse {
  const store = loadStore();
  return {
    account: store.account,
    videos: store.videos,
    comments: store.comments,
    tasks: store.tasks,
    bridgeConfig: store.bridgeConfig,
    aiConfig: {
      ...store.aiConfig,
      ...getGatewayKeyStatus(),
    },
  };
}

export function maskCookie(rawCookie: string): string {
  const trimmed = rawCookie.trim();
  const pairs = trimmed
    .split(';')
    .map((p) => p.trim())
    .filter(Boolean);
  const keyNames = pairs
    .map((p) => p.split('=')[0]?.trim())
    .filter((k) => Boolean(k) && k.length < 40);
  const priority = keyNames.find((k) => /sessionid|ttwid|passport_csrf/i.test(k)) || keyNames[0] || 'cookie';
  const tail = trimmed.slice(-4).replace(/[^a-zA-Z0-9]/g, 'x');
  return `${priority}=****${tail}（共 ${pairs.length} 项凭证，已仅服务端脱敏留存）`;
}

export function isValidImageSrc(value: unknown): value is string {
  if (typeof value !== 'string') return false;
  if (value === '') return true;
  if (value.startsWith('/src/assets/images/') && !value.includes('..')) return true;
  if (/^data:image\/(jpeg|jpg|png|webp);base64,[A-Za-z0-9+/=]+$/.test(value)) {
    return value.length <= 6 * 1024 * 1024;
  }
  return false;
}

export function isSafeLocalBridgeUrl(urlStr: string): boolean {
  try {
    const parsed = new URL(urlStr);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false;
    return parsed.hostname === '127.0.0.1' || parsed.hostname === 'localhost';
  } catch {
    return false;
  }
}

export function updateAccount(updater: (account: CreatorAccount, store: InternalStore) => void): CreatorAccount {
  const store = loadStore();
  updater(store.account, store);
  saveStore(store);
  return store.account;
}

export function upsertTask(task: PublishTask): PublishTask {
  const store = loadStore();
  const idx = store.tasks.findIndex((t) => t.id === task.id);
  if (idx >= 0) {
    store.tasks[idx] = task;
  } else {
    store.tasks.unshift(task);
  }
  saveStore(store);
  return task;
}

export function deleteTaskById(id: string): boolean {
  const store = loadStore();
  const before = store.tasks.length;
  store.tasks = store.tasks.filter((t) => t.id !== id);
  if (store.tasks.length !== before) {
    saveStore(store);
    return true;
  }
  return false;
}

export function updateCommentById(
  id: string,
  patch: Partial<Pick<VideoComment, 'draftReply' | 'replyStatus' | 'sentReply' | 'repliedAt' | 'sentiment'>>
): VideoComment | null {
  const store = loadStore();
  const target = store.comments.find((c) => c.id === id);
  if (!target) return null;
  Object.assign(target, patch);
  saveStore(store);
  return target;
}

export function updateBridgeConfig(patch: Partial<BridgeConfig>): BridgeConfig {
  const store = loadStore();
  if (patch.goServerUrl !== undefined) {
    if (!isSafeLocalBridgeUrl(patch.goServerUrl)) {
      throw new Error('本地 Go 服务地址仅允许本机回环地址（http://127.0.0.1 或 http://localhost）。');
    }
    store.bridgeConfig.goServerUrl = patch.goServerUrl.replace(/\/+$/, '');
  }
  if (patch.mode === 'embedded' || patch.mode === 'go-local') {
    store.bridgeConfig.mode = patch.mode;
  }
  if (typeof patch.headless === 'boolean') {
    store.bridgeConfig.headless = patch.headless;
  }
  if (typeof patch.chromiumPath === 'string') {
    store.bridgeConfig.chromiumPath = patch.chromiumPath.trim().slice(0, 260);
  }
  if (typeof patch.dataDir === 'string') {
    store.bridgeConfig.dataDir = patch.dataDir.trim().slice(0, 260);
  }
  saveStore(store);
  return store.bridgeConfig;
}

export function updateAIConfig(
  patch: Partial<AIConfig> & { gatewayApiKey?: string; clearGatewayKey?: boolean }
): AIConfig {
  const store = loadStore();
  const next: AIConfig = { ...store.aiConfig };

  if (patch.provider === 'gemini' || patch.provider === 'openai-responses') {
    next.provider = patch.provider;
  }
  if (patch.protocol === 'responses' || patch.protocol === 'chat-completions') {
    next.protocol = patch.protocol;
  }
  if (typeof patch.baseUrl === 'string') {
    const cleaned = patch.baseUrl.trim();
    if (next.provider === 'openai-responses' || cleaned.length > 0) {
      next.baseUrl = validateAiGatewayBaseUrl(cleaned);
    }
  }
  if (typeof patch.model === 'string') {
    const trimmedModel = patch.model.trim().slice(0, 120);
    if (next.provider === 'openai-responses' && !trimmedModel) {
      throw new Error('选择 OpenAI Responses 网关时必须填写模型名称。');
    }
    if (trimmedModel) {
      next.model = trimmedModel;
    }
  }
  const allowedStyles: CopyStyle[] = ['tutorial', 'vlog', 'story', 'review'];
  if (patch.defaultStyle && allowedStyles.includes(patch.defaultStyle)) {
    next.defaultStyle = patch.defaultStyle;
  }
  if (typeof patch.customInstructions === 'string') {
    next.customInstructions = patch.customInstructions.trim().slice(0, 400);
  }
  if (typeof patch.timeoutSec === 'number' && Number.isFinite(patch.timeoutSec)) {
    next.timeoutSec = Math.min(Math.max(Math.round(patch.timeoutSec), 5), 120);
  }

  if (patch.clearGatewayKey) {
    runtimeGatewayToken = '';
  } else if (typeof patch.gatewayApiKey === 'string' && patch.gatewayApiKey.trim()) {
    runtimeGatewayToken = patch.gatewayApiKey.trim().slice(0, 512);
  }

  store.aiConfig = next;
  saveStore(store);
  return {
    ...next,
    ...getGatewayKeyStatus(),
  };
}

export function resetToDemoState(): StudioStateResponse {
  const fresh = createInitialStore();
  saveStore(fresh);
  return getPublicState();
}
