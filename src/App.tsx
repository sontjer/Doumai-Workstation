import { useCallback, useEffect, useState } from 'react';
import {
  BarChart3,
  Clock,
  Menu,
  MessageSquare,
  Plus,
  Power,
  Server,
  SlidersHorizontal,
  UploadCloud,
  X,
} from 'lucide-react';
import type { PublishTask, StudioStateResponse } from './types/studio';
import { studioApi } from './services/api';
import { OverviewView } from './components/OverviewView';
import { UploadStudioView } from './components/UploadStudioView';
import { QueueView } from './components/QueueView';
import { CommentsView } from './components/CommentsView';
import { GoBridgeView } from './components/GoBridgeView';
import { AiConfigView } from './components/AiConfigView';
import { ConnectAccountModal } from './components/ConnectAccountModal';
import { MediaImage } from './components/MediaImage';

type NavTab = 'overview' | 'upload' | 'queue' | 'comments' | 'ai-config' | 'bridge';

interface ToastMessage {
  id: number;
  text: string;
  tone: 'success' | 'error' | 'info';
}

const NAV_ITEMS: Array<{
  id: NavTab;
  label: string;
  breadcrumb: string;
  icon: typeof BarChart3;
}> = [
  { id: 'overview', label: '账号与数据', breadcrumb: '账号数据概览与作品明细', icon: BarChart3 },
  { id: 'upload', label: '创作与批量上传', breadcrumb: '双封面素材编排与 AI 文案生成', icon: UploadCloud },
  { id: 'queue', label: '草稿与定时队列', breadcrumb: '本地草稿箱与发布排期', icon: Clock },
  { id: 'comments', label: '评论工作台', breadcrumb: '评论情绪筛选与 AI 快捷回复', icon: MessageSquare },
  { id: 'ai-config', label: 'AI 模型配置', breadcrumb: 'AI 模型与本地 OpenAI Responses 网关配置', icon: SlidersHorizontal },
  { id: 'bridge', label: 'Go 本地引擎', breadcrumb: 'Go 轻量后端与本机桥接部署', icon: Server },
];

export default function App() {
  const [state, setState] = useState<StudioStateResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<NavTab>('overview');
  const [syncing, setSyncing] = useState(false);
  const [connectModalOpen, setConnectModalOpen] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [editingTask, setEditingTask] = useState<PublishTask | null>(null);
  const [commentVideoFilter, setCommentVideoFilter] = useState<string>('all');
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const [confirmShutdown, setConfirmShutdown] = useState(false);
  const [shuttingDown, setShuttingDown] = useState(false);
  const [serverStopped, setServerStopped] = useState(false);

  const notify = useCallback(
    (text: string, tone: 'success' | 'error' | 'info' = 'info') => {
      const id = Date.now() + Math.random();
      setToasts((prev) => [...prev.slice(-2), { id, text, tone }]);
      setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, 3600);
    },
    []
  );

  const fetchState = useCallback(async () => {
    try {
      const data = await studioApi.getState();
      setState(data);
      setLoadError(null);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : '加载本地工作台数据失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void fetchState();
  }, [fetchState]);

  const handleSyncAccount = async () => {
    setSyncing(true);
    try {
      const res = await studioApi.syncAccount();
      setState(res.state);
      notify(
        `同步完成：播放 +${res.syncedDelta.views}、点赞 +${res.syncedDelta.likes}、粉丝 +${res.syncedDelta.followers}。`,
        'success'
      );
    } catch (err) {
      notify(err instanceof Error ? err.message : '同步数据失败', 'error');
    } finally {
      setSyncing(false);
    }
  };

  const handleShutdownLocalServer = async () => {
    setShuttingDown(true);
    try {
      await studioApi.shutdownLocalServer();
      setServerStopped(true);
    } catch (err) {
      notify(err instanceof Error ? err.message : '退出本地服务失败', 'error');
      setConfirmShutdown(false);
    } finally {
      setShuttingDown(false);
    }
  };

  const activeNavMeta = NAV_ITEMS.find((n) => n.id === activeTab) ?? NAV_ITEMS[0];
  const pendingCommentsCount =
    state?.comments.filter((c) => c.replyStatus !== 'replied').length ?? 0;
  const scheduledCount =
    state?.tasks.filter((t) => t.status === 'scheduled').length ?? 0;

  return (
    <div className="min-h-screen bg-[#0B0D11] text-[#F1F5F9] flex">
      {/* Mobile Sidebar Backdrop */}
      {mobileNavOpen && (
        <div
          className="fixed inset-0 z-40 bg-black/60 lg:hidden"
          onClick={() => setMobileNavOpen(false)}
        />
      )}

      {/* Left Fixed Sidebar (248px) */}
      <aside
        className={`fixed lg:sticky top-0 left-0 z-50 lg:z-auto h-screen w-[248px] shrink-0 bg-[#0F131B] border-r border-white/[0.08] flex flex-col justify-between transition-transform duration-200 ${
          mobileNavOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'
        }`}
      >
        <div>
          {/* Brand Header */}
          <div className="h-16 px-5 border-b border-white/[0.08] flex items-center justify-between">
            <div className="flex flex-col justify-center min-w-0">
              <img
                src="/assets/sontjer-logo.png"
                alt="SONTJER"
                className="h-[26px] w-auto object-contain object-left select-none"
              />
              <span className="text-[10px] tracking-[0.14em] text-[#64748B] mt-0.5 leading-none">
                抖脉工作台
              </span>
            </div>
            <button
              type="button"
              onClick={() => setMobileNavOpen(false)}
              aria-label="关闭导航栏"
              className="p-1 text-[#94A3B8] hover:text-white lg:hidden cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          {/* Primary Navigation */}
          <nav className="p-3 space-y-1">
            {NAV_ITEMS.map((item) => {
              const Icon = item.icon;
              const isActive = activeTab === item.id;
              const countHint =
                item.id === 'comments' && pendingCommentsCount > 0
                  ? pendingCommentsCount
                  : item.id === 'queue' && scheduledCount > 0
                  ? scheduledCount
                  : null;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => {
                    setActiveTab(item.id);
                    setMobileNavOpen(false);
                  }}
                  className={`w-full flex items-center justify-between gap-2 px-3 py-2.5 rounded-lg text-sm transition-colors cursor-pointer whitespace-nowrap ${
                    isActive
                      ? 'bg-[#1A202C] text-white font-medium'
                      : 'text-[#94A3B8] hover:text-white hover:bg-white/[0.03]'
                  }`}
                >
                  <span className="flex items-center gap-2.5 min-w-0">
                    <Icon
                      className={`w-4 h-4 shrink-0 ${
                        isActive ? 'text-[#FE2C55]' : 'text-[#64748B]'
                      }`}
                    />
                    <span className="truncate">{item.label}</span>
                  </span>
                  {countHint !== null && (
                    <span className="font-mono tabular-nums text-[11px] text-[#94A3B8]">
                      {countHint}
                    </span>
                  )}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Bottom Creator Profile Trigger & Local Engine Exit */}
        {state && (
          <div className="p-3 border-t border-white/[0.08] space-y-2">
            <button
              type="button"
              onClick={() => setConnectModalOpen(true)}
              className="w-full p-2.5 rounded-lg hover:bg-white/[0.04] transition-colors flex items-center gap-3 text-left cursor-pointer"
            >
              <MediaImage
                src={state.account.avatar}
                alt={state.account.nickname}
                className="w-9 h-9 rounded-lg object-cover border border-white/10 shrink-0"
              />
              <div className="min-w-0 flex-1">
                <div className="text-xs font-medium text-white truncate">
                  {state.account.nickname}
                </div>
                <div className="text-[11px] text-[#64748B] truncate">
                  {state.account.connected ? '点击切换账号或凭证' : '未连接 · 点击登录'}
                </div>
              </div>
            </button>

            {state.bridgeConfig.mode === 'go-local' && (
              confirmShutdown ? (
                <div className="flex items-center gap-1.5 px-1">
                  <button
                    type="button"
                    disabled={shuttingDown}
                    onClick={() => void handleShutdownLocalServer()}
                    className="flex-1 py-1.5 rounded-md text-[11px] font-medium bg-[#FE2C55] hover:bg-[#E0244A] text-white transition-colors cursor-pointer disabled:opacity-50"
                  >
                    {shuttingDown ? '正在退出...' : '确认退出'}
                  </button>
                  <button
                    type="button"
                    disabled={shuttingDown}
                    onClick={() => setConfirmShutdown(false)}
                    className="px-2.5 py-1.5 rounded-md text-[11px] text-[#94A3B8] hover:text-white bg-white/[0.05] hover:bg-white/[0.08] transition-colors cursor-pointer"
                  >
                    取消
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => setConfirmShutdown(true)}
                  className="w-full flex items-center justify-center gap-1.5 py-1.5 px-2.5 rounded-lg text-[11px] text-[#64748B] hover:text-[#FCA5A5] hover:bg-[#EF4444]/10 transition-colors cursor-pointer"
                >
                  <Power className="w-3.5 h-3.5" />
                  <span>退出本地服务</span>
                </button>
              )
            )}
          </div>
        )}
      </aside>

      {/* Main Content Shell */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Clean Contextual Top Bar */}
        <header className="h-16 sticky top-0 z-30 bg-[#0B0D11]/90 backdrop-blur-md border-b border-white/[0.08] px-5 lg:px-8 flex items-center justify-between gap-6">
          <div className="flex items-center gap-3 min-w-0">
            <button
              type="button"
              onClick={() => setMobileNavOpen(true)}
              aria-label="打开导航菜单"
              className="p-2 text-[#94A3B8] hover:text-white lg:hidden cursor-pointer"
            >
              <Menu className="w-5 h-5" />
            </button>
            <div className="flex items-center gap-2 text-sm min-w-0">
              <span className="text-[#94A3B8] hidden sm:inline whitespace-nowrap tracking-wider font-medium">
                SONTJER
              </span>
              <span className="text-[#475569] hidden sm:inline" aria-hidden="true">
                /
              </span>
              <h1 className="font-semibold text-white truncate">
                {activeNavMeta.breadcrumb}
              </h1>
            </div>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            {activeTab !== 'upload' && (
              <button
                type="button"
                onClick={() => setActiveTab('upload')}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                上传视频素材
              </button>
            )}
          </div>
        </header>

        {/* Viewport Container */}
        <main className="flex-1 p-5 lg:p-8 max-w-[1360px] w-full mx-auto">
          {loading ? (
            <div className="space-y-6 animate-pulse">
              <div className="h-24 bg-[#131720] border border-white/[0.06] rounded-xl" />
              <div className="grid grid-cols-1 sm:grid-cols-4 gap-4">
                {[0, 1, 2, 3].map((i) => (
                  <div
                    key={i}
                    className="h-28 bg-[#131720] border border-white/[0.06] rounded-xl"
                  />
                ))}
              </div>
              <div className="h-64 bg-[#131720] border border-white/[0.06] rounded-xl" />
            </div>
          ) : loadError || !state ? (
            <div className="bg-[#131720] border border-white/[0.08] rounded-xl p-10 text-center space-y-3">
              <p className="text-sm text-[#EF4444]">
                {loadError || '无法获取本地工作台数据'}
              </p>
              <button
                type="button"
                onClick={() => void fetchState()}
                className="px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg cursor-pointer"
              >
                重新加载
              </button>
            </div>
          ) : (
            <>
              {activeTab === 'overview' && (
                <OverviewView
                  account={state.account}
                  videos={state.videos}
                  comments={state.comments}
                  syncing={syncing}
                  onSyncAccount={handleSyncAccount}
                  onOpenConnectModal={() => setConnectModalOpen(true)}
                  onJumpToComments={(videoId) => {
                    setCommentVideoFilter(videoId);
                    setActiveTab('comments');
                  }}
                  onJumpToComposer={() => setActiveTab('upload')}
                />
              )}

              {activeTab === 'upload' && (
                <UploadStudioView
                  aiConfig={state.aiConfig}
                  editingTask={editingTask}
                  onClearEditingTask={() => setEditingTask(null)}
                  onTasksChanged={fetchState}
                  onNotify={notify}
                  onJumpToQueue={() => setActiveTab('queue')}
                  onOpenAiConfig={() => setActiveTab('ai-config')}
                />
              )}

              {activeTab === 'queue' && (
                <QueueView
                  tasks={state.tasks}
                  onEditTask={(task) => {
                    setEditingTask(task);
                    setActiveTab('upload');
                  }}
                  onTasksChanged={fetchState}
                  onNotify={notify}
                  onJumpToComposer={() => setActiveTab('upload')}
                />
              )}

              {activeTab === 'comments' && (
                <CommentsView
                  aiConfig={state.aiConfig}
                  comments={state.comments}
                  videos={state.videos}
                  initialVideoFilter={commentVideoFilter}
                  onCommentsChanged={fetchState}
                  onNotify={notify}
                  onOpenAiConfig={() => setActiveTab('ai-config')}
                />
              )}

              {activeTab === 'ai-config' && (
                <AiConfigView
                  aiConfig={state.aiConfig}
                  onConfigUpdated={fetchState}
                  onNotify={notify}
                />
              )}

              {activeTab === 'bridge' && (
                <GoBridgeView
                  bridgeConfig={state.bridgeConfig}
                  onConfigUpdated={fetchState}
                  onNotify={notify}
                />
              )}
            </>
          )}
        </main>
      </div>

      {/* Account Connection Modal */}
      {state && (
        <ConnectAccountModal
          open={connectModalOpen}
          account={state.account}
          onClose={() => setConnectModalOpen(false)}
          onConnected={fetchState}
          onNotify={notify}
        />
      )}

      {/* Subtle Toast Stack */}
      {toasts.length > 0 && (
        <div className="fixed bottom-5 right-5 z-50 space-y-2 max-w-sm">
          {toasts.map((t) => (
            <div
              key={t.id}
              className={`px-4 py-2.5 rounded-lg border text-xs shadow-lg backdrop-blur-md ${
                t.tone === 'error'
                  ? 'bg-[#2A1217]/95 border-[#EF4444]/40 text-[#FCA5A5]'
                  : t.tone === 'success'
                  ? 'bg-[#10241A]/95 border-[#22C55E]/40 text-[#86EFAC]'
                  : 'bg-[#131720]/95 border-white/15 text-[#E2E8F0]'
              }`}
            >
              {t.text}
            </div>
          ))}
        </div>
      )}
      {/* Clean Local Shutdown Confirmation Screen */}
      {serverStopped && (
        <div className="fixed inset-0 z-50 bg-[#0B0D11]/95 backdrop-blur-md flex items-center justify-center p-6">
          <div className="max-w-sm w-full bg-[#131720] border border-white/[0.1] rounded-xl p-7 text-center space-y-4">
            <div className="w-11 h-11 rounded-full bg-[#22C55E]/15 text-[#22C55E] flex items-center justify-center mx-auto">
              <Power className="w-5 h-5" />
            </div>
            <div className="space-y-1.5">
              <h2 className="text-base font-semibold text-white">本地服务已安全退出</h2>
              <p className="text-xs text-[#94A3B8] leading-relaxed">
                后台进程与本地数据库已关闭，现在可以直接关闭此浏览器标签页。下次使用时再次双击 <span className="font-mono text-[#E2E8F0]">doupulse-windows-amd64.exe</span> 即可。
              </p>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
