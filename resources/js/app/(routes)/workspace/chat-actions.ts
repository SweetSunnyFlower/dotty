import type { UIMessage } from 'ai';
import { api } from '@/lib/api';

export type ThreadMessage = UIMessage<{ createdAt: string; divider?: boolean }>;

export async function loadThread(
    botId: string,
): Promise<{ ok: true; messages: ThreadMessage[] } | { ok: false; error: string }> {
    try {
        return await api(`/bots/${encodeURIComponent(botId)}/messages`);
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '加载聊天失败。' };
    }
}

export async function startNewChat(
    botId: string,
): Promise<{ ok: true; divider: ThreadMessage } | { ok: false; error: string }> {
    try {
        return await api(`/bots/${encodeURIComponent(botId)}/messages/new`, { method: 'POST', body: {} });
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '新建对话失败。' };
    }
}
