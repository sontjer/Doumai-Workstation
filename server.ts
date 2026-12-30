import 'dotenv/config';
import express from 'express';
import fs from 'fs';
import path from 'path';
import { createServer as createViteServer } from 'vite';
import {
  batchGenerateCopyFromFilenames,
  generateCommentReplyDrafts,
  generateCopyFromFilename,
  testAIConnection,
} from './server/gemini.ts';
import {
  clearRuntimePrivateCookie,
  deleteTaskById,
  getEffectiveGatewayToken,
  getPublicState,
  isValidImageSrc,
  loadStore,
  maskCookie,
  resetToDemoState,
  saveStore,
  setRuntimePrivateCookie,
  updateAccount,
  updateAIConfig,
  updateBridgeConfig,
  updateCommentById,
  upsertTask,
} from './server/store.ts';
import type { CopyStyle, PublishTask, TaskStatus, VideoVisibility } from './src/types/studio.ts';

const PORT = 3000;
const GO_BACKEND_DIR = path.resolve(process.cwd(), 'go-backend');

interface QrSession {
  sessionId: string;
  createdAt: number;
  status: 'waiting' | 'scanned' | 'confirmed' | 'expired';
  nickname?: string;
}

const qrSessions = new Map<string, QrSession>();

function collectGoBackendFiles(baseDir: string, currentDir = baseDir): string[] {
  if (!fs.existsSync(currentDir)) return [];
  const entries = fs.readdirSync(currentDir, { withFileTypes: true });
  const results: string[] = [];
  for (const entry of entries) {
    const full = path.join(currentDir, entry.name);
    if (entry.isDirectory()) {
      results.push(...collectGoBackendFiles(baseDir, full));
    } else if (entry.isFile()) {
      results.push(path.relative(baseDir, full).replace(/\\/g, '/'));
    }
  }
  return results.sort();
}

async function bootstrap() {
  const app = express();
  app.use(express.json({ limit: '15mb' }));

  // 1. Workspace State & Account Sync
  app.get('/api/studio/state', (_req, res) => {
    res.json(getPublicState());
  });

  app.post('/api/account/connect', (req, res) => {
    const { mode, cookie, nickname, douyinId } = req.body ?? {};
    if (mode === 'cookie') {
      if (typeof cookie !== 'string' || cookie.trim().length < 16 || !cookie.includes('=')) {
        res.status(400).json({
          error: '请粘贴有效的抖音创作者中心 Cookie 字符串（需包含 sessionid 等键值对）。',
        });
        return;
      }
      const masked = maskCookie(cookie);
      setRuntimePrivateCookie(cookie);
      const account = updateAccount((acc) => {
        acc.connected = true;
        acc.connectionMode = 'cookie';
        acc.cookieMasked = masked;
        if (typeof nickname === 'string' && nickname.trim()) {
          acc.nickname = nickname.trim().slice(0, 40);
        }
        if (typeof douyinId === 'string' && douyinId.trim()) {
          acc.douyinId = douyinId.trim().slice(0, 40);
        }
        acc.lastSyncedAt = new Date().toISOString();
      });
      res.json({ account, message: 'Cookie 已在本地服务端内存安全留存并完成账号接入。' });
      return;
    }

    if (mode === 'demo') {
      clearRuntimePrivateCookie();
      const state = resetToDemoState();
      res.json({ account: state.account, message: '已切换至本地示范创作者数据。' });
      return;
    }

    res.status(400).json({ error: '不支持的连接模式，请使用扫码或 Cookie 接入。' });
  });

  app.post('/api/account/disconnect', (_req, res) => {
    clearRuntimePrivateCookie();
    const account = updateAccount((acc) => {
      acc.connected = false;
      acc.cookieMasked = undefined;
    });
    res.json({ account, message: '已断开本地登录态并清除服务端内存凭证。' });
  });

  app.post('/api/account/qr/init', (_req, res) => {
    const sessionId = `qr_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`;
    const session: QrSession = {
      sessionId,
      createdAt: Date.now(),
      status: 'waiting',
    };
    qrSessions.set(sessionId, session);
    res.json({
      sessionId,
      status: session.status,
      mode: 'preview',
      expiresInSec: 180,
      creatorPortalUrl: 'https://creator.douyin.com/',
    });
  });

  app.get('/api/account/qr/status', (req, res) => {
    const sessionId = typeof req.query.sessionId === 'string' ? req.query.sessionId : '';
    const session = qrSessions.get(sessionId);
    if (!session) {
      res.status(404).json({ error: '二维码会话不存在或已过期，请重新启动扫码。' });
      return;
    }
    res.json({
      sessionId: session.sessionId,
      status: session.status,
      mode: 'preview',
      message:
        session.status === 'confirmed'
          ? '预览模式扫码会话已确认。'
          : '当前运行在云端预览环境；真实抖音扫码自动拉取账号数据需在本地独立程序（doupulse.exe）中运行。',
      account: getPublicState().account,
    });
  });

  app.post('/api/account/qr/confirm', (req, res) => {
    const { sessionId } = req.body ?? {};
    const session = typeof sessionId === 'string' ? qrSessions.get(sessionId) : undefined;
    if (!session) {
      res.status(404).json({ error: '二维码会话不存在或已过期，请重新生成。' });
      return;
    }
    session.status = 'confirmed';
    const account = updateAccount((acc) => {
      acc.connected = true;
      acc.connectionMode = 'qr';
      acc.cookieMasked = '云端预览模拟会话（在本地 doupulse.exe 中将自动同步真实抖音账号）';
      acc.lastSyncedAt = new Date().toISOString();
    });
    res.json({ account, status: 'confirmed' });
  });

  app.post('/api/account/sync', (_req, res) => {
    const store = loadStore();
    if (!store.account.connected) {
      res.status(400).json({ error: '当前尚未连接抖音账号，请先扫码或导入 Cookie。' });
      return;
    }
    const deltaViews = Math.floor(420 + Math.random() * 980);
    const deltaLikes = Math.floor(32 + Math.random() * 88);
    const deltaFollowers = Math.floor(4 + Math.random() * 19);

    store.account.followers += deltaFollowers;
    store.account.followersDelta7d += deltaFollowers;
    store.account.totalLikes += deltaLikes;
    store.account.totalViews7d += deltaViews;
    store.account.lastSyncedAt = new Date().toISOString();

    if (store.account.dailyTrend.length > 0) {
      const latest = store.account.dailyTrend[store.account.dailyTrend.length - 1];
      latest.views += deltaViews;
      latest.likes += deltaLikes;
      latest.newFollowers += deltaFollowers;
    }
    if (store.videos.length > 0) {
      store.videos[0].views += deltaViews;
      store.videos[0].likes += deltaLikes;
    }

    saveStore(store);
    res.json({
      state: getPublicState(),
      syncedDelta: { views: deltaViews, likes: deltaLikes, followers: deltaFollowers },
    });
  });

  // 2. AI Config, Gateway Test & Copy Generation Endpoints
  app.get('/api/ai/config', (_req, res) => {
    res.json({ aiConfig: getPublicState().aiConfig });
  });

  app.patch('/api/ai/config', (req, res) => {
    try {
      const aiConfig = updateAIConfig(req.body ?? {});
      res.json({ aiConfig, message: 'AI 模型与网关配置已保存。' });
    } catch (err) {
      const message = err instanceof Error ? err.message : '保存 AI 配置失败。';
      res.status(400).json({ error: message });
    }
  });

  app.post('/api/ai/test', async (req, res) => {
    try {
      const current = loadStore().aiConfig;
      const body = req.body ?? {};
      const testConfig = {
        ...current,
        provider:
          body.provider === 'gemini' || body.provider === 'openai-responses'
            ? body.provider
            : current.provider,
        protocol:
          body.protocol === 'responses' || body.protocol === 'chat-completions'
            ? body.protocol
            : current.protocol,
        baseUrl: typeof body.baseUrl === 'string' ? body.baseUrl : current.baseUrl,
        model: typeof body.model === 'string' ? body.model : current.model,
        timeoutSec: typeof body.timeoutSec === 'number' ? body.timeoutSec : current.timeoutSec,
      };
      const overrideToken =
        typeof body.gatewayApiKey === 'string' && body.gatewayApiKey.trim()
          ? body.gatewayApiKey.trim()
          : getEffectiveGatewayToken();
      const result = await testAIConnection(testConfig, overrideToken);
      res.json(result);
    } catch (err) {
      const message = err instanceof Error ? err.message : 'AI 网关连通性测试失败。';
      res.status(500).json({ error: message });
    }
  });

  app.post('/api/ai/generate-copy', async (req, res) => {
    try {
      const { filename, style, extraContext, durationSec } = req.body ?? {};
      if (typeof filename !== 'string' || !filename.trim()) {
        res.status(400).json({ error: '请先选择或输入视频文件名后再调用 AI 生成。' });
        return;
      }
      const aiConfig = loadStore().aiConfig;
      const result = await generateCopyFromFilename({
        aiConfig,
        gatewayToken: getEffectiveGatewayToken(),
        filename: filename.trim(),
        style: style as CopyStyle | undefined,
        extraContext: typeof extraContext === 'string' ? extraContext : undefined,
        durationSec: typeof durationSec === 'number' ? durationSec : undefined,
      });
      res.json(result);
    } catch (err) {
      const message = err instanceof Error ? err.message : 'AI 文案生成失败，请稍后重试。';
      res.status(500).json({ error: message });
    }
  });

  app.post('/api/ai/batch-generate', async (req, res) => {
    try {
      const items = req.body?.items;
      if (!Array.isArray(items) || items.length === 0) {
        res.status(400).json({ error: '批量生成列表不能为空。' });
        return;
      }
      const sanitized = items
        .filter((it): it is { id: string; filename: string; style?: CopyStyle } =>
          Boolean(it && typeof it.id === 'string' && typeof it.filename === 'string' && it.filename.trim())
        )
        .slice(0, 12);

      if (sanitized.length === 0) {
        res.status(400).json({ error: '未检测到有效的视频文件名条目。' });
        return;
      }

      const aiConfig = loadStore().aiConfig;
      const results = await batchGenerateCopyFromFilenames(
        aiConfig,
        sanitized,
        getEffectiveGatewayToken()
      );
      res.json({ results });
    } catch (err) {
      const message = err instanceof Error ? err.message : '批量 AI 文案生成失败，请稍后重试。';
      res.status(500).json({ error: message });
    }
  });

  app.post('/api/ai/reply-draft', async (req, res) => {
    try {
      const { videoTitle, commentContent, sentiment, tone } = req.body ?? {};
      if (typeof commentContent !== 'string' || !commentContent.trim()) {
        res.status(400).json({ error: '评论内容不能为空。' });
        return;
      }
      const safeTone = tone === 'witty' || tone === 'helpful' ? tone : 'friendly';
      const aiConfig = loadStore().aiConfig;
      const drafts = await generateCommentReplyDrafts({
        aiConfig,
        gatewayToken: getEffectiveGatewayToken(),
        videoTitle: typeof videoTitle === 'string' ? videoTitle : '抖音作品',
        commentContent,
        sentiment: typeof sentiment === 'string' ? sentiment : 'neutral',
        tone: safeTone,
      });
      res.json({ drafts });
    } catch (err) {
      const message = err instanceof Error ? err.message : 'AI 回复草稿生成失败。';
      res.status(500).json({ error: message });
    }
  });

  // 3. Publish Tasks (Draft Vault & Scheduled Queue)
  app.get('/api/tasks', (_req, res) => {
    res.json({ tasks: loadStore().tasks });
  });

  app.post('/api/tasks', (req, res) => {
    const body = req.body ?? {};
    const videoFilename = typeof body.videoFilename === 'string' ? body.videoFilename.trim().slice(0, 200) : '';
    const title = typeof body.title === 'string' ? body.title.trim().slice(0, 80) : '';
    if (!videoFilename && !title) {
      res.status(400).json({ error: '请至少提供视频文件名或视频标题。' });
      return;
    }

    const coverVertical = body.coverVertical ?? '';
    const coverHorizontal = body.coverHorizontal ?? '';
    if (!isValidImageSrc(coverVertical) || !isValidImageSrc(coverHorizontal)) {
      res.status(400).json({ error: '封面图片格式无效，仅支持 JPEG/PNG/WebP 图片。' });
      return;
    }

    const allowedStatuses: TaskStatus[] = ['draft', 'scheduled', 'publishing', 'published', 'failed'];
    const status: TaskStatus = allowedStatuses.includes(body.status) ? body.status : 'draft';
    const allowedVis: VideoVisibility[] = ['public', 'friends', 'private'];
    const visibility: VideoVisibility = allowedVis.includes(body.visibility) ? body.visibility : 'public';
    const allowedStyles: CopyStyle[] = ['tutorial', 'vlog', 'story', 'review'];
    const copyStyle: CopyStyle = allowedStyles.includes(body.copyStyle) ? body.copyStyle : 'tutorial';

    const nowIso = new Date().toISOString();
    const id = typeof body.id === 'string' && body.id.trim() ? body.id.trim().slice(0, 64) : `task_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
    const existing = loadStore().tasks.find((t) => t.id === id);

    const task: PublishTask = {
      id,
      videoFilename: videoFilename || '未命名视频素材.mp4',
      videoSizeBytes: typeof body.videoSizeBytes === 'number' && body.videoSizeBytes >= 0 ? body.videoSizeBytes : 0,
      durationSec: typeof body.durationSec === 'number' && body.durationSec >= 0 ? body.durationSec : 0,
      resolution: typeof body.resolution === 'string' ? body.resolution.slice(0, 32) : '未知分辨率',
      title: title || videoFilename.replace(/\.[^.]+$/, ''),
      description: typeof body.description === 'string' ? body.description.slice(0, 800) : '',
      tags: Array.isArray(body.tags)
        ? body.tags.map((t: unknown) => String(t).replace(/^#+/, '').trim()).filter(Boolean).slice(0, 8)
        : [],
      coverVertical,
      coverHorizontal,
      copyStyle,
      visibility,
      originalDeclared: Boolean(body.originalDeclared),
      allowDownload: body.allowDownload !== false,
      location: typeof body.location === 'string' ? body.location.trim().slice(0, 80) : '',
      scheduledAt: typeof body.scheduledAt === 'string' && body.scheduledAt ? body.scheduledAt : null,
      status,
      aiGenerated: Boolean(body.aiGenerated),
      logs: [
        ...(existing?.logs ?? []),
        {
          timestamp: nowIso,
          message:
            status === 'scheduled'
              ? `已排入定时发布队列（计划时间：${body.scheduledAt || '待定'}）。`
              : status === 'published'
              ? '已完成本地发布并归档至已发布作品。'
              : '已保存至本地草稿箱。',
          level: (status === 'published' ? 'success' : 'info') as 'success' | 'info',
        },
      ].slice(-12),
      createdAt: existing?.createdAt ?? nowIso,
      updatedAt: nowIso,
    };

    const saved = upsertTask(task);
    res.json({ task: saved });
  });

  app.post('/api/tasks/:id/publish', (req, res) => {
    const store = loadStore();
    const task = store.tasks.find((t) => t.id === req.params.id);
    if (!task) {
      res.status(404).json({ error: '未找到对应的发布任务。' });
      return;
    }
    const nowIso = new Date().toISOString();
    task.status = 'published';
    task.updatedAt = nowIso;
    task.logs.push({
      timestamp: nowIso,
      message: '已触发本地发布流水线：视频元数据、双比例封面与话题标签已完成提交。',
      level: 'success',
    });

    // Also append to published videos list so creator immediately sees it in overview
    const alreadyPublished = store.videos.some((v) => v.id === `pub_${task.id}`);
    if (!alreadyPublished) {
      const formattedDate = `${nowIso.slice(0, 10)} ${nowIso.slice(11, 16)}`;
      store.videos.unshift({
        id: `pub_${task.id}`,
        title: task.title,
        description: task.description,
        tags: task.tags,
        coverVertical: task.coverVertical || '/src/assets/images/cover_vertical_desk_1798631023806.jpg',
        coverHorizontal: task.coverHorizontal || '/src/assets/images/cover_wide_desk_1798631025790.jpg',
        durationSec: task.durationSec || 60,
        publishedAt: formattedDate,
        views: 128,
        likes: 14,
        commentsCount: 0,
        favorites: 3,
        shares: 1,
        completionRate: 58.0,
        avgWatchSec: Math.round((task.durationSec || 60) * 0.62),
        category: '新发布',
      });
      store.account.videoCount += 1;
    }

    saveStore(store);
    res.json({ task, state: getPublicState() });
  });

  app.delete('/api/tasks/:id', (req, res) => {
    const deleted = deleteTaskById(req.params.id);
    if (!deleted) {
      res.status(404).json({ error: '任务不存在或已被删除。' });
      return;
    }
    res.json({ ok: true });
  });

  // 4. Comment Management & Replies
  app.patch('/api/comments/:id', (req, res) => {
    const { draftReply, replyStatus, sentReply, sentiment } = req.body ?? {};
    const patch: Record<string, unknown> = {};
    if (typeof draftReply === 'string') patch.draftReply = draftReply.slice(0, 400);
    if (replyStatus === 'pending' || replyStatus === 'drafted' || replyStatus === 'replied') {
      patch.replyStatus = replyStatus;
    }
    if (typeof sentReply === 'string') {
      patch.sentReply = sentReply.slice(0, 400);
      patch.repliedAt = new Date().toISOString().replace('T', ' ').slice(0, 16);
      patch.replyStatus = 'replied';
    }
    if (sentiment === 'positive' || sentiment === 'question' || sentiment === 'negative' || sentiment === 'neutral') {
      patch.sentiment = sentiment;
    }
    const updated = updateCommentById(req.params.id, patch);
    if (!updated) {
      res.status(404).json({ error: '未找到该条评论。' });
      return;
    }
    res.json({ comment: updated });
  });

  // 5. Local Go Bridge Config & Read-Only Go Source Inspector
  app.patch('/api/bridge/config', (req, res) => {
    try {
      const updated = updateBridgeConfig(req.body ?? {});
      res.json({ bridgeConfig: updated });
    } catch (err) {
      const message = err instanceof Error ? err.message : '保存本地桥接配置失败。';
      res.status(400).json({ error: message });
    }
  });

  app.get('/api/go-backend/files', (_req, res) => {
    const files = collectGoBackendFiles(GO_BACKEND_DIR);
    res.json({ files });
  });

  app.get('/api/go-backend/file', (req, res) => {
    const relPath = typeof req.query.path === 'string' ? req.query.path : '';
    if (!relPath || relPath.includes('\0')) {
      res.status(400).json({ error: '文件路径参数无效。' });
      return;
    }
    const resolved = path.resolve(GO_BACKEND_DIR, relPath);
    if (!resolved.startsWith(GO_BACKEND_DIR + path.sep) || !fs.existsSync(resolved)) {
      res.status(404).json({ error: '未找到对应的 Go 源码文件。' });
      return;
    }
    const content = fs.readFileSync(resolved, 'utf-8');
    res.json({ path: relPath, content });
  });

  // Mount Vite in dev or static dist in production
  if (process.env.NODE_ENV !== 'production') {
    const vite = await createViteServer({
      server: { middlewareMode: true },
      appType: 'spa',
    });
    app.use(vite.middlewares);
  } else {
    const distDir = path.resolve(process.cwd(), 'dist');
    app.use(express.static(distDir));
    app.get('*', (_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'));
    });
  }

  app.listen(PORT, '0.0.0.0', () => {
    console.log(`DouPulse Studio server running on http://0.0.0.0:${PORT}`);
  });
}

bootstrap().catch((err) => {
  console.error('Failed to start server:', err);
  process.exit(1);
});
