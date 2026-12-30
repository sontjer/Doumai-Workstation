import type {
  AIConfig,
  BridgeConfig,
  CommentSentiment,
  CopyStyle,
  CreatorAccount,
  GeneratedCopyResult,
  PublishTask,
  ReplyStatus,
  StudioStateResponse,
  VideoComment,
} from '../types/studio';

async function requestJson<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(typeof data.error === 'string' ? data.error : `请求失败 (${res.status})`);
  }
  return data as T;
}

export const studioApi = {
  getState: () => requestJson<StudioStateResponse>('/api/studio/state'),

  connectAccount: (payload: {
    mode: 'cookie' | 'demo';
    cookie?: string;
  }) =>
    requestJson<{ account: CreatorAccount; message: string }>('/api/account/connect', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  disconnectAccount: () =>
    requestJson<{ account: CreatorAccount; message: string }>('/api/account/disconnect', {
      method: 'POST',
    }),

  initQrSession: () =>
    requestJson<{
      sessionId: string;
      status: string;
      mode?: 'go-rod-browser' | 'preview';
      expiresInSec: number;
      creatorPortalUrl: string;
    }>('/api/account/qr/init', { method: 'POST' }),

  getQrStatus: (sessionId: string) =>
    requestJson<{
      sessionId: string;
      status: 'waiting' | 'syncing' | 'confirmed' | 'failed' | 'expired';
      mode?: 'go-rod-browser' | 'preview';
      message: string;
      error?: string;
      account?: CreatorAccount;
    }>(`/api/account/qr/status?sessionId=${encodeURIComponent(sessionId)}`),

  confirmQrSession: (payload: { sessionId: string }) =>
    requestJson<{ account: CreatorAccount; status: string }>('/api/account/qr/confirm', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  syncAccount: () =>
    requestJson<{
      state: StudioStateResponse;
      syncedDelta: { views: number; likes: number; followers: number };
    }>('/api/account/sync', { method: 'POST' }),

  updateAIConfig: (
    patch: Partial<AIConfig> & { gatewayApiKey?: string; clearGatewayKey?: boolean }
  ) =>
    requestJson<{ aiConfig: AIConfig; message: string }>('/api/ai/config', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  testAIConnection: (payload?: Partial<AIConfig> & { gatewayApiKey?: string }) =>
    requestJson<{
      ok: boolean;
      provider: string;
      endpoint: string;
      model: string;
      latencyMs: number;
      sampleOutput: string;
    }>('/api/ai/test', {
      method: 'POST',
      body: JSON.stringify(payload ?? {}),
    }),

  generateCopy: (payload: {
    filename: string;
    style?: CopyStyle;
    extraContext?: string;
    durationSec?: number;
  }) =>
    requestJson<GeneratedCopyResult>('/api/ai/generate-copy', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  batchGenerateCopy: (
    items: Array<{ id: string; filename: string; style?: CopyStyle }>
  ) =>
    requestJson<{ results: Array<{ id: string } & GeneratedCopyResult> }>(
      '/api/ai/batch-generate',
      {
        method: 'POST',
        body: JSON.stringify({ items }),
      }
    ),

  generateReplyDrafts: (payload: {
    videoTitle: string;
    commentContent: string;
    sentiment: CommentSentiment;
    tone: 'friendly' | 'witty' | 'helpful';
  }) =>
    requestJson<{ drafts: string[] }>('/api/ai/reply-draft', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  saveTask: (task: Partial<PublishTask>) =>
    requestJson<{ task: PublishTask }>('/api/tasks', {
      method: 'POST',
      body: JSON.stringify(task),
    }),

  publishTaskNow: (id: string) =>
    requestJson<{ task: PublishTask; state: StudioStateResponse }>(
      `/api/tasks/${encodeURIComponent(id)}/publish`,
      { method: 'POST' }
    ),

  deleteTask: (id: string) =>
    requestJson<{ ok: boolean }>(`/api/tasks/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  updateComment: (
    id: string,
    patch: {
      draftReply?: string;
      replyStatus?: ReplyStatus;
      sentReply?: string;
      sentiment?: CommentSentiment;
    }
  ) =>
    requestJson<{ comment: VideoComment }>(`/api/comments/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  updateBridgeConfig: (patch: Partial<BridgeConfig>) =>
    requestJson<{ bridgeConfig: BridgeConfig }>('/api/bridge/config', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),

  listGoFiles: () => requestJson<{ files: string[] }>('/api/go-backend/files'),

  getGoFileContent: (relPath: string) =>
    requestJson<{ path: string; content: string }>(
      `/api/go-backend/file?path=${encodeURIComponent(relPath)}`
    ),

  shutdownLocalServer: () =>
    requestJson<{ ok: boolean; message: string }>('/api/system/shutdown', {
      method: 'POST',
    }),
};
