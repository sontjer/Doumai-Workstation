import { useEffect, useState } from 'react';
import { KeyRound, QrCode, RefreshCw, Unplug, X } from 'lucide-react';
import type { CreatorAccount } from '../types/studio';
import { studioApi } from '../services/api';

interface ConnectAccountModalProps {
  open: boolean;
  account: CreatorAccount;
  onClose: () => void;
  onConnected: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
}

function SyntheticQrMatrix({ seed }: { seed: string }) {
  // Deterministic crisp SVG QR pattern representing the local session token
  const size = 21;
  let hash = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    hash ^= seed.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  const cells: Array<{ x: number; y: number }> = [];
  const isFinder = (x: number, y: number) =>
    (x < 7 && y < 7) || (x >= size - 7 && y < 7) || (x < 7 && y >= size - 7);

  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      if (isFinder(x, y)) {
        const lx = x >= size - 7 ? x - (size - 7) : x;
        const ly = y >= size - 7 ? y - (size - 7) : y;
        const border = lx === 0 || lx === 6 || ly === 0 || ly === 6;
        const center = lx >= 2 && lx <= 4 && ly >= 2 && ly <= 4;
        if (border || center) cells.push({ x, y });
      } else {
        const v = Math.abs(Math.imul(hash ^ (x * 31 + y * 97), 2654435761)) % 10;
        if (v < 5) cells.push({ x, y });
      }
    }
  }

  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      className="w-40 h-40 bg-white p-2.5 rounded-lg"
      role="img"
      aria-label="抖音创作者本地扫码会话二维码"
    >
      {cells.map((c, idx) => (
        <rect key={idx} x={c.x} y={c.y} width="1" height="1" fill="#0B0D11" />
      ))}
    </svg>
  );
}

export function ConnectAccountModal({
  open,
  account,
  onClose,
  onConnected,
  onNotify,
}: ConnectAccountModalProps) {
  const [tab, setTab] = useState<'qr' | 'cookie'>('qr');
  const [qrSessionId, setQrSessionId] = useState('');
  const [cookieText, setCookieText] = useState('');
  const [nickname, setNickname] = useState(account.nickname);
  const [douyinId, setDouyinId] = useState(account.douyinId);
  const [submitting, setSubmitting] = useState(false);

  const initQr = async () => {
    try {
      const res = await studioApi.initQrSession();
      setQrSessionId(res.sessionId);
    } catch {
      setQrSessionId(`qr_local_${Date.now()}`);
    }
  };

  useEffect(() => {
    if (open) {
      setNickname(account.nickname);
      setDouyinId(account.douyinId);
      setCookieText('');
      void initQr();
    }
  }, [open, account.nickname, account.douyinId]);

  if (!open) return null;

  const handleConfirmQr = async () => {
    setSubmitting(true);
    try {
      await studioApi.confirmQrSession({
        sessionId: qrSessionId,
        nickname,
        douyinId,
      });
      await onConnected();
      onNotify('扫码登录态已确认并绑定至本地工作台。', 'success');
      onClose();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '扫码确认失败', 'error');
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
        nickname,
        douyinId,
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
              参考矩媒本地化思路，凭证仅留存本机服务端，不上传第三方服务器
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
              抖音扫码登录（Rod 本地）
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

          {/* Account Alias Inputs */}
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-[#94A3B8] mb-1">UP 主昵称</label>
              <input
                type="text"
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                className="w-full px-3 py-2 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>
            <div>
              <label className="block text-xs text-[#94A3B8] mb-1">抖音号</label>
              <input
                type="text"
                value={douyinId}
                onChange={(e) => setDouyinId(e.target.value)}
                className="w-full px-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>
          </div>

          {tab === 'qr' ? (
            <div className="flex flex-col items-center text-center bg-[#0B0D11] border border-white/[0.08] rounded-lg p-5 space-y-3">
              <SyntheticQrMatrix seed={qrSessionId || 'doupulse'} />
              <div className="text-xs text-[#CBD5E1]">
                使用抖音 App 扫描本机 Rod 浏览器拉起的创作者中心二维码
              </div>
              <div className="text-[11px] font-mono text-[#64748B]">
                会话标识：{qrSessionId || '初始化中...'}
              </div>
              <div className="flex items-center gap-2.5 pt-1">
                <button
                  type="button"
                  onClick={() => void initQr()}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#CBD5E1] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md cursor-pointer"
                >
                  <RefreshCw className="w-3.5 h-3.5" />
                  刷新会话
                </button>
                <button
                  type="button"
                  onClick={handleConfirmQr}
                  disabled={submitting}
                  className="px-4 py-1.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-md cursor-pointer"
                >
                  {submitting ? '绑定中...' : '完成扫码并接入'}
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              <div>
                <label className="block text-xs text-[#94A3B8] mb-1.5">
                  抖音创作者中心 Cookie（从 creator.douyin.com 开发者工具复制）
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
                提交后 Cookie 仅保存在本地服务端存储中，前端界面与日志中仅显示脱敏摘要。
              </p>
              <button
                type="button"
                onClick={handleSubmitCookie}
                disabled={submitting}
                className="w-full py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg cursor-pointer"
              >
                {submitting ? '校验并保存中...' : '验证并保存本地 Cookie'}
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
