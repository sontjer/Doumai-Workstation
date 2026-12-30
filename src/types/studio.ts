export type ConnectionMode = 'qr' | 'cookie' | 'demo';

export interface DailyMetricPoint {
  date: string;
  views: number;
  newFollowers: number;
  likes: number;
}

export interface CreatorAccount {
  id: string;
  connected: boolean;
  connectionMode: ConnectionMode;
  nickname: string;
  douyinId: string;
  avatar: string;
  signature: string;
  verifiedLabel: string;
  region: string;
  followers: number;
  followersDelta7d: number;
  following: number;
  totalLikes: number;
  totalViews7d: number;
  engagementRate: number;
  videoCount: number;
  lastSyncedAt: string;
  cookieMasked?: string;
  dailyTrend: DailyMetricPoint[];
}

export interface PublishedVideo {
  id: string;
  title: string;
  description: string;
  tags: string[];
  coverVertical: string;
  coverHorizontal: string;
  durationSec: number;
  publishedAt: string;
  views: number;
  likes: number;
  commentsCount: number;
  favorites: number;
  shares: number;
  completionRate: number;
  avgWatchSec: number;
  category: string;
}

export type CommentSentiment = 'positive' | 'question' | 'negative' | 'neutral';
export type ReplyStatus = 'pending' | 'drafted' | 'replied';

export interface VideoComment {
  id: string;
  videoId: string;
  videoTitle: string;
  authorName: string;
  authorLocation: string;
  content: string;
  likes: number;
  createdAt: string;
  sentiment: CommentSentiment;
  replyStatus: ReplyStatus;
  draftReply: string;
  sentReply?: string;
  repliedAt?: string;
}

export type TaskStatus = 'draft' | 'scheduled' | 'publishing' | 'published' | 'failed';
export type VideoVisibility = 'public' | 'friends' | 'private';
export type CopyStyle = 'tutorial' | 'vlog' | 'story' | 'review';

export interface TaskLogEntry {
  timestamp: string;
  message: string;
  level: 'info' | 'success' | 'error';
}

export interface PublishTask {
  id: string;
  videoFilename: string;
  videoSizeBytes: number;
  durationSec: number;
  resolution: string;
  title: string;
  description: string;
  tags: string[];
  coverVertical: string;
  coverHorizontal: string;
  copyStyle: CopyStyle;
  visibility: VideoVisibility;
  originalDeclared: boolean;
  allowDownload: boolean;
  location: string;
  scheduledAt: string | null;
  status: TaskStatus;
  aiGenerated: boolean;
  logs: TaskLogEntry[];
  createdAt: string;
  updatedAt: string;
}

export interface BridgeConfig {
  mode: 'embedded' | 'go-local';
  goServerUrl: string;
  headless: boolean;
  chromiumPath: string;
  dataDir: string;
}

export type AIProvider = 'gemini' | 'openai-responses';
export type OpenAIProtocol = 'responses' | 'chat-completions';

export interface AIConfig {
  provider: AIProvider;
  baseUrl: string;
  protocol: OpenAIProtocol;
  model: string;
  defaultStyle: CopyStyle;
  customInstructions: string;
  timeoutSec: number;
  hasGatewayKeyEnv?: boolean;
  gatewayKeySource?: 'runtime' | 'env' | 'none';
  gatewayKeyMasked?: string;
}

export interface StudioStateResponse {
  account: CreatorAccount;
  videos: PublishedVideo[];
  comments: VideoComment[];
  tasks: PublishTask[];
  bridgeConfig: BridgeConfig;
  aiConfig: AIConfig;
}

export interface GeneratedCopyResult {
  title: string;
  description: string;
  tags: string[];
  hookTip: string;
}
