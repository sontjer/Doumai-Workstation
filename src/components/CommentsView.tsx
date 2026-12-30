import { useEffect, useMemo, useState } from 'react';
import {
  Check,
  Loader2,
  Save,
  Search,
  Send,
  SlidersHorizontal,
  Sparkles,
} from 'lucide-react';
import type {
  AIConfig,
  CommentSentiment,
  PublishedVideo,
  VideoComment,
} from '../types/studio';
import { studioApi } from '../services/api';

interface CommentsViewProps {
  aiConfig: AIConfig;
  comments: VideoComment[];
  videos: PublishedVideo[];
  initialVideoFilter: string;
  onCommentsChanged: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
  onOpenAiConfig: () => void;
}

type FilterMode = 'all' | 'pending' | CommentSentiment;
type ReplyTone = 'friendly' | 'witty' | 'helpful';

const SENTIMENT_META: Record<
  CommentSentiment,
  { label: string; colorClass: string }
> = {
  positive: { label: '正向好评', colorClass: 'text-[#22C55E]' },
  question: { label: '提问咨询', colorClass: 'text-[#25F4EE]' },
  negative: { label: '负面吐槽', colorClass: 'text-[#EF4444]' },
  neutral: { label: '普通讨论', colorClass: 'text-[#94A3B8]' },
};

const TONE_OPTIONS: Array<{ value: ReplyTone; label: string }> = [
  { value: 'friendly', label: '真诚亲切' },
  { value: 'helpful', label: '专业答疑' },
  { value: 'witty', label: '轻松有梗' },
];

export function CommentsView({
  aiConfig,
  comments,
  videos,
  initialVideoFilter,
  onCommentsChanged,
  onNotify,
  onOpenAiConfig,
}: CommentsViewProps) {
  const [filterMode, setFilterMode] = useState<FilterMode>('all');
  const [videoFilter, setVideoFilter] = useState<string>(initialVideoFilter || 'all');
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedId, setSelectedId] = useState<string>(() => comments[0]?.id ?? '');
  const [replyText, setReplyText] = useState('');
  const [tone, setTone] = useState<ReplyTone>('friendly');
  const [aiCandidates, setAiCandidates] = useState<string[]>([]);
  const [aiLoading, setAiLoading] = useState(false);
  const [savingDraft, setSavingDraft] = useState(false);
  const [sendingReply, setSendingReply] = useState(false);
  const busy = savingDraft || sendingReply;

  useEffect(() => {
    if (initialVideoFilter) {
      setVideoFilter(initialVideoFilter);
    }
  }, [initialVideoFilter]);

  const filteredComments = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return comments.filter((c) => {
      if (videoFilter !== 'all' && c.videoId !== videoFilter) return false;
      if (filterMode === 'pending' && c.replyStatus === 'replied') return false;
      if (
        filterMode !== 'all' &&
        filterMode !== 'pending' &&
        c.sentiment !== filterMode
      ) {
        return false;
      }
      if (
        q &&
        !c.content.toLowerCase().includes(q) &&
        !c.authorName.toLowerCase().includes(q) &&
        !c.videoTitle.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [comments, videoFilter, filterMode, searchQuery]);

  const activeComment =
    filteredComments.find((c) => c.id === selectedId) ?? filteredComments[0] ?? null;

  useEffect(() => {
    if (activeComment) {
      setSelectedId(activeComment.id);
      setReplyText(activeComment.draftReply || activeComment.sentReply || '');
      setAiCandidates([]);
    }
  }, [activeComment?.id]);

  const counts = useMemo(() => {
    return {
      all: comments.length,
      pending: comments.filter((c) => c.replyStatus !== 'replied').length,
      positive: comments.filter((c) => c.sentiment === 'positive').length,
      question: comments.filter((c) => c.sentiment === 'question').length,
      negative: comments.filter((c) => c.sentiment === 'negative').length,
    };
  }, [comments]);

  const handleGenerateReplyDrafts = async () => {
    if (!activeComment) return;
    setAiLoading(true);
    try {
      const res = await studioApi.generateReplyDrafts({
        videoTitle: activeComment.videoTitle,
        commentContent: activeComment.content,
        sentiment: activeComment.sentiment,
        tone,
      });
      setAiCandidates(res.drafts);
      if (res.drafts[0] && !replyText.trim()) {
        setReplyText(res.drafts[0]);
      }
      onNotify('AI 已生成 3 条快捷回复候选，点击即可填入。', 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'AI 回复生成失败', 'error');
    } finally {
      setAiLoading(false);
    }
  };

  const handleSaveDraft = async () => {
    if (!activeComment) return;
    if (!replyText.trim()) {
      onNotify('请先输入或生成回复草稿内容。', 'error');
      return;
    }
    setSavingDraft(true);
    try {
      await studioApi.updateComment(activeComment.id, {
        draftReply: replyText.trim(),
        replyStatus: 'drafted',
      });
      await onCommentsChanged();
      onNotify('已存入本地回复草稿。', 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存草稿失败', 'error');
    } finally {
      setSavingDraft(false);
    }
  };

  const handleMarkReplied = async () => {
    if (!activeComment) return;
    if (!replyText.trim()) {
      onNotify('请输入回复内容后再发送。', 'error');
      return;
    }
    setSendingReply(true);
    try {
      await studioApi.updateComment(activeComment.id, {
        sentReply: replyText.trim(),
        draftReply: '',
        replyStatus: 'replied',
      });
      await onCommentsChanged();
      onNotify('回复已成功发送至抖音评论区。', 'success');
    } catch (err) {
      await onCommentsChanged().catch(() => {});
      onNotify(err instanceof Error ? err.message : '提交回复至抖音失败', 'error');
    } finally {
      setSendingReply(false);
    }
  };

  return (
    <div className="space-y-5">
      {/* Top Filter Controls */}
      <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div className="flex flex-wrap items-center gap-1 p-1 bg-[#131720] border border-white/[0.08] rounded-lg self-start">
          {(
            [
              ['all', `全部 (${counts.all})`],
              ['pending', `待回复 (${counts.pending})`],
              ['question', `提问咨询 (${counts.question})`],
              ['positive', `正向好评 (${counts.positive})`],
              ['negative', `负面吐槽 (${counts.negative})`],
            ] as Array<[FilterMode, string]>
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setFilterMode(key)}
              className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                filterMode === key
                  ? 'bg-[#1A202C] text-white'
                  : 'text-[#94A3B8] hover:text-white'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <select
            value={videoFilter}
            onChange={(e) => setVideoFilter(e.target.value)}
            aria-label="按所属视频筛选评论"
            className="px-3 py-1.5 text-xs bg-[#131720] border border-white/10 rounded-lg text-[#E2E8F0] focus:outline-none focus:border-[#25F4EE]/60 max-w-[220px] truncate cursor-pointer"
          >
            <option value="all">全部已发布作品</option>
            {videos.map((v) => (
              <option key={v.id} value={v.id}>
                {v.title}
              </option>
            ))}
          </select>

          <div className="relative">
            <Search className="w-3.5 h-3.5 text-[#64748B] absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索评论关键词或粉丝..."
              className="pl-8 pr-3 py-1.5 text-xs bg-[#131720] border border-white/10 rounded-lg text-white placeholder-[#64748B] focus:outline-none focus:border-[#25F4EE]/60 w-52"
            />
          </div>
        </div>
      </div>

      {/* Master-Detail Split */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6 items-start">
        {/* Comment Stream List */}
        <section className="xl:col-span-7 bg-[#131720] border border-white/[0.08] rounded-xl overflow-hidden">
          {filteredComments.length === 0 ? (
            <div className="py-16 px-6 text-center text-sm text-[#94A3B8]">
              当前筛选条件下暂无匹配评论
            </div>
          ) : (
            <div className="divide-y divide-white/[0.06] max-h-[620px] overflow-y-auto">
              {filteredComments.map((c) => {
                const isSelected = activeComment?.id === c.id;
                const sMeta = SENTIMENT_META[c.sentiment];
                return (
                  <div
                    key={c.id}
                    onClick={() => setSelectedId(c.id)}
                    className={`p-4 cursor-pointer transition-colors space-y-2 ${
                      isSelected ? 'bg-[#1A202C]' : 'hover:bg-white/[0.02]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="font-medium text-white truncate">
                          {c.authorName}
                        </span>
                        {c.authorLocation && (
                          <span className="text-[#64748B]">· {c.authorLocation}</span>
                        )}
                        <span className="text-[#475569]">·</span>
                        <span className={`font-medium ${sMeta.colorClass}`}>
                          {sMeta.label}
                        </span>
                      </div>
                      <span className="font-mono tabular-nums text-[#64748B] shrink-0">
                        赞 {c.likes} · {c.createdAt}
                      </span>
                    </div>

                    <p className="text-sm text-[#E2E8F0] leading-relaxed">
                      {c.content}
                    </p>

                    <div className="flex items-center justify-between gap-3 text-xs text-[#64748B]">
                      <span className="truncate">来自：{c.videoTitle}</span>
                      <span
                        className={`shrink-0 ${
                          c.replyStatus === 'replied'
                            ? 'text-[#22C55E]'
                            : c.replyStatus === 'drafted'
                            ? 'text-[#F59E0B]'
                            : 'text-[#94A3B8]'
                        }`}
                      >
                        {c.replyStatus === 'replied'
                          ? '已回复'
                          : c.replyStatus === 'drafted'
                          ? '已有回复草稿'
                          : '待回复'}
                      </span>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {/* Quick Reply & AI Draft Composer */}
        <aside className="xl:col-span-5 bg-[#131720] border border-white/[0.08] rounded-xl p-5 space-y-4">
          {!activeComment ? (
            <div className="py-16 text-center text-xs text-[#64748B]">
              请在左侧选择一条粉丝评论进行回复编排
            </div>
          ) : (
            <>
              <div className="border-b border-white/[0.08] pb-4 space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium text-white">
                    回复 {activeComment.authorName}
                  </span>
                  <span
                    className={`font-medium ${
                      SENTIMENT_META[activeComment.sentiment].colorClass
                    }`}
                  >
                    {SENTIMENT_META[activeComment.sentiment].label}
                  </span>
                </div>
                <p className="text-xs text-[#94A3B8] leading-relaxed">
                  “{activeComment.content}”
                </p>
                <div className="text-[11px] text-[#64748B] truncate">
                  所属作品：{activeComment.videoTitle}
                </div>
              </div>

              {/* AI Reply Assistant Bar */}
              <div className="space-y-2.5">
                <div className="flex items-center justify-between text-[11px] text-[#64748B]">
                  <span className="font-mono truncate">
                    当前模型：
                    {aiConfig.provider === 'openai-responses'
                      ? `${aiConfig.model} · OpenAI ${aiConfig.protocol === 'chat-completions' ? 'Chat' : 'Responses'}`
                      : 'gemini-helium (内置)'}
                  </span>
                  <button
                    type="button"
                    onClick={onOpenAiConfig}
                    className="inline-flex items-center gap-1 text-[#94A3B8] hover:text-white transition-colors whitespace-nowrap shrink-0 cursor-pointer"
                  >
                    <SlidersHorizontal className="w-3 h-3" />
                    配置 AI
                  </button>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1 p-0.5 bg-[#0B0D11] border border-white/[0.08] rounded-md">
                    {TONE_OPTIONS.map((opt) => (
                      <button
                        key={opt.value}
                        type="button"
                        onClick={() => setTone(opt.value)}
                        className={`px-2.5 py-1 text-[11px] rounded transition-colors cursor-pointer whitespace-nowrap ${
                          tone === opt.value
                            ? 'bg-[#1A202C] text-white font-medium'
                            : 'text-[#94A3B8] hover:text-white'
                        }`}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>

                  <button
                    type="button"
                    onClick={handleGenerateReplyDrafts}
                    disabled={aiLoading}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-[#0B0D11] bg-[#25F4EE] hover:bg-[#1CE0DA] disabled:opacity-50 rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer"
                  >
                    {aiLoading ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Sparkles className="w-3.5 h-3.5" />
                    )}
                    {aiLoading ? '起草中...' : 'AI 拟定回复'}
                  </button>
                </div>

                {aiCandidates.length > 0 && (
                  <div className="space-y-2">
                    <div className="text-[11px] text-[#64748B]">
                      点击下方任意候选可直接填入编辑框：
                    </div>
                    {aiCandidates.map((cand, i) => (
                      <button
                        key={i}
                        type="button"
                        onClick={() => setReplyText(cand)}
                        className="w-full text-left p-2.5 text-xs text-[#CBD5E1] hover:text-white bg-[#0B0D11] hover:bg-[#1A202C] border border-white/[0.08] rounded-lg transition-colors leading-relaxed cursor-pointer"
                      >
                        {cand}
                      </button>
                    ))}
                  </div>
                )}
              </div>

              {/* Reply Input */}
              <div className="space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <label className="text-[#94A3B8]">回复正文</label>
                  <span className="font-mono tabular-nums text-[11px] text-[#64748B]">
                    {replyText.length} / 300
                  </span>
                </div>
                <textarea
                  rows={4}
                  maxLength={300}
                  disabled={sendingReply}
                  value={replyText}
                  onChange={(e) => setReplyText(e.target.value)}
                  placeholder="编写回复内容，或点击上方 AI 拟定快捷草稿..."
                  className="w-full px-3.5 py-2.5 text-sm bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60 disabled:opacity-60 resize-none leading-relaxed"
                />
              </div>

              {activeComment.sentReply && (
                <div className="p-3 bg-[#0B0D11] border border-white/[0.06] rounded-lg text-xs text-[#94A3B8]">
                  <div className="flex items-center gap-1.5 text-[#22C55E] font-medium mb-1">
                    <Check className="w-3.5 h-3.5" />
                    <span>已回复记录（{activeComment.repliedAt}）</span>
                  </div>
                  <p className="text-[#CBD5E1]">{activeComment.sentReply}</p>
                </div>
              )}

              <div className="flex items-center justify-end gap-2.5 pt-2">
                <button
                  type="button"
                  onClick={handleSaveDraft}
                  disabled={busy}
                  className="inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] disabled:opacity-50 border border-white/10 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
                >
                  {savingDraft ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Save className="w-3.5 h-3.5" />
                  )}
                  {savingDraft ? '保存中...' : '存为回复草稿'}
                </button>
                <button
                  type="button"
                  onClick={handleMarkReplied}
                  disabled={busy}
                  className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
                >
                  {sendingReply ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Send className="w-3.5 h-3.5" />
                  )}
                  {sendingReply ? '正在提交至抖音...' : '发送回复至抖音'}
                </button>
              </div>
            </>
          )}
        </aside>
      </div>
    </div>
  );
}
