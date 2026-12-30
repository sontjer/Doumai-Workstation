import { useMemo, useState } from 'react';
import {
  ArrowUpRight,
  ChevronRight,
  MessageSquare,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import type {
  CreatorAccount,
  DailyMetricPoint,
  PublishedVideo,
  VideoComment,
} from '../types/studio';
import {
  formatCompactCount,
  formatDuration,
  formatExactNumber,
  formatIsoDateTime,
} from '../utils/format';
import { MediaImage } from './MediaImage';

interface OverviewViewProps {
  account: CreatorAccount;
  videos: PublishedVideo[];
  comments: VideoComment[];
  syncing: boolean;
  onSyncAccount: () => void;
  onOpenConnectModal: () => void;
  onJumpToComments: (videoId: string) => void;
  onJumpToComposer: () => void;
}

type TrendMetricKey = 'views' | 'newFollowers' | 'likes';
type SortKey = 'publishedAt' | 'views' | 'likes' | 'completionRate';

const METRIC_META: Record<
  TrendMetricKey,
  { label: string; color: string; unit: string }
> = {
  views: { label: '每日播放量', color: '#25F4EE', unit: '次' },
  newFollowers: { label: '每日净增粉丝', color: '#FE2C55', unit: '人' },
  likes: { label: '每日新增获赞', color: '#E2E8F0', unit: '赞' },
};

function TrendChart({
  data,
  metric,
}: {
  data: DailyMetricPoint[];
  metric: TrendMetricKey;
}) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const meta = METRIC_META[metric];

  const width = 760;
  const height = 210;
  const padX = 18;
  const padTop = 20;
  const padBottom = 30;
  const chartW = width - padX * 2;
  const chartH = height - padTop - padBottom;

  const values = data.map((d) => d[metric]);
  const rawMax = Math.max(...values, 1);
  const rawMin = Math.min(...values, 0);
  const maxVal = rawMax > 0 ? rawMax * 1.12 : 1;
  const minVal = rawMin < 0 ? rawMin * 1.12 : 0;
  const span = Math.max(maxVal - minVal, 1);
  const zeroY = padTop + chartH - ((0 - minVal) / span) * chartH;
  const stepX = data.length > 1 ? chartW / (data.length - 1) : chartW;

  const points = data.map((d, idx) => {
    const x = padX + idx * stepX;
    const y = padTop + chartH - ((d[metric] - minVal) / span) * chartH;
    return { x, y, raw: d };
  });

  const linePath = points
    .map((p, idx) => `${idx === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
    .join(' ');
  const areaPath =
    points.length > 0
      ? `${linePath} L ${points[points.length - 1].x.toFixed(1)} ${zeroY.toFixed(1)} L ${points[0].x.toFixed(1)} ${zeroY.toFixed(1)} Z`
      : '';

  const activePoint = hoverIdx !== null ? points[hoverIdx] : points[points.length - 1];
  const activeVal = activePoint ? activePoint.raw[metric] : 0;
  const formattedActiveVal =
    metric === 'newFollowers' && activeVal > 0
      ? `+${formatExactNumber(activeVal)}`
      : formatExactNumber(activeVal);

  return (
    <div className="relative">
      <div className="flex items-baseline justify-between mb-3">
        <div className="flex items-baseline gap-3">
          <span className="text-xs text-[#94A3B8]">{activePoint?.raw.date ?? '--'}</span>
          <span className="font-mono tabular-nums text-xl font-semibold text-white">
            {formattedActiveVal}
          </span>
          <span className="text-xs text-[#64748B]">{meta.unit}</span>
        </div>
        <span className="text-xs text-[#64748B]">
          近 {Math.max(data.length, 1)} 日每日数据明细（悬停查看单日）
        </span>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="w-full h-[210px] overflow-visible"
        onMouseLeave={() => setHoverIdx(null)}
      >
        <defs>
          <linearGradient id={`grad-${metric}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={meta.color} stopOpacity="0.22" />
            <stop offset="100%" stopColor={meta.color} stopOpacity="0.0" />
          </linearGradient>
        </defs>

        {[0, 0.33, 0.66, 1].map((ratio) => {
          const y = padTop + chartH * ratio;
          return (
            <line
              key={ratio}
              x1={padX}
              x2={width - padX}
              y1={y}
              y2={y}
              stroke="rgba(255,255,255,0.06)"
              strokeDasharray="3 4"
            />
          );
        })}

        {areaPath && <path d={areaPath} fill={`url(#grad-${metric})`} />}
        {linePath && (
          <path
            d={linePath}
            fill="none"
            stroke={meta.color}
            strokeWidth="2"
            strokeLinejoin="round"
            strokeLinecap="round"
          />
        )}

        {activePoint && (
          <>
            <line
              x1={activePoint.x}
              x2={activePoint.x}
              y1={padTop}
              y2={padTop + chartH}
              stroke="rgba(255,255,255,0.18)"
              strokeWidth="1"
            />
            <circle
              cx={activePoint.x}
              cy={activePoint.y}
              r="4.5"
              fill="#0B0D11"
              stroke={meta.color}
              strokeWidth="2.5"
            />
          </>
        )}

        {points.map((p, idx) => (
          <g key={p.raw.date}>
            {(idx === 0 || idx === points.length - 1 || idx % 3 === 0) && (
              <text
                x={p.x}
                y={height - 6}
                textAnchor="middle"
                className="fill-[#64748B] text-[10px] font-mono"
              >
                {p.raw.date}
              </text>
            )}
            <rect
              x={p.x - stepX / 2}
              y={padTop}
              width={stepX}
              height={chartH}
              fill="transparent"
              className="cursor-crosshair"
              onMouseEnter={() => setHoverIdx(idx)}
            />
          </g>
        ))}
      </svg>
    </div>
  );
}

export function OverviewView({
  account,
  videos,
  comments,
  syncing,
  onSyncAccount,
  onOpenConnectModal,
  onJumpToComments,
  onJumpToComposer,
}: OverviewViewProps) {
  const [trendMetric, setTrendMetric] = useState<TrendMetricKey>('views');
  const [searchQuery, setSearchQuery] = useState('');
  const [sortKey, setSortKey] = useState<SortKey>('publishedAt');
  const [selectedVideo, setSelectedVideo] = useState<PublishedVideo | null>(null);

  const filteredVideos = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const list = q
      ? videos.filter(
          (v) =>
            v.title.toLowerCase().includes(q) ||
            v.description.toLowerCase().includes(q) ||
            v.tags.some((t) => t.toLowerCase().includes(q))
        )
      : [...videos];

    list.sort((a, b) => {
      if (sortKey === 'publishedAt') {
        return b.publishedAt.localeCompare(a.publishedAt);
      }
      return b[sortKey] - a[sortKey];
    });
    return list;
  }, [videos, searchQuery, sortKey]);

  const selectedVideoComments = useMemo(() => {
    if (!selectedVideo) return [];
    return comments.filter((c) => c.videoId === selectedVideo.id);
  }, [comments, selectedVideo]);

  return (
    <div className="space-y-6">
      {/* Creator Account Banner */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5 flex flex-col lg:flex-row lg:items-center justify-between gap-5">
        <div className="flex items-start sm:items-center gap-4 min-w-0">
          <MediaImage
            src={account.avatar}
            alt={account.nickname}
            className="w-14 h-14 rounded-xl object-cover border border-white/10 shrink-0"
          />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h2 className="text-lg font-semibold text-white truncate">
                {account.nickname}
              </h2>
              <span className="font-mono text-xs text-[#94A3B8]">
                @{account.douyinId}
              </span>
              <span className="text-xs text-[#64748B]" aria-hidden="true">
                ·
              </span>
              <span
                className={`text-xs font-medium ${
                  account.connected ? 'text-[#22C55E]' : 'text-[#F59E0B]'
                }`}
              >
                {account.connected
                  ? account.connectionMode === 'qr'
                    ? '扫码已连接'
                    : account.connectionMode === 'cookie'
                    ? 'Cookie 已接入'
                    : '本地示范账号'
                  : '未连接账号'}
              </span>
            </div>
            <p className="text-sm text-[#94A3B8] mt-1 line-clamp-1">
              {account.signature}
            </p>
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-[#64748B] mt-1.5">
              <span>{account.verifiedLabel}</span>
              <span aria-hidden="true">·</span>
              <span>{account.region}</span>
              <span aria-hidden="true">·</span>
              <span className="font-mono tabular-nums">
                最近同步 {formatIsoDateTime(account.lastSyncedAt)}
              </span>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-3 shrink-0">
          <button
            type="button"
            onClick={onOpenConnectModal}
            className="px-4 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer"
          >
            账号连接与凭证
          </button>
          <button
            type="button"
            onClick={onSyncAccount}
            disabled={syncing || !account.connected}
            className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${syncing ? 'animate-spin' : ''}`} />
            {syncing ? '同步中...' : '同步最新数据'}
          </button>
        </div>
      </section>

      {/* 4-Column KPI Strip */}
      <section className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 border border-white/[0.08] rounded-xl bg-[#131720] divide-y sm:divide-y-0 sm:divide-x divide-white/[0.08]">
        <div className="p-5">
          <div className="text-xs text-[#94A3B8]">总粉丝数</div>
          <div className="mt-2 flex items-baseline gap-2.5">
            <span className="font-mono tabular-nums text-2xl font-semibold text-white">
              {formatCompactCount(account.followers)}
            </span>
            <span
              className={`font-mono tabular-nums text-xs ${
                account.followersDelta7d < 0 ? 'text-[#F59E0B]' : 'text-[#22C55E]'
              }`}
            >
              {account.followersDelta7d >= 0 ? '+' : ''}
              {formatExactNumber(account.followersDelta7d)} 近7日
            </span>
          </div>
          <div className="mt-1.5 font-mono tabular-nums text-xs text-[#64748B]">
            精确人数 {formatExactNumber(account.followers)}
          </div>
        </div>

        <div className="p-5">
          <div className="text-xs text-[#94A3B8]">近 7 日作品播放</div>
          <div className="mt-2 flex items-baseline gap-2.5">
            <span className="font-mono tabular-nums text-2xl font-semibold text-white">
              {formatCompactCount(account.totalViews7d)}
            </span>
            <span className="text-xs text-[#25F4EE]">稳定增长</span>
          </div>
          <div className="mt-1.5 font-mono tabular-nums text-xs text-[#64748B]">
            在架作品共 {account.videoCount} 条
          </div>
        </div>

        <div className="p-5">
          <div className="text-xs text-[#94A3B8]">账号累计获赞</div>
          <div className="mt-2 flex items-baseline gap-2.5">
            <span className="font-mono tabular-nums text-2xl font-semibold text-white">
              {formatCompactCount(account.totalLikes)}
            </span>
          </div>
          <div className="mt-1.5 font-mono tabular-nums text-xs text-[#64748B]">
            精确获赞 {formatExactNumber(account.totalLikes)}
          </div>
        </div>

        <div className="p-5">
          <div className="text-xs text-[#94A3B8]">综合互动率</div>
          <div className="mt-2 flex items-baseline gap-2.5">
            <span className="font-mono tabular-nums text-2xl font-semibold text-white">
              {account.engagementRate.toFixed(2)}%
            </span>
          </div>
          <div className="mt-1.5 text-xs text-[#64748B]">
            点赞、评论、收藏与转发综合占比
          </div>
        </div>
      </section>

      {/* 14-Day Trend Panel */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl p-5">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-4">
          <div>
            <h3 className="text-sm font-semibold text-white">流量与涨粉趋势</h3>
            <p className="text-xs text-[#64748B] mt-0.5">
              按日追踪播放量、粉丝净增与互动走势
            </p>
          </div>
          <div className="flex items-center gap-1 p-1 bg-[#0B0D11] border border-white/[0.08] rounded-lg self-start">
            {(Object.keys(METRIC_META) as TrendMetricKey[]).map((key) => (
              <button
                key={key}
                type="button"
                onClick={() => setTrendMetric(key)}
                className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                  trendMetric === key
                    ? 'bg-[#1A202C] text-white'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                {METRIC_META[key].label}
              </button>
            ))}
          </div>
        </div>

        <TrendChart data={account.dailyTrend} metric={trendMetric} />
      </section>

      {/* Published Videos Table */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl overflow-hidden">
        <div className="p-5 border-b border-white/[0.08] flex flex-col md:flex-row md:items-center justify-between gap-4">
          <div>
            <h3 className="text-sm font-semibold text-white">
              已发布作品数据明细
            </h3>
            <p className="text-xs text-[#64748B] mt-0.5">
              点击任意视频行可展开完整指标、双比例封面与该视频评论列表
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-[#64748B] absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索视频标题或话题..."
                className="pl-8 pr-3 py-1.5 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#64748B] focus:outline-none focus:border-[#25F4EE]/60 w-56"
              />
            </div>

            <select
              value={sortKey}
              onChange={(e) => setSortKey(e.target.value as SortKey)}
              aria-label="作品排序方式"
              className="px-3 py-1.5 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-[#E2E8F0] focus:outline-none focus:border-[#25F4EE]/60 cursor-pointer"
            >
              <option value="publishedAt">按发布时间</option>
              <option value="views">按播放量降序</option>
              <option value="likes">按点赞量降序</option>
              <option value="completionRate">按完播率降序</option>
            </select>
          </div>
        </div>

        {filteredVideos.length === 0 ? (
          <div className="py-14 px-6 text-center">
            <p className="text-sm text-[#94A3B8]">未找到匹配的已发布作品</p>
            <button
              type="button"
              onClick={onJumpToComposer}
              className="mt-4 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors cursor-pointer"
            >
              前往创作室上传新视频
            </button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-white/[0.08] text-xs text-[#64748B] bg-[#0F131B]">
                  <th className="py-3 pl-5 pr-4 font-medium">作品内容</th>
                  <th className="py-3 px-4 font-medium text-right whitespace-nowrap">播放量</th>
                  <th className="py-3 px-4 font-medium text-right whitespace-nowrap">点赞</th>
                  <th className="py-3 px-4 font-medium text-right whitespace-nowrap">评论</th>
                  <th className="py-3 px-4 font-medium text-right whitespace-nowrap">收藏 / 转发</th>
                  <th className="py-3 px-4 font-medium text-right whitespace-nowrap">完播率</th>
                  <th className="py-3 pl-2 pr-5 font-medium text-right whitespace-nowrap">详情</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/[0.06] text-sm">
                {filteredVideos.map((video) => (
                  <tr
                    key={video.id}
                    onClick={() => setSelectedVideo(video)}
                    className="hover:bg-white/[0.03] transition-colors cursor-pointer group"
                  >
                    <td className="py-3.5 pl-5 pr-4 max-w-md">
                      <div className="flex items-center gap-3.5">
                        <MediaImage
                          src={video.coverVertical}
                          alt={video.title}
                          className="w-11 h-14 rounded-md object-cover border border-white/10 shrink-0"
                        />
                        <div className="min-w-0">
                          <div className="text-sm font-medium text-[#F1F5F9] group-hover:text-white truncate">
                            {video.title}
                          </div>
                          <div className="mt-1 text-xs text-[#64748B] flex items-center gap-2 flex-wrap">
                            <span className="font-mono tabular-nums">{video.publishedAt}</span>
                            <span aria-hidden="true">·</span>
                            <span>{video.category}</span>
                            <span aria-hidden="true">·</span>
                            <span className="font-mono tabular-nums">
                              {formatDuration(video.durationSec)}
                            </span>
                          </div>
                        </div>
                      </div>
                    </td>
                    <td className="py-3.5 px-4 text-right font-mono tabular-nums text-[#F1F5F9] whitespace-nowrap">
                      {formatCompactCount(video.views)}
                    </td>
                    <td className="py-3.5 px-4 text-right font-mono tabular-nums text-[#CBD5E1] whitespace-nowrap">
                      {formatCompactCount(video.likes)}
                    </td>
                    <td className="py-3.5 px-4 text-right font-mono tabular-nums text-[#CBD5E1] whitespace-nowrap">
                      {formatExactNumber(video.commentsCount)}
                    </td>
                    <td className="py-3.5 px-4 text-right font-mono tabular-nums text-xs text-[#94A3B8] whitespace-nowrap">
                      {formatCompactCount(video.favorites)} / {formatCompactCount(video.shares)}
                    </td>
                    <td className="py-3.5 px-4 text-right font-mono tabular-nums whitespace-nowrap">
                      <span
                        className={
                          video.completionRate >= 50
                            ? 'text-[#25F4EE]'
                            : 'text-[#CBD5E1]'
                        }
                      >
                        {video.completionRate.toFixed(1)}%
                      </span>
                    </td>
                    <td className="py-3.5 pl-2 pr-5 text-right">
                      <ChevronRight className="w-4 h-4 text-[#64748B] group-hover:text-white inline-block" />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Video Detail & Comments Slide-over Drawer */}
      {selectedVideo && (
        <div
          className="fixed inset-0 z-50 bg-black/65 flex justify-end"
          onClick={() => setSelectedVideo(null)}
        >
          <div
            className="w-full max-w-xl bg-[#131720] border-l border-white/10 h-full overflow-y-auto p-6 space-y-6"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-4 border-b border-white/[0.08] pb-4">
              <div>
                <div className="text-xs text-[#64748B] font-mono tabular-nums">
                  {selectedVideo.publishedAt} · {selectedVideo.category} ·{' '}
                  {formatDuration(selectedVideo.durationSec)}
                </div>
                <h3 className="text-base font-semibold text-white mt-1 leading-snug">
                  {selectedVideo.title}
                </h3>
              </div>
              <button
                type="button"
                onClick={() => setSelectedVideo(null)}
                aria-label="关闭视频详情"
                className="p-2 text-[#94A3B8] hover:text-white hover:bg-white/5 rounded-lg transition-colors cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {/* Dual Cover Comparison */}
            <div className="grid grid-cols-12 gap-4 items-stretch">
              <div className="col-span-5">
                <div className="text-xs text-[#94A3B8] mb-2">竖版封面 (3:4)</div>
                <MediaImage
                  src={selectedVideo.coverVertical}
                  alt={`${selectedVideo.title} 竖版封面`}
                  className="w-full aspect-[3/4] rounded-lg object-cover border border-white/10"
                />
              </div>
              <div className="col-span-7 flex flex-col justify-between gap-4">
                <div>
                  <div className="text-xs text-[#94A3B8] mb-2">横版封面 (16:9)</div>
                  <MediaImage
                    src={selectedVideo.coverHorizontal}
                    alt={`${selectedVideo.title} 横版封面`}
                    className="w-full aspect-video rounded-lg object-cover border border-white/10"
                  />
                </div>
                <div className="text-xs text-[#94A3B8] leading-relaxed">
                  {selectedVideo.description}
                  <div className="mt-2 text-[#25F4EE] font-mono">
                    {selectedVideo.tags.map((t) => `#${t}`).join('  ')}
                  </div>
                </div>
              </div>
            </div>

            {/* Deep Engagement Metrics */}
            <div className="grid grid-cols-3 border border-white/[0.08] rounded-lg divide-x divide-y divide-white/[0.08] bg-[#0B0D11]">
              {[
                { label: '播放量', val: formatExactNumber(selectedVideo.views) },
                { label: '点赞量', val: formatExactNumber(selectedVideo.likes) },
                { label: '评论数', val: formatExactNumber(selectedVideo.commentsCount) },
                { label: '收藏数', val: formatExactNumber(selectedVideo.favorites) },
                { label: '转发数', val: formatExactNumber(selectedVideo.shares) },
                {
                  label: '完播率 / 均播',
                  val: `${selectedVideo.completionRate.toFixed(1)}% · ${selectedVideo.avgWatchSec.toFixed(0)}s`,
                },
              ].map((m) => (
                <div key={m.label} className="p-3.5">
                  <div className="text-[11px] text-[#64748B]">{m.label}</div>
                  <div className="mt-1 font-mono tabular-nums text-sm font-semibold text-white">
                    {m.val}
                  </div>
                </div>
              ))}
            </div>

            {/* Video Comments Preview */}
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2 text-sm font-semibold text-white">
                  <MessageSquare className="w-4 h-4 text-[#94A3B8]" />
                  <span>关联评论 ({selectedVideoComments.length})</span>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    const id = selectedVideo.id;
                    setSelectedVideo(null);
                    onJumpToComments(id);
                  }}
                  className="inline-flex items-center gap-1 text-xs text-[#25F4EE] hover:underline cursor-pointer"
                >
                  前往评论工作台批量回复
                  <ArrowUpRight className="w-3.5 h-3.5" />
                </button>
              </div>

              {selectedVideoComments.length === 0 ? (
                <div className="text-xs text-[#64748B] py-6 text-center border border-white/[0.06] rounded-lg">
                  该作品暂无拉取到的评论数据
                </div>
              ) : (
                <div className="divide-y divide-white/[0.06] border border-white/[0.08] rounded-lg bg-[#0B0D11]">
                  {selectedVideoComments.map((c) => (
                    <div key={c.id} className="p-3.5 space-y-1.5">
                      <div className="flex items-center justify-between text-xs text-[#64748B]">
                        <span className="text-[#CBD5E1] font-medium">
                          {c.authorName}{' '}
                          <span className="text-[#64748B] font-normal">
                            · {c.authorLocation}
                          </span>
                        </span>
                        <span className="font-mono tabular-nums">
                          {c.createdAt} · 赞 {c.likes}
                        </span>
                      </div>
                      <p className="text-xs text-[#E2E8F0] leading-relaxed">
                        {c.content}
                      </p>
                      {c.sentReply && (
                        <div className="text-xs text-[#94A3B8] pt-1 border-t border-white/[0.06]">
                          UP主已回复：{c.sentReply}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
