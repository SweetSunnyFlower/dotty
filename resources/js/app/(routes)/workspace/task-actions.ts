import { action, api } from '@/lib/api';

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

export type ThreadItem =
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
    | { ok: true; task: TaskDetail; subtasks: TaskDetail[]; parent: TaskDetail | null; thread: ThreadItem[] }
    | { ok: false; error: string };

export async function loadTaskThread(taskId: string): Promise<TaskThreadResult> {
    try {
        return await api<TaskThreadResult>(`/tasks/${encodeURIComponent(taskId)}`);
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '加载任务失败。' };
    }
}

export async function setTaskStatus(taskId: string, status: string) {
    return action(`/tasks/${encodeURIComponent(taskId)}/status`, { method: 'PATCH', body: { status } });
}
