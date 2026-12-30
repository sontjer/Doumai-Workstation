import { useEffect, useRef, useState } from 'react';
import {
  Camera,
  Check,
  Clock,
  FileVideo,
  FolderUp,
  ImagePlus,
  Loader2,
  Plus,
  Send,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import type { AIConfig, CopyStyle, PublishTask, VideoVisibility } from '../types/studio';
import { studioApi } from '../services/api';
import { formatDuration, formatFileSize, toDatetimeLocalValue } from '../utils/format';
import { MediaImage } from './MediaImage';

interface StagedVideoItem {
  id: string;
  existingTaskId?: string;
  videoFilename: string;
  videoSizeBytes: number;
  durationSec: number;
  resolution: string;
  previewUrl?: string;
  title: string;
  description: string;
  tags: string[];
  hookTip: string;
  coverVertical: string;
  coverHorizontal: string;
  copyStyle: CopyStyle;
  extraContext: string;
  visibility: VideoVisibility;
  originalDeclared: boolean;
  allowDownload: boolean;
  location: string;
  scheduledAt: string;
  aiGenerated: boolean;
}

interface UploadStudioViewProps {
  aiConfig: AIConfig;
  editingTask: PublishTask | null;
  onClearEditingTask: () => void;
  onTasksChanged: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
  onJumpToQueue: () => void;
  onOpenAiConfig: () => void;
}

const STYLE_OPTIONS: Array<{ value: CopyStyle; label: string }> = [
  { value: 'tutorial', label: '干货教程' },
  { value: 'vlog', label: '日常 Vlog' },
  { value: 'story', label: '悬念反转' },
  { value: 'review', label: '好物测评' },
];

const SAMPLE_FILENAMES = [
  '20261230_租房党300元暗调书桌改造_无打孔布光教程.mp4',
  '深夜外滩35mm扫街直出_索尼A7M4夜景参数分享.mov',
  '手冲咖啡萃取过苦怎么救_水温与研磨度实测对比.mp4',
];

function createEmptyItem(overrides: Partial<StagedVideoItem> = {}): StagedVideoItem {
  return {
    id: `stage_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
    videoFilename: '',
    videoSizeBytes: 0,
    durationSec: 0,
    resolution: '未读取',
    title: '',
    description: '',
    tags: [],
    hookTip: '',
    coverVertical: '',
    coverHorizontal: '',
    copyStyle: 'tutorial',
    extraContext: '',
    visibility: 'public',
    originalDeclared: true,
    allowDownload: true,
    location: '',
    scheduledAt: '',
    aiGenerated: false,
    ...overrides,
  };
}

function readVideoMetadata(file: File): Promise<{
  durationSec: number;
  resolution: string;
  previewUrl: string;
}> {
  return new Promise((resolve) => {
    const previewUrl = URL.createObjectURL(file);
    const video = document.createElement('video');
    video.preload = 'metadata';
    video.muted = true;
    video.src = previewUrl;
    const finish = () => {
      resolve({
        durationSec: Number.isFinite(video.duration) ? Math.round(video.duration) : 0,
        resolution:
          video.videoWidth && video.videoHeight
            ? `${video.videoWidth}x${video.videoHeight}`
            : '未知分辨率',
        previewUrl,
      });
    };
    video.onloadedmetadata = finish;
    video.onerror = () =>
      resolve({ durationSec: 0, resolution: '未知分辨率', previewUrl });
  });
}

function fileToImageDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ''));
    reader.onerror = () => reject(new Error('读取图片文件失败'));
    reader.readAsDataURL(file);
  });
}

function captureFrameFromVideo(
  videoEl: HTMLVideoElement,
  ratio: '3:4' | '16:9'
): string | null {
  if (!videoEl.videoWidth || !videoEl.videoHeight) return null;
  const targetW = ratio === '3:4' ? 720 : 1280;
  const targetH = ratio === '3:4' ? 960 : 720;
  const targetRatio = targetW / targetH;
  const srcW = videoEl.videoWidth;
  const srcH = videoEl.videoHeight;
  const srcRatio = srcW / srcH;

  let sx = 0;
  let sy = 0;
  let sw = srcW;
  let sh = srcH;

  if (srcRatio > targetRatio) {
    sw = srcH * targetRatio;
    sx = (srcW - sw) / 2;
  } else {
    sh = srcW / targetRatio;
    sy = (srcH - sh) / 2;
  }

  const canvas = document.createElement('canvas');
  canvas.width = targetW;
  canvas.height = targetH;
  const ctx = canvas.getContext('2d');
  if (!ctx) return null;
  ctx.drawImage(videoEl, sx, sy, sw, sh, 0, 0, targetW, targetH);
  return canvas.toDataURL('image/jpeg', 0.86);
}

export function UploadStudioView({
  aiConfig,
  editingTask,
  onClearEditingTask,
  onTasksChanged,
  onNotify,
  onJumpToQueue,
  onOpenAiConfig,
}: UploadStudioViewProps) {
  const [items, setItems] = useState<StagedVideoItem[]>([
    createEmptyItem({
      videoFilename: SAMPLE_FILENAMES[0],
      videoSizeBytes: 162_400_000,
      durationSec: 126,
      resolution: '1080x1920',
    }),
  ]);
  const [activeId, setActiveId] = useState<string>(() => items[0].id);
  const [tagInput, setTagInput] = useState('');
  const [aiLoadingId, setAiLoadingId] = useState<string | null>(null);
  const [batchAiLoading, setBatchAiLoading] = useState(false);
  const [savingAction, setSavingAction] = useState<'draft' | 'schedule' | 'publish' | 'batch' | null>(null);
  const [dragOver, setDragOver] = useState(false);

  const videoPlayerRef = useRef<HTMLVideoElement | null>(null);
  const videoInputRef = useRef<HTMLInputElement | null>(null);
  const verticalCoverInputRef = useRef<HTMLInputElement | null>(null);
  const horizontalCoverInputRef = useRef<HTMLInputElement | null>(null);

  // Sync incoming editingTask from QueueView
  useEffect(() => {
    if (!editingTask) return;
    const mapped = createEmptyItem({
      id: `edit_${editingTask.id}`,
      existingTaskId: editingTask.id,
      videoFilename: editingTask.videoFilename,
      videoSizeBytes: editingTask.videoSizeBytes,
      durationSec: editingTask.durationSec,
      resolution: editingTask.resolution,
      title: editingTask.title,
      description: editingTask.description,
      tags: editingTask.tags,
      coverVertical: editingTask.coverVertical,
      coverHorizontal: editingTask.coverHorizontal,
      copyStyle: editingTask.copyStyle,
      visibility: editingTask.visibility,
      originalDeclared: editingTask.originalDeclared,
      allowDownload: editingTask.allowDownload,
      location: editingTask.location,
      scheduledAt: toDatetimeLocalValue(editingTask.scheduledAt),
      aiGenerated: editingTask.aiGenerated,
    });
    setItems((prev) => {
      const exists = prev.some((it) => it.existingTaskId === editingTask.id);
      if (exists) {
        return prev.map((it) => (it.existingTaskId === editingTask.id ? mapped : it));
      }
      return [mapped, ...prev];
    });
    setActiveId(mapped.id);
    onClearEditingTask();
  }, [editingTask, onClearEditingTask]);

  const activeItem = items.find((it) => it.id === activeId) ?? items[0];

  const updateActiveItem = (patch: Partial<StagedVideoItem>) => {
    if (!activeItem) return;
    setItems((prev) =>
      prev.map((it) => (it.id === activeItem.id ? { ...it, ...patch } : it))
    );
  };

  const handleVideoFilesSelected = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    const files = Array.from(fileList).filter(
      (f) => f.type.startsWith('video/') || /\.(mp4|mov|mkv|webm|avi)$/i.test(f.name)
    );
    if (files.length === 0) {
      onNotify('请选择有效的视频文件（支持 MP4 / MOV / WebM / MKV）。', 'error');
      return;
    }

    const newItems: StagedVideoItem[] = [];
    for (const file of files) {
      const meta = await readVideoMetadata(file);
      newItems.push(
        createEmptyItem({
          videoFilename: file.name,
          videoSizeBytes: file.size,
          durationSec: meta.durationSec,
          resolution: meta.resolution,
          previewUrl: meta.previewUrl,
        })
      );
    }

    setItems((prev) => {
      const isInitialPlaceholder =
        prev.length === 1 &&
        !prev[0].title &&
        !prev[0].previewUrl &&
        SAMPLE_FILENAMES.includes(prev[0].videoFilename);
      const base = isInitialPlaceholder ? [] : prev;
      return [...newItems, ...base];
    });
    setActiveId(newItems[0].id);
    onNotify(`已导入 ${newItems.length} 条本地视频素材，可一键 AI 生成文案。`, 'success');
  };

  const handleAddSampleBatch = () => {
    const samples = SAMPLE_FILENAMES.map((name, idx) =>
      createEmptyItem({
        videoFilename: name,
        videoSizeBytes: (128 + idx * 42) * 1024 * 1024,
        durationSec: 75 + idx * 35,
        resolution: idx === 1 ? '1920x1080' : '1080x1920',
        copyStyle: idx === 0 ? 'tutorial' : idx === 1 ? 'vlog' : 'review',
      })
    );
    setItems(samples);
    setActiveId(samples[0].id);
    onNotify('已载入 3 条示范视频文件名，点击“批量 AI 生文”即可体验自动起标题与打标签。', 'info');
  };

  const handleGenerateSingleCopy = async () => {
    if (!activeItem) return;
    if (!activeItem.videoFilename.trim()) {
      onNotify('请先选择视频文件或填写视频文件名。', 'error');
      return;
    }
    setAiLoadingId(activeItem.id);
    try {
      const res = await studioApi.generateCopy({
        filename: activeItem.videoFilename,
        style: activeItem.copyStyle,
        extraContext: activeItem.extraContext,
        durationSec: activeItem.durationSec,
      });
      updateActiveItem({
        title: res.title,
        description: res.description,
        tags: res.tags,
        hookTip: res.hookTip,
        aiGenerated: true,
      });
      onNotify('AI 已根据视频文件名生成标题、简介与话题标签。', 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'AI 生成失败', 'error');
    } finally {
      setAiLoadingId(null);
    }
  };

  const handleBatchGenerateCopy = async () => {
    const valid = items.filter((it) => it.videoFilename.trim());
    if (valid.length === 0) {
      onNotify('待编排列表中没有可用的视频文件名。', 'error');
      return;
    }
    setBatchAiLoading(true);
    try {
      const res = await studioApi.batchGenerateCopy(
        valid.map((it) => ({
          id: it.id,
          filename: it.videoFilename,
          style: it.copyStyle,
        }))
      );
      const map = new Map(res.results.map((r) => [r.id, r]));
      setItems((prev) =>
        prev.map((it) => {
          const gen = map.get(it.id);
          if (!gen) return it;
          return {
            ...it,
            title: gen.title,
            description: gen.description,
            tags: gen.tags,
            hookTip: gen.hookTip,
            aiGenerated: true,
          };
        })
      );
      onNotify(`批量完成：已为 ${res.results.length} 条视频生成差异化标题、简介与标签。`, 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '批量 AI 生成失败', 'error');
    } finally {
      setBatchAiLoading(false);
    }
  };

  const handleCoverUpload = async (
    file: File | undefined,
    slot: 'vertical' | 'horizontal'
  ) => {
    if (!file) return;
    if (!/^image\/(jpeg|jpg|png|webp)$/i.test(file.type)) {
      onNotify('仅支持上传 JPG、PNG 或 WebP 格式的封面图片。', 'error');
      return;
    }
    try {
      const dataUrl = await fileToImageDataUrl(file);
      if (slot === 'vertical') {
        updateActiveItem({ coverVertical: dataUrl });
      } else {
        updateActiveItem({ coverHorizontal: dataUrl });
      }
      onNotify(`已上传${slot === 'vertical' ? '竖版 (3:4)' : '横版 (16:9)'}封面。`, 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '封面读取失败', 'error');
    }
  };

  const handleCaptureFrame = (ratio: '3:4' | '16:9') => {
    if (!videoPlayerRef.current) {
      onNotify('请先上传本地视频文件后再使用画面截帧功能。', 'error');
      return;
    }
    const frame = captureFrameFromVideo(videoPlayerRef.current, ratio);
    if (!frame) {
      onNotify('请等待视频画面加载完成后再截取封面帧。', 'error');
      return;
    }
    if (ratio === '3:4') {
      updateActiveItem({ coverVertical: frame });
    } else {
      updateActiveItem({ coverHorizontal: frame });
    }
    onNotify(`已按 ${ratio} 比例截取当前画面设为封面。`, 'success');
  };

  const handleAddTag = () => {
    if (!activeItem) return;
    const cleaned = tagInput.replace(/^#+/, '').trim();
    if (!cleaned) return;
    if (activeItem.tags.includes(cleaned)) {
      setTagInput('');
      return;
    }
    if (activeItem.tags.length >= 6) {
      onNotify('抖音推荐每条视频最多配置 5-6 个精准话题标签。', 'info');
      return;
    }
    updateActiveItem({ tags: [...activeItem.tags, cleaned] });
    setTagInput('');
  };

  const handleSaveCurrent = async (mode: 'draft' | 'schedule' | 'publish') => {
    if (!activeItem) return;
    if (!activeItem.videoFilename.trim() && !activeItem.title.trim()) {
      onNotify('请至少填写视频文件名或标题。', 'error');
      return;
    }
    if (mode === 'schedule' && !activeItem.scheduledAt) {
      onNotify('选择定时发布时，请先设定具体的发布日期与时间。', 'error');
      return;
    }
    setSavingAction(mode);
    try {
      const savedRes = await studioApi.saveTask({
        id: activeItem.existingTaskId,
        videoFilename: activeItem.videoFilename,
        videoSizeBytes: activeItem.videoSizeBytes,
        durationSec: activeItem.durationSec,
        resolution: activeItem.resolution,
        title: activeItem.title || activeItem.videoFilename.replace(/\.[^.]+$/, ''),
        description: activeItem.description,
        tags: activeItem.tags,
        coverVertical: activeItem.coverVertical,
        coverHorizontal: activeItem.coverHorizontal,
        copyStyle: activeItem.copyStyle,
        visibility: activeItem.visibility,
        originalDeclared: activeItem.originalDeclared,
        allowDownload: activeItem.allowDownload,
        location: activeItem.location,
        scheduledAt:
          mode === 'schedule' && activeItem.scheduledAt
            ? new Date(activeItem.scheduledAt).toISOString()
            : null,
        status: mode === 'schedule' ? 'scheduled' : 'draft',
        aiGenerated: activeItem.aiGenerated,
      });

      if (mode === 'publish') {
        await studioApi.publishTaskNow(savedRes.task.id);
        onNotify('视频素材已触发本地发布流程并归档至已发布作品。', 'success');
      } else if (mode === 'schedule') {
        onNotify('已加入本地定时发布队列。', 'success');
      } else {
        onNotify('已保存至本地草稿箱。', 'success');
      }

      updateActiveItem({ existingTaskId: savedRes.task.id });
      await onTasksChanged();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '保存失败', 'error');
    } finally {
      setSavingAction(null);
    }
  };

  const handleSaveAllToDrafts = async () => {
    const valid = items.filter((it) => it.videoFilename.trim() || it.title.trim());
    if (valid.length === 0) return;
    setSavingAction('batch');
    try {
      for (const item of valid) {
        await studioApi.saveTask({
          id: item.existingTaskId,
          videoFilename: item.videoFilename,
          videoSizeBytes: item.videoSizeBytes,
          durationSec: item.durationSec,
          resolution: item.resolution,
          title: item.title || item.videoFilename.replace(/\.[^.]+$/, ''),
          description: item.description,
          tags: item.tags,
          coverVertical: item.coverVertical,
          coverHorizontal: item.coverHorizontal,
          copyStyle: item.copyStyle,
          visibility: item.visibility,
          originalDeclared: item.originalDeclared,
          allowDownload: item.allowDownload,
          location: item.location,
          scheduledAt: item.scheduledAt ? new Date(item.scheduledAt).toISOString() : null,
          status: item.scheduledAt ? 'scheduled' : 'draft',
          aiGenerated: item.aiGenerated,
        });
      }
      await onTasksChanged();
      onNotify(`已将全部 ${valid.length} 条视频素材批量保存至草稿箱/发布队列。`, 'success');
      onJumpToQueue();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '批量入库失败', 'error');
    } finally {
      setSavingAction(null);
    }
  };

  const removeStagedItem = (id: string) => {
    setItems((prev) => {
      const next = prev.filter((it) => it.id !== id);
      if (next.length === 0) {
        const blank = createEmptyItem();
        setActiveId(blank.id);
        return [blank];
      }
      if (activeId === id) {
        setActiveId(next[0].id);
      }
      return next;
    });
  };

  return (
    <div className="grid grid-cols-1 xl:grid-cols-12 gap-6 items-start">
      {/* Left Column: Batch Video Queue & Dropzone */}
      <aside className="xl:col-span-4 space-y-4">
        <div
          onDragOver={(e) => {
            e.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragOver(false);
            void handleVideoFilesSelected(e.dataTransfer.files);
          }}
          className={`bg-[#131720] border border-dashed rounded-xl p-5 text-center transition-colors ${
            dragOver
              ? 'border-[#25F4EE] bg-[#18222B]'
              : 'border-white/15 hover:border-white/25'
          }`}
        >
          <input
            ref={videoInputRef}
            type="file"
            accept="video/*,.mp4,.mov,.mkv,.webm"
            multiple
            className="hidden"
            onChange={(e) => {
              void handleVideoFilesSelected(e.target.files);
              e.target.value = '';
            }}
          />
          <FolderUp className="w-6 h-6 text-[#94A3B8] mx-auto mb-2" strokeWidth={1.6} />
          <div className="text-sm font-medium text-white">
            拖拽或批量选择本地视频
          </div>
          <p className="text-xs text-[#64748B] mt-1">
            支持 MP4 / MOV，自动读取文件名、时长与分辨率
          </p>
          <div className="mt-4 flex items-center justify-center gap-2.5">
            <button
              type="button"
              onClick={() => videoInputRef.current?.click()}
              className="px-3.5 py-1.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors whitespace-nowrap cursor-pointer"
            >
              选择视频文件
            </button>
            <button
              type="button"
              onClick={handleAddSampleBatch}
              className="px-3 py-1.5 text-xs font-medium text-[#CBD5E1] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
            >
              载入 3 条示范文件名
            </button>
          </div>
        </div>

        {/* Batch List & Batch AI Trigger */}
        <div className="bg-[#131720] border border-white/[0.08] rounded-xl overflow-hidden">
          <div className="px-4 py-3.5 border-b border-white/[0.08] flex items-center justify-between gap-2">
            <div>
              <h3 className="text-xs font-semibold text-white">
                待编排视频队列 ({items.length})
              </h3>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => {
                  const fresh = createEmptyItem();
                  setItems((prev) => [fresh, ...prev]);
                  setActiveId(fresh.id);
                }}
                className="p-1.5 text-[#94A3B8] hover:text-white hover:bg-white/5 rounded-md transition-colors cursor-pointer"
                title="新增空白条目"
              >
                <Plus className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={handleBatchGenerateCopy}
                disabled={batchAiLoading}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-[#0B0D11] bg-[#25F4EE] hover:bg-[#1CE0DA] disabled:opacity-50 rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer"
              >
                {batchAiLoading ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Sparkles className="w-3.5 h-3.5" />
                )}
                {batchAiLoading ? '批量生成中...' : '批量 AI 生文'}
              </button>
            </div>
          </div>

          <div className="divide-y divide-white/[0.06] max-h-[460px] overflow-y-auto">
            {items.map((item, idx) => {
              const isSelected = item.id === activeItem?.id;
              const coverReadyCount =
                (item.coverVertical ? 1 : 0) + (item.coverHorizontal ? 1 : 0);
              return (
                <div
                  key={item.id}
                  onClick={() => setActiveId(item.id)}
                  className={`p-3.5 flex items-start justify-between gap-3 cursor-pointer transition-colors ${
                    isSelected ? 'bg-[#1A202C]' : 'hover:bg-white/[0.02]'
                  }`}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2 text-xs">
                      <span className="font-mono text-[#64748B]">
                        {String(idx + 1).padStart(2, '0')}
                      </span>
                      <span
                        className={`font-medium truncate ${
                          isSelected ? 'text-white' : 'text-[#CBD5E1]'
                        }`}
                      >
                        {item.title || item.videoFilename || '未命名视频素材'}
                      </span>
                    </div>
                    <div className="mt-1 text-[11px] text-[#64748B] truncate font-mono">
                      {item.videoFilename || '尚未绑定视频文件'}
                    </div>
                    <div className="mt-1.5 flex items-center gap-2 text-[11px] text-[#94A3B8]">
                      <span>{item.aiGenerated ? 'AI 文案已生成' : '待生成文案'}</span>
                      <span aria-hidden="true">·</span>
                      <span>封面 {coverReadyCount}/2</span>
                      {item.durationSec > 0 && (
                        <>
                          <span aria-hidden="true">·</span>
                          <span className="font-mono tabular-nums">
                            {formatDuration(item.durationSec)}
                          </span>
                        </>
                      )}
                    </div>
                  </div>

                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      removeStagedItem(item.id);
                    }}
                    aria-label="移除该条待编排素材"
                    className="p-1 text-[#64748B] hover:text-[#EF4444] rounded transition-colors cursor-pointer"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              );
            })}
          </div>

          {items.length > 1 && (
            <div className="p-3.5 border-t border-white/[0.08] bg-[#0F131B]">
              <button
                type="button"
                onClick={handleSaveAllToDrafts}
                disabled={savingAction === 'batch'}
                className="w-full py-2 text-xs font-medium text-white bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors cursor-pointer"
              >
                {savingAction === 'batch'
                  ? '正在批量保存...'
                  : `将全部 ${items.length} 条一键存入草稿箱 / 队列`}
              </button>
            </div>
          )}
        </div>
      </aside>

      {/* Right Column: Active Material & Dual Cover Editor */}
      {activeItem && (
        <section className="xl:col-span-8 bg-[#131720] border border-white/[0.08] rounded-xl divide-y divide-white/[0.08]">
          {/* Section 1: Filename + AI Copy Generator */}
          <div className="p-5 space-y-4">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                  <h3 className="text-sm font-semibold text-white">
                    视频源文件与 AI 文案生成
                  </h3>
                  <span className="text-xs text-[#475569]" aria-hidden="true">
                    ·
                  </span>
                  <span className="font-mono text-xs text-[#25F4EE]">
                    {aiConfig.provider === 'openai-responses'
                      ? `${aiConfig.model} (${aiConfig.protocol === 'chat-completions' ? 'Chat' : 'Responses'})`
                      : 'gemini-helium'}
                  </span>
                  <button
                    type="button"
                    onClick={onOpenAiConfig}
                    className="inline-flex items-center gap-1 text-xs text-[#94A3B8] hover:text-white transition-colors cursor-pointer whitespace-nowrap"
                  >
                    <SlidersHorizontal className="w-3 h-3" />
                    配置 AI 网关
                  </button>
                </div>
                <p className="text-xs text-[#64748B] mt-0.5">
                  AI 将解析你的视频文件名，自动产出抖音标题、简介与精准话题标签
                </p>
              </div>
              <div className="flex items-center gap-1 p-1 bg-[#0B0D11] border border-white/[0.08] rounded-lg self-start">
                {STYLE_OPTIONS.map((opt) => (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => updateActiveItem({ copyStyle: opt.value })}
                    className={`px-2.5 py-1 text-xs rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                      activeItem.copyStyle === opt.value
                        ? 'bg-[#1A202C] text-white font-medium'
                        : 'text-[#94A3B8] hover:text-white'
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-12 gap-3">
              <div className="md:col-span-8">
                <label className="block text-xs text-[#94A3B8] mb-1.5">
                  视频文件名（AI 语义解析来源）
                </label>
                <div className="relative">
                  <FileVideo className="w-4 h-4 text-[#64748B] absolute left-3 top-1/2 -translate-y-1/2" />
                  <input
                    type="text"
                    value={activeItem.videoFilename}
                    onChange={(e) =>
                      updateActiveItem({ videoFilename: e.target.value })
                    }
                    placeholder="例如：20261230_极简书桌改造_无打孔布光教程.mp4"
                    className="w-full pl-9 pr-3 py-2 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
                  />
                </div>
              </div>
              <div className="md:col-span-4 flex items-end">
                <button
                  type="button"
                  onClick={handleGenerateSingleCopy}
                  disabled={aiLoadingId === activeItem.id}
                  className="w-full inline-flex items-center justify-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
                >
                  {aiLoadingId === activeItem.id ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="w-3.5 h-3.5" />
                  )}
                  {aiLoadingId === activeItem.id ? 'AI 生成中...' : 'AI 根据文件名生成'}
                </button>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[#64748B] font-mono tabular-nums">
              <span>大小 {formatFileSize(activeItem.videoSizeBytes)}</span>
              <span aria-hidden="true">·</span>
              <span>时长 {formatDuration(activeItem.durationSec)}</span>
              <span aria-hidden="true">·</span>
              <span>分辨率 {activeItem.resolution}</span>
              {activeItem.hookTip && (
                <>
                  <span aria-hidden="true">·</span>
                  <span className="text-[#25F4EE] font-sans">
                    封面钩子建议：{activeItem.hookTip}
                  </span>
                </>
              )}
            </div>

            {/* Video preview & frame capture if real local video attached */}
            {activeItem.previewUrl && (
              <div className="bg-[#0B0D11] border border-white/[0.08] rounded-lg p-3.5 space-y-3">
                <video
                  ref={videoPlayerRef}
                  src={activeItem.previewUrl}
                  controls
                  className="w-full max-h-64 rounded bg-black object-contain"
                />
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-xs text-[#94A3B8]">
                    拖动进度条至满意画面，可直接按抖音比例截取双封面
                  </span>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => handleCaptureFrame('3:4')}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md cursor-pointer whitespace-nowrap"
                    >
                      <Camera className="w-3.5 h-3.5" />
                      截帧为竖版 3:4
                    </button>
                    <button
                      type="button"
                      onClick={() => handleCaptureFrame('16:9')}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md cursor-pointer whitespace-nowrap"
                    >
                      <Camera className="w-3.5 h-3.5" />
                      截帧为横版 16:9
                    </button>
                  </div>
                </div>
              </div>
            )}
          </div>

          {/* Section 2: Title, Description, Tags */}
          <div className="p-5 space-y-4">
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-xs text-[#94A3B8]">作品标题</label>
                <span className="font-mono tabular-nums text-[11px] text-[#64748B]">
                  {activeItem.title.length} / 30
                </span>
              </div>
              <input
                type="text"
                maxLength={55}
                value={activeItem.title}
                onChange={(e) => updateActiveItem({ title: e.target.value })}
                placeholder="填写简洁有吸引力的抖音作品标题，或点击上方 AI 自动生成"
                className="w-full px-3.5 py-2.5 text-sm bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
              />
            </div>

            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-xs text-[#94A3B8]">文字简介</label>
                <span className="font-mono tabular-nums text-[11px] text-[#64748B]">
                  {activeItem.description.length} / 500
                </span>
              </div>
              <textarea
                rows={3}
                maxLength={500}
                value={activeItem.description}
                onChange={(e) => updateActiveItem({ description: e.target.value })}
                placeholder="补充视频亮点、背景参数或评论区互动提问..."
                className="w-full px-3.5 py-2.5 text-sm bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60 resize-none leading-relaxed"
              />
            </div>

            <div>
              <label className="block text-xs text-[#94A3B8] mb-1.5">
                话题标签（回车添加，建议 3–5 个）
              </label>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  value={tagInput}
                  onChange={(e) => setTagInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleAddTag();
                    }
                  }}
                  placeholder="输入话题词（无需输入 #），回车确认"
                  className="flex-1 px-3.5 py-2 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
                />
                <button
                  type="button"
                  onClick={handleAddTag}
                  className="px-3.5 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
                >
                  添加标签
                </button>
              </div>
              {activeItem.tags.length > 0 && (
                <div className="mt-2.5 flex flex-wrap items-center gap-2">
                  {activeItem.tags.map((tag) => (
                    <button
                      key={tag}
                      type="button"
                      onClick={() =>
                        updateActiveItem({
                          tags: activeItem.tags.filter((t) => t !== tag),
                        })
                      }
                      className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-mono text-[#25F4EE] bg-[#0B0D11] border border-[#25F4EE]/25 hover:border-[#EF4444]/60 hover:text-[#EF4444] rounded-md transition-colors cursor-pointer"
                      title="点击移除该话题标签"
                    >
                      <span>#{tag}</span>
                      <X className="w-3 h-3" />
                    </button>
                  ))}
                </div>
              )}
            </div>
          </div>

          {/* Section 3: Dual-Format Cover Upload (3:4 Vertical & 16:9 Horizontal) */}
          <div className="p-5 space-y-4">
            <div className="flex items-center justify-between">
              <div>
                <h3 className="text-sm font-semibold text-white">
                  双比例封面素材（竖版 3:4 + 横版 16:9）
                </h3>
                <p className="text-xs text-[#64748B] mt-0.5">
                  同时准备两种规格封面，兼顾抖音推荐流主页与中视频/搜索横屏展示
                </p>
              </div>
            </div>

            <input
              ref={verticalCoverInputRef}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              className="hidden"
              onChange={(e) => {
                void handleCoverUpload(e.target.files?.[0], 'vertical');
                e.target.value = '';
              }}
            />
            <input
              ref={horizontalCoverInputRef}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              className="hidden"
              onChange={(e) => {
                void handleCoverUpload(e.target.files?.[0], 'horizontal');
                e.target.value = '';
              }}
            />

            <div className="grid grid-cols-1 md:grid-cols-12 gap-5 items-start">
              {/* Vertical 3:4 Cover */}
              <div className="md:col-span-5 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-[#CBD5E1] font-medium">竖版封面 · 3:4</span>
                  <span className="font-mono text-[#64748B]">1080×1440</span>
                </div>
                <div className="relative aspect-[3/4] rounded-lg border border-white/10 bg-[#0B0D11] overflow-hidden group">
                  {activeItem.coverVertical ? (
                    <>
                      <MediaImage
                        src={activeItem.coverVertical}
                        alt="竖版 3:4 封面预览"
                        className="w-full h-full object-cover"
                      />
                      <div className="absolute inset-0 bg-black/60 opacity-0 group-hover:opacity-100 transition-opacity flex items-center justify-center gap-2">
                        <button
                          type="button"
                          onClick={() => verticalCoverInputRef.current?.click()}
                          className="px-3 py-1.5 text-xs bg-white text-[#0B0D11] font-medium rounded-md cursor-pointer"
                        >
                          更换
                        </button>
                        <button
                          type="button"
                          onClick={() => updateActiveItem({ coverVertical: '' })}
                          className="px-3 py-1.5 text-xs bg-[#EF4444] text-white font-medium rounded-md cursor-pointer"
                        >
                          清除
                        </button>
                      </div>
                    </>
                  ) : (
                    <button
                      type="button"
                      onClick={() => verticalCoverInputRef.current?.click()}
                      className="w-full h-full flex flex-col items-center justify-center text-[#64748B] hover:text-[#CBD5E1] transition-colors cursor-pointer p-4"
                    >
                      <ImagePlus className="w-6 h-6 mb-2" strokeWidth={1.5} />
                      <span className="text-xs font-medium">上传竖版封面 (3:4)</span>
                      <span className="text-[11px] text-[#475569] mt-1">
                        JPG / PNG / WebP
                      </span>
                    </button>
                  )}
                </div>
              </div>

              {/* Horizontal 16:9 Cover */}
              <div className="md:col-span-7 space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <span className="text-[#CBD5E1] font-medium">横版封面 · 16:9</span>
                  <span className="font-mono text-[#64748B]">1920×1080</span>
                </div>
                <div className="relative aspect-video rounded-lg border border-white/10 bg-[#0B0D11] overflow-hidden group">
                  {activeItem.coverHorizontal ? (
                    <>
                      <MediaImage
                        src={activeItem.coverHorizontal}
                        alt="横版 16:9 封面预览"
                        className="w-full h-full object-cover"
                      />
                      <div className="absolute inset-0 bg-black/60 opacity-0 group-hover:opacity-100 transition-opacity flex items-center justify-center gap-2">
                        <button
                          type="button"
                          onClick={() => horizontalCoverInputRef.current?.click()}
                          className="px-3 py-1.5 text-xs bg-white text-[#0B0D11] font-medium rounded-md cursor-pointer"
                        >
                          更换
                        </button>
                        <button
                          type="button"
                          onClick={() => updateActiveItem({ coverHorizontal: '' })}
                          className="px-3 py-1.5 text-xs bg-[#EF4444] text-white font-medium rounded-md cursor-pointer"
                        >
                          清除
                        </button>
                      </div>
                    </>
                  ) : (
                    <button
                      type="button"
                      onClick={() => horizontalCoverInputRef.current?.click()}
                      className="w-full h-full flex flex-col items-center justify-center text-[#64748B] hover:text-[#CBD5E1] transition-colors cursor-pointer p-4"
                    >
                      <ImagePlus className="w-6 h-6 mb-2" strokeWidth={1.5} />
                      <span className="text-xs font-medium">上传横版封面 (16:9)</span>
                      <span className="text-[11px] text-[#475569] mt-1">
                        适配中视频计划、PC 端及搜索横屏卡片
                      </span>
                    </button>
                  )}
                </div>

                {/* Extra publishing metadata tucked cleanly below horizontal cover */}
                <div className="pt-3 grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs text-[#94A3B8] mb-1.5">
                      可见范围
                    </label>
                    <select
                      value={activeItem.visibility}
                      onChange={(e) =>
                        updateActiveItem({
                          visibility: e.target.value as VideoVisibility,
                        })
                      }
                      className="w-full px-3 py-2 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white focus:outline-none focus:border-[#25F4EE]/60"
                    >
                      <option value="public">公开 · 所有人可见</option>
                      <option value="friends">互关朋友可见</option>
                      <option value="private">私密 · 仅自己可见</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-[#94A3B8] mb-1.5">
                      添加位置（选填）
                    </label>
                    <input
                      type="text"
                      value={activeItem.location}
                      onChange={(e) =>
                        updateActiveItem({ location: e.target.value })
                      }
                      placeholder="例如：上海市 · 徐汇区"
                      className="w-full px-3 py-2 text-xs bg-[#0B0D11] border border-white/10 rounded-lg text-white placeholder-[#475569] focus:outline-none focus:border-[#25F4EE]/60"
                    />
                  </div>
                </div>

                <div className="pt-2 flex flex-wrap items-center gap-5 text-xs text-[#CBD5E1]">
                  <label className="inline-flex items-center gap-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={activeItem.originalDeclared}
                      onChange={(e) =>
                        updateActiveItem({ originalDeclared: e.target.checked })
                      }
                      className="accent-[#FE2C55] rounded cursor-pointer"
                    />
                    <span>声明原创作品</span>
                  </label>
                  <label className="inline-flex items-center gap-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={activeItem.allowDownload}
                      onChange={(e) =>
                        updateActiveItem({ allowDownload: e.target.checked })
                      }
                      className="accent-[#FE2C55] rounded cursor-pointer"
                    />
                    <span>允许他人保存视频</span>
                  </label>
                </div>
              </div>
            </div>
          </div>

          {/* Section 4: Schedule & Submit Bar */}
          <div className="p-5 flex flex-col md:flex-row md:items-center justify-between gap-4 bg-[#0F131B] rounded-b-xl">
            <div className="flex items-center gap-3">
              <Clock className="w-4 h-4 text-[#94A3B8] shrink-0" />
              <div>
                <label className="block text-[11px] text-[#64748B]">
                  定时发布时间（加入队列时必填）
                </label>
                <input
                  type="datetime-local"
                  value={activeItem.scheduledAt}
                  onChange={(e) =>
                    updateActiveItem({ scheduledAt: e.target.value })
                  }
                  className="mt-0.5 px-2.5 py-1 text-xs font-mono bg-[#0B0D11] border border-white/10 rounded-md text-white focus:outline-none focus:border-[#25F4EE]/60"
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                onClick={() => handleSaveCurrent('draft')}
                disabled={savingAction !== null}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-lg transition-colors whitespace-nowrap cursor-pointer"
              >
                <Check className="w-3.5 h-3.5" />
                {savingAction === 'draft' ? '保存中...' : '存为本地草稿'}
              </button>
              <button
                type="button"
                onClick={() => handleSaveCurrent('schedule')}
                disabled={savingAction !== null}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-[#0B0D11] bg-[#25F4EE] hover:bg-[#1CE0DA] rounded-lg transition-colors whitespace-nowrap cursor-pointer"
              >
                <Clock className="w-3.5 h-3.5" />
                {savingAction === 'schedule' ? '排期中...' : '加入定时队列'}
              </button>
              <button
                type="button"
                onClick={() => handleSaveCurrent('publish')}
                disabled={savingAction !== null}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors whitespace-nowrap cursor-pointer"
              >
                <Send className="w-3.5 h-3.5" />
                {savingAction === 'publish' ? '发布中...' : '立即发布'}
              </button>
            </div>
          </div>
        </section>
      )}
    </div>
  );
}
