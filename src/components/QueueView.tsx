import { useMemo, useState } from 'react';
import {
  ChevronDown,
  ChevronUp,
  Download,
  Edit3,
  Send,
  Trash2,
} from 'lucide-react';
import type { PublishTask, TaskStatus } from '../types/studio';
import { studioApi } from '../services/api';
import { formatDuration, formatFileSize, formatIsoDateTime } from '../utils/format';
import { MediaImage } from './MediaImage';

interface QueueViewProps {
  tasks: PublishTask[];
  onEditTask: (task: PublishTask) => void;
  onTasksChanged: () => Promise<void>;
  onNotify: (msg: string, tone?: 'success' | 'error' | 'info') => void;
  onJumpToComposer: () => void;
}

type FilterStatus = 'all' | TaskStatus;

const STATUS_LABELS: Record<TaskStatus, { text: string; colorClass: string }> = {
  draft: { text: '本地草稿', colorClass: 'text-[#94A3B8]' },
  scheduled: { text: '待定时发布', colorClass: 'text-[#25F4EE]' },
  publishing: { text: '发布执行中', colorClass: 'text-[#F59E0B]' },
  published: { text: '已完成发布', colorClass: 'text-[#22C55E]' },
  failed: { text: '执行异常', colorClass: 'text-[#EF4444]' },
};

export function QueueView({
  tasks,
  onEditTask,
  onTasksChanged,
  onNotify,
  onJumpToComposer,
}: QueueViewProps) {
  const [filter, setFilter] = useState<FilterStatus>('all');
  const [expandedLogId, setExpandedLogId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const counts = useMemo(() => {
    return {
      all: tasks.length,
      draft: tasks.filter((t) => t.status === 'draft').length,
      scheduled: tasks.filter((t) => t.status === 'scheduled').length,
      published: tasks.filter((t) => t.status === 'published').length,
      failed: tasks.filter((t) => t.status === 'failed').length,
    };
  }, [tasks]);

  const filteredTasks = useMemo(() => {
    if (filter === 'all') return tasks;
    return tasks.filter((t) => t.status === filter);
  }, [tasks, filter]);

  const handlePublishNow = async (task: PublishTask) => {
    setBusyId(task.id);
    try {
      await studioApi.publishTaskNow(task.id);
      await onTasksChanged();
      onNotify(`「${task.title}」已触发本地发布并同步至作品列表。`, 'success');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '触发发布失败', 'error');
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (task: PublishTask) => {
    setBusyId(task.id);
    try {
      await studioApi.deleteTask(task.id);
      await onTasksChanged();
      onNotify(`已删除任务「${task.title}」。`, 'info');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : '删除失败', 'error');
    } finally {
      setBusyId(null);
    }
  };

  const handleExportManifest = (task: PublishTask) => {
    const manifest = {
      id: task.id,
      platform: 'douyin',
      videoFilename: task.videoFilename,
      title: task.title,
      description: task.description,
      tags: task.tags,
      coverVerticalSet: Boolean(task.coverVertical),
      coverHorizontalSet: Boolean(task.coverHorizontal),
      visibility: task.visibility,
      originalDeclared: task.originalDeclared,
      location: task.location,
      scheduledAt: task.scheduledAt,
    };
    const blob = new Blob([JSON.stringify(manifest, null, 2)], {
      type: 'application/json',
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `doupulse-task-${task.id}.json`;
    a.click();
    URL.revokeObjectURL(url);
    onNotify('已导出标准 Go 引擎任务清单 JSON 文件。', 'success');
  };

  return (
    <div className="space-y-5">
      {/* Header & Segmented Filter */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div className="flex flex-wrap items-center gap-1 p-1 bg-[#131720] border border-white/[0.08] rounded-lg self-start">
          {(
            [
              ['all', `全部 (${counts.all})`],
              ['draft', `草稿箱 (${counts.draft})`],
              ['scheduled', `待定时 (${counts.scheduled})`],
              ['published', `已发布 (${counts.published})`],
              ['failed', `异常 (${counts.failed})`],
            ] as Array<[FilterStatus, string]>
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setFilter(key)}
              className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                filter === key
                  ? 'bg-[#1A202C] text-white'
                  : 'text-[#94A3B8] hover:text-white'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <button
          type="button"
          onClick={onJumpToComposer}
          className="px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors whitespace-nowrap shrink-0 self-start sm:self-auto cursor-pointer"
        >
          新建创作素材
        </button>
      </div>

      {/* Task List */}
      <section className="bg-[#131720] border border-white/[0.08] rounded-xl overflow-hidden">
        {filteredTasks.length === 0 ? (
          <div className="py-16 px-6 text-center">
            <p className="text-sm text-[#94A3B8]">当前筛选状态下暂无草稿或定时任务</p>
            <button
              type="button"
              onClick={onJumpToComposer}
              className="mt-4 px-4 py-2 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] rounded-lg transition-colors cursor-pointer"
            >
              导入视频开始编排
            </button>
          </div>
        ) : (
          <div className="divide-y divide-white/[0.06]">
            {filteredTasks.map((task) => {
              const statusMeta = STATUS_LABELS[task.status];
              const isExpanded = expandedLogId === task.id;
              return (
                <div key={task.id} className="p-5 space-y-3 hover:bg-white/[0.015] transition-colors">
                  <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
                    <div className="flex items-start gap-4 min-w-0">
                      <MediaImage
                        src={task.coverVertical || task.coverHorizontal}
                        alt={task.title}
                        fallbackLabel="无封面"
                        className="w-14 h-[74px] rounded-md object-cover border border-white/10 shrink-0"
                      />
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                          <h4 className="text-sm font-semibold text-white truncate max-w-xl">
                            {task.title}
                          </h4>
                          <span className={`text-xs font-medium ${statusMeta.colorClass}`}>
                            {statusMeta.text}
                          </span>
                        </div>

                        <div className="text-xs font-mono text-[#64748B] truncate max-w-xl">
                          {task.videoFilename} · {formatFileSize(task.videoSizeBytes)} ·{' '}
                          {formatDuration(task.durationSec)}
                        </div>

                        {/* Material Completeness Inline Readout (Zero-Pill) */}
                        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
                          <span
                            className={
                              task.coverVertical ? 'text-[#22C55E]' : 'text-[#F59E0B]'
                            }
                          >
                            竖版 3:4 {task.coverVertical ? '已就绪' : '缺失'}
                          </span>
                          <span className="text-[#475569]" aria-hidden="true">
                            ·
                          </span>
                          <span
                            className={
                              task.coverHorizontal ? 'text-[#22C55E]' : 'text-[#F59E0B]'
                            }
                          >
                            横版 16:9 {task.coverHorizontal ? '已就绪' : '缺失'}
                          </span>
                          <span className="text-[#475569]" aria-hidden="true">
                            ·
                          </span>
                          <span className="text-[#94A3B8]">
                            话题 {task.tags.length} 个
                          </span>
                          {task.scheduledAt && (
                            <>
                              <span className="text-[#475569]" aria-hidden="true">
                                ·
                              </span>
                              <span className="font-mono tabular-nums text-[#25F4EE]">
                                定时 {formatIsoDateTime(task.scheduledAt)}
                              </span>
                            </>
                          )}
                        </div>
                      </div>
                    </div>

                    {/* Row Controls */}
                    <div className="flex flex-wrap items-center gap-2 shrink-0">
                      <button
                        type="button"
                        onClick={() => onEditTask(task)}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs text-[#E2E8F0] bg-[#1A202C] hover:bg-[#242C3D] border border-white/10 rounded-md transition-colors whitespace-nowrap cursor-pointer"
                      >
                        <Edit3 className="w-3.5 h-3.5" />
                        继续编辑
                      </button>
                      {task.status !== 'published' && (
                        <button
                          type="button"
                          onClick={() => handlePublishNow(task)}
                          disabled={busyId === task.id}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-white bg-[#FE2C55] hover:bg-[#E0244A] disabled:opacity-50 rounded-md transition-colors whitespace-nowrap cursor-pointer"
                        >
                          <Send className="w-3.5 h-3.5" />
                          {busyId === task.id ? '执行中...' : '立即发布'}
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => handleExportManifest(task)}
                        title="导出 Go 引擎任务清单 JSON"
                        className="p-1.5 text-[#94A3B8] hover:text-white bg-[#0B0D11] border border-white/10 rounded-md transition-colors cursor-pointer"
                      >
                        <Download className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setExpandedLogId(isExpanded ? null : task.id)
                        }
                        title="查看执行记录"
                        className="p-1.5 text-[#94A3B8] hover:text-white bg-[#0B0D11] border border-white/10 rounded-md transition-colors cursor-pointer"
                      >
                        {isExpanded ? (
                          <ChevronUp className="w-3.5 h-3.5" />
                        ) : (
                          <ChevronDown className="w-3.5 h-3.5" />
                        )}
                      </button>
                      <button
                        type="button"
                        onClick={() => handleDelete(task)}
                        disabled={busyId === task.id}
                        title="删除任务"
                        className="p-1.5 text-[#94A3B8] hover:text-[#EF4444] bg-[#0B0D11] border border-white/10 rounded-md transition-colors cursor-pointer"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>

                  {isExpanded && (
                    <div className="bg-[#0B0D11] border border-white/[0.06] rounded-lg p-3.5 space-y-2 text-xs">
                      <div className="text-[#94A3B8] leading-relaxed">
                        {task.description || '暂无简介内容'}
                      </div>
                      {task.tags.length > 0 && (
                        <div className="font-mono text-[#25F4EE]">
                          {task.tags.map((t) => `#${t}`).join('  ')}
                        </div>
                      )}
                      <div className="pt-2 border-t border-white/[0.06] space-y-1">
                        {task.logs.map((entry, i) => (
                          <div
                            key={`${task.id}-log-${i}`}
                            className="flex items-start gap-2 font-mono text-[11px]"
                          >
                            <span className="text-[#64748B] shrink-0">
                              {formatIsoDateTime(entry.timestamp)}
                            </span>
                            <span
                              className={
                                entry.level === 'success'
                                  ? 'text-[#22C55E]'
                                  : entry.level === 'error'
                                  ? 'text-[#EF4444]'
                                  : 'text-[#CBD5E1]'
                              }
                            >
                              {entry.message}
                            </span>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}
