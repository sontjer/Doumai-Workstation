import { useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  ExternalLink,
  KeyRound,
  Loader2,
  QrCode,
  RefreshCw,
  Unplug,
  X,
} from 'lucide-react';
import type { CreatorAccount } from '../types/studio';
import { studioApi } from '../services/api';

interface ConnectAccountModalProps {
  open: boolean;
  account: CreatorAccount;
  onClose: () => void;
  onConnected: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
}

type QrFlowStatus = 'idle' | 'starting' | 'waiting' | 'syncing' | 'confirmed' | 'failed';

export function ConnectAccountModal({
  open,
  account,
  onClose,
  onConnected,
  onNotify,
}: ConnectAccountModalProps) {
  const [tab, setTab] = useState<'qr' | 'cookie'>('qr');
  const [qrSessionId, setQrSessionId] = useState('');
  const [qrMode, setQrMode] = useState<'go-rod-browser' | 'preview' | null>(null);
  const [qrStatus, setQrStatus] = useState<QrFlowStatus>('idle');
  const [qrMessage, setQrMessage] = useState('');
  const [cookieText, setCookieText] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const pollTimerRef = useRef<number | null>(null);
  const mountedRef = useRef(true);

  const stopPolling = () => {
    if (pollTimerRef.current !== null) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
  };

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      stopPolling();
    };
  }, []);

  useEffect(() => {
    if (!open) {
      stopPolling();
      setQrStatus('idle');
      setQrSessionId('');
      setQrMode(null);
      setQrMessage('');
      setCookieText('');
    }
  }, [open]);

  if (!open) return null;

  const startQrLogin = async () => {
    stopPolling();
    setQrStatus('starting');
    setQrMessage('正在拉起本机浏览器并打开抖音创作者中心...');
    try {
      const res = await studioApi.initQrSession();
      if (!mountedRef.current) return;
      const mode = res.mode === 'go-rod-browser' ? 'go-rod-browser' : 'preview';
      setQrSessionId(res.sessionId);
      setQrMode(mode);
      setQrStatus('waiting');

      if (mode === 'go-rod-browser') {
        setQrMessage('请在弹出的浏览器窗口中使用抖音 App 扫码登录，完成后会自动同步 UP 主资料与作品...');
        pollTimerRef.current = window.setInterval(async () => {
          try {
            const st = await studioApi.getQrStatus(res.sessionId);
            if (!mountedRef.current) return;
            if (st.message) setQrMessage(st.message);

            if (st.status === 'syncing') {
              setQrStatus('syncing');
            } else if (st.status === 'confirmed') {
              stopPolling();
              setQrStatus('confirmed');
              await onConnected();
              onNotify(st.message || '抖音扫码登录成功，已自动同步真实 UP 主数据。', 'success');
              onClose();
            } else if (st.status === 'failed' || st.status === 'expired') {
              stopPolling();
              setQrStatus('failed');
              setQrMessage(st.error || st.message || '扫码登录未完成，请重试。');
            }
          } catch {
            // Ignore transient polling hiccups while browser launches
          }
        }, 1500);
      } else {
        setQrMessage(
          '当前为云端预览模式；在本地 Windows/macOS 独立程序（doupulse.exe）中点击此按钮会弹出真实浏览器完成抖音扫码并自动拉取账号数据。'
        );
      }
    } catch (err) {
      setQrStatus('failed');
      setQrMessage(err instanceof Error ? err.message : '启动扫码会话失败');
    }
  };

  const handleManualConfirmQr = async () => {
    setSubmitting(true);
    setQrMessage('正在读取本机浏览器登录态并同步 UP 主资料、作品与评论...');
    try {
      await studioApi.confirmQrSession({ sessionId: qrSessionId || `manual_${Date.now()}` });
      stopPolling();
      await onConnected();
      onNotify('已读取本机登录态并完成 UP 主数据同步。', 'success');
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : '读取登录态失败，请确认已在浏览器中完成登录';
      setQrMessage(msg);
      onNotify(msg, 'error');
    } finally {
      setSubmitting(false);
    }
  };

  const handleSubmitCookie = async () => {
    setSubmitting(true);
    try {
      const res = await studioApi.connectAccount({
        mode: 'cookie',
        cookie: cookieText,
      });
      await onConnected();
      onNotify(res.message, 'success');
      onClose();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Cookie 接入失败', 'error');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDisconnect = async () => {
    setSubmitting(true);
    try {
      stopPolling();
      const res = await studioApi.disconnectAccount();
      await onConnected();
      onNotify(res.message, 'info');
      onClose();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '断开连接失败', 'error');
    } finally {
      setSubmitting(false);
    }
  };

  const handleLoadDemo = async () => {
    setSubmitting(true);
    try {
      stopPolling();
      const res = await studioApi.connectAccount({ mode: 'demo' });
      await onConnected();
      onNotify(res.message, 'success');
      onClose();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '恢复示范账号失败', 'error');
    } finally {
      setSubmitting(false);
    }
  };

  const isWorking = qrStatus === 'starting' || qrStatus === 'waiting' || qrStatus === 'syncing';

  return (
    <div
      className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg bg-[#131720] border border-white/10 rounded-xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-5 py-4 border-b border-white/[0.08] flex items-center justify-between">
          <div>
            <h3 className="text-sm font-semibold text-white">
              抖音创作者账号本地接入
            </h3>
            <p className="text-xs text-[#64748B] mt-0.5">
              登录成功后自动读取 UP 主昵称、抖音号、粉丝与作品数据，无需手动填写
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="p-1.5 text-[#94A3B8] hover:text-white rounded-md cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 space-y-5">
          {/* Mode Tabs */}
          <div className="grid grid-cols-2 gap-1 p-1 bg-[#0B0D11] border border-white/[0.08] rounded-lg">
            <button
              type="button"
              onClick={() => setTab('qr')}
              className={`inline-flex items-center justify-center gap-1.5 py-2 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                tab === 'qr'
                  ? 'bg-[#1A202C] text-white'
                  : 'text-[#94A3B8] hover:text-white'
              }`}
            >
              <QrCode className="w-3.5 h-3.5" />
              抖音扫码登录（自动同步）
            </button>
            <button
              type="button"
              onClick={() => setTab('cookie')}
              className={`inline-flex items-center justify-center gap-1.5 py-2 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                tab === 'cookie'
                  ? 'bg-[#1A202C] text-white'
                  : 'text-[#94A3B8] hover:text-white'
              }`}
            >
              <KeyRound className="w-3.5 h-3.5" />
              导入创作者 Cookie
            </button>
          </div>

          {tab === 'qr' ? (
            <div className="bg-[#0B0D11] border border-white/[0.08] rounded-lg p-5 space-y-4">
              {qrStatus === 'idle' ? (
                <div className="text-center space-y-3 py-2">
                  <div className="w-12 h-12 rounded-xl bg-[#FE2C55]/10 border border-[#FE2C55]/25 flex items-center justify-center mx-auto">
                    <QrCode className="w-6 h-6 text-[#FE2C55]" />
                  </div>
                  <div className="space-y-1">
                    <div className="text-sm font-medium text-white">
                      通过本机浏览器安全扫码登录
                    </div>
                    <p className="text-xs text-[#94A3B8] leading-relaxed">
                      点击下方按钮后将拉起本机 Chrome/Edge 打开抖音创作者中心。使用抖音 App 扫码并进入后台后，程序会自动抓取您的真实账号资料并保存本地会话。
                    </p>
                  </div>
                  <button
                    type="button"
                    onClick={() => void startQrLogin()}
                    className="inline-flex items-center justify-center gap-2 px-5 py-2.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg cursor-pointer"
                  >
                    <ExternalLink className="w-3.5 h-3.5" />
                    启动本机浏览器扫码登录
                  </button>
                </div>
              ) : (
                <div className="space-y-4">
                  <div className="flex items-start gap-3">
                    <div className="mt-0.5 shrink-0">
                      {qrStatus === 'failed' ? (
                        <AlertCircle className="w-5 h-5 text-[#EF4444]" />
                      ) : qrStatus === 'confirmed' ? (
                        <CheckCircle2 className="w-5 h-5 text-[#10B981]" />
                      ) : (
                        <Loader2 className="w-5 h-5 text-[#25F4EE] animate-spin" />
                      )}
                    </div>
                    <div className="space-y-1 min-w-0">
                      <div className="text-xs font-medium text-white">
                        {qrStatus === 'starting' && '正在启动本机浏览器...'}
                        {qrStatus === 'waiting' &&
                          (qrMode === 'go-rod-browser'
                            ? '等待在弹出浏览器中完成抖音扫码...'
                            : '云端预览模式说明')}
                        {qrStatus === 'syncing' && '登录成功，正在自动同步真实账号数据...'}
                        {qrStatus === 'confirmed' && '账号同步完成'}
                        {qrStatus === 'failed' && '扫码同步未完成'}
                      </div>
                      <p className="text-xs text-[#94A3B8] leading-relaxed break-words">
                        {qrMessage}
                      </p>
                      {qrSessionId && (
                        <div className="text-[11px] font-mono text-[#64748B] pt-0.5">
                          会话 ID：{qrSessionId}
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Step Indicator */}
                  {qrMode === 'go-rod-browser' && (
                    <div className="grid grid-cols-3 gap-2 text-[11px] pt-1">
                      <div className="px-2.5 py-2 rounded-md bg-[#131720] border border-white/[0.08] text-[#CBD5E1]">
                        1. 弹出浏览器扫码
                      </div>
                      <div
                        className={`px-2.5 py-2 rounded-md border ${
                          qrStatus === 'syncing' || qrStatus === 'confirmed'
                            ? 'bg-[#25F4EE]/10 border-[#25F4EE]/30 text-[#25F4EE]'
                            : 'bg-[#131720] border-white/[0.08] text-[#64748B]'
                        }`}
                      >
                        2. 自动读取 UP 主资料
                      </div>
                      <div
                        className={`px-2.5 py-2 rounded-md border ${
                          qrStatus === 'confirmed'
                            ? 'bg-[#10B981]/10 border-[#10B981]/30 text-[#10B981]'
                            : 'bg-[#131720] border-white/[0.08] text-[#64748B]'
                        }`}
                      >
                        3. 写入本地 SQLite
                      </div>
                    </div>
                  )}

                  <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => void startQrLogin()}
                      disabled={submitting}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#CBD5E1] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md cursor-pointer"
                    >
                      <RefreshCw className="w-3.5 h-3.5" />
                      重新打开扫码窗口
                    </button>
                    <button
                      type="button"
                      onClick={handleManualConfirmQr}
                      disabled={submitting || (qrMode === 'go-rod-browser' && qrStatus === 'syncing')}
                      className="px-3.5 py-1.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-md cursor-pointer"
                    >
                      {submitting
                        ? '正在同步账号...'
                        : qrMode === 'preview'
                        ? '预览模式模拟接入'
                        : '已扫码完成，手动触发同步'}
                    </button>
                  </div>
                </div>
              )}

              {isWorking && qrMode === 'go-rod-browser' && (
                <p className="text-[11px] text-[#64748B] border-t border-white/[0.06] pt-3">
                  提示：如果抖音扫码后弹出短信或滑块二次验证，请在弹出的浏览器窗口中完成验证，进入创作者首页后本弹窗会自动关闭并展示您的账号。
                </p>
              )}
            </div>
          ) : (
            <div className="space-y-3">
              <div>
                <label className="block text-xs text-[#94A3B8] mb-1.5">
                  抖音创作者中心 Cookie（从 creator.douyin.com 开发者工具 Network 请求头复制）
                </label>
                <textarea
                  rows={4}
                  value={cookieText}
                  onChange={(e) => setCookieText(e.target.value)}
                  placeholder="粘贴包含 sessionid=...; ttwid=...; passport_csrf_token=... 的 Cookie 字符串"
                  className="w-full px-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60 resize-none"
                />
              </div>
              <p className="text-[11px] text-[#64748B]">
                验证通过后会自动拉取您的真实昵称、抖音号、粉丝数与作品列表；Cookie 仅保存在本机浏览器目录与本地数据库。
              </p>
              <button
                type="button"
                onClick={handleSubmitCookie}
                disabled={submitting}
                className="w-full py-2.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg cursor-pointer"
              >
                {submitting ? '正在校验 Cookie 并同步账号...' : '验证 Cookie 并自动同步账号'}
              </button>
            </div>
          )}

          {/* Footer utilities */}
          <div className="pt-3 border-t border-white/[0.08] flex items-center justify-between text-xs">
            <button
              type="button"
              onClick={handleLoadDemo}
              disabled={submitting}
              className="text-[#25F4EE] hover:underline cursor-pointer"
            >
              重置为示范创作者数据
            </button>
            {account.connected && (
              <button
                type="button"
                onClick={handleDisconnect}
                disabled={submitting}
                className="inline-flex items-center gap-1 text-[#EF4444] hover:underline cursor-pointer"
              >
                <Unplug className="w-3.5 h-3.5" />
                断开当前账号并清除凭证
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
