import type { PreviewCall, PrPreview } from '@/lib/approvals/describe';
import type { AccessPreview } from '@/lib/integrations/app-access';
import type { Season } from '@/lib/office/seasons';

// Office view-model types returned by the Laravel for Go application. The read-only demo uses
// mock data, while live workspaces are filled from the framework models.

export type BotStatus = 'working' | 'waiting' | 'resting' | 'error';
export type BotRole = 'head' | 'lead' | 'worker';
export type DepartmentKind = 'head' | 'assistant' | 'research' | 'engineering' | 'custom';
export type AvatarShape = 'sphere' | 'cube' | 'capsule' | 'cylinder' | 'cone' | 'diamond';

export interface BotAvatarConfig {
    shape: AvatarShape;
    /** Body color, hex. */
    color: string;
}

export interface Workspace {
    id: string;
    name: string;
    icon: string;
    season: Season;
    ownerHandle: string;
}

export interface Department {
    id: string;
    name: string;
    kind: DepartmentKind;
    /** 1 = ground floor; the highest index is the top floor (Head office). */
    floorIndex: number;
    /** Glass tint chosen in the floor dialog; null → palette colour by position. */
    color?: string | null;
    description?: string;
}

export interface Bot {
    id: string;
    departmentId: string;
    role: BotRole;
    name: string;
    status: BotStatus;
    /** One-line "what I'm doing right now". */
    statusDetail: string;
    /** Human-readable time since last activity, e.g. "12m". */
    lastActive: string;
    avatar: BotAvatarConfig;
    tools: string[];
    /** Connected apps this bot may use: Composio toolkit slugs, or "*" for every connected app. */
    apps: string[];
    instructions: string;
    model?: string;
}

export interface InboxItem {
    id: string;
    botId: string;
    kind: 'approval' | 'question' | 'access';
    action?: 'send' | 'pay' | 'publish' | 'delete' | 'merge' | 'create_bot' | 'create_department' | 'create_routine';
    title: string;
    preview: string;
    taskId?: string;
    /** Approvals: the exact app actions the bot wants to take. */
    calls?: PreviewCall[];
    /** Access requests: the app the bot is missing and who already has it. */
    access?: AccessPreview;
    /** Merge approvals: the pull request that will be merged. */
    pr?: PrPreview;
    ago?: string;
}

export interface FinishedItem {
    id: string;
    botId: string;
    summary: string;
    ago: string;
}

export interface Routine {
    id: string;
    botId: string;
    name: string;
    /** Human-readable schedule, e.g. "Weekdays · 08:00". */
    schedule: string;
    nextRunIn: string;
    enabled: boolean;
    /** For editing (absent in the demo office). */
    cron?: string;
    timezone?: string;
    prompt?: string;
    /** The most recent run's task. */
    lastRun?: { taskId: string; status: TaskStatus; ago: string };
}

export interface ActivityEntry {
    id: string;
    time: string;
    botId: string;
    text: string;
    /** e.g. run_started, run_finished, run_failed, tool */
    type?: string;
    taskId?: string;
}

export type TaskStatus = 'backlog' | 'doing' | 'waiting_on_me' | 'done' | 'failed';

export interface Task {
    id: string;
    title: string;
    status: TaskStatus;
    assigneeBotId: string;
    source: 'web' | 'routine' | 'bot';
    /** Set when the Head or a Lead delegated this task. */
    delegatedByBotId?: string;
    subtasks?: number;
    updated: string;
    /** Finished report summary, or why it failed. */
    result?: string;
    /** Set when a routine created this task. */
    routineId?: string;
    /** The latest code run for this task (Engineering): its pull request and test result. */
    code?: TaskCode;
}

export interface TaskCode {
    repo: string;
    status: 'running' | 'succeeded' | 'no_changes' | 'failed';
    prNumber?: number;
    prUrl?: string;
    tests?: 'passed' | 'failed' | 'none';
    /** Where the pull request stands on GitHub. */
    prState?: 'open' | 'merged' | 'closed';
}

export interface OfficeSnapshot {
    workspace: Workspace;
    /** Every workspace the user owns — feeds the header switcher. */
    workspaces: Workspace[];
    departments: Department[];
    bots: Bot[];
    inbox: InboxItem[];
    finished: FinishedItem[];
    routines: Routine[];
    activity: ActivityEntry[];
    tasks: Task[];
    /** The user's timezone (default for new routines). */
    timeZone?: string;
}

export interface WorkspaceSettings {
    name: string;
    icon: string;
    season: Season;
    dailySpendCapCents: number;
    dailyEngineeringCapCents: number;
    perRunCapCents: number;
    dailyTaskCap: number;
    timezone: string;
    today: { spentCents: number; engineeringCents: number; tasks: number };
}

export type ChannelProvider = 'wecom' | 'dingtalk' | 'feishu';

export interface ChannelState {
    connected: boolean;
    name: string | null;
}

export interface ChannelStatus {
    stateReady: boolean;
    channels: Record<ChannelProvider, ChannelState>;
}

export interface GitHubAppState {
    configured: boolean;
    appId: string;
    slug: string;
    clientId: string;
    hasPrivateKey: boolean;
    hasClientSecret: boolean;
    hasWebhookSecret: boolean;
}

export interface GitHubStatus {
    configured: boolean;
    app: GitHubAppState;
    link: {
        account: string | null;
        selection: 'all' | 'selected';
        manageUrl: string;
        status: 'active' | 'needs_reconnect';
        repos: string[] | null;
        repoCount: number | null;
    } | null;
}

export interface TaskDetail {
    id: string;
    title: string;
    body: string;
    status: string;
    source: string;
    depth: number;
    assigneeBotId: string | null;
    createdByBotId: string | null;
    parentTaskId: string | null;
    result: { summary?: string; error?: string } | null;
    createdAt: string;
    updatedAt: string;
}

export type TaskThreadItem =
    | {
          kind: 'activity';
          id: string;
          at: string;
          botId: string | null;
          taskId: string | null;
          type: string;
          text: string;
      }
    | { kind: 'report'; id: string; at: string; botId: string; taskId: string; text: string };

export type TaskThreadResult =
    | { ok: true; task: TaskDetail; subtasks: TaskDetail[]; parent: TaskDetail | null; thread: TaskThreadItem[] }
    | { ok: false; error: string };

export interface ChatThreadProp {
    botId: string;
    messages: Array<{
        id: string;
        role: string;
        parts: Array<Record<string, unknown>>;
        metadata?: { createdAt?: string; divider?: boolean };
    }>;
}
