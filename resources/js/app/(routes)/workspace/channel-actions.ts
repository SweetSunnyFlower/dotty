import { action, api } from '@/lib/api';

export interface ChannelStatus {
    stateReady: boolean;
    publicUrl: boolean;
    telegram: { configured: boolean; botUsername: string | null; linked: { username: string | null } | null };
    slack: { configured: boolean; linked: { teamName: string | null } | null };
}

type Result<T> = ({ ok: true } & T) | { ok: false; error: string };

export async function getChannels(workspaceId: string): Promise<Result<{ status: ChannelStatus }>> {
    try {
        return await api(`/workspaces/${encodeURIComponent(workspaceId)}/channels`);
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '加载渠道失败。' };
    }
}

export async function createTelegramLink(workspaceId: string): Promise<Result<{ url: string }>> {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/channels/telegram-link`, {
        method: 'POST',
        body: {},
    });
}

export async function unlinkChannel(workspaceId: string, provider: 'telegram' | 'slack') {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/channels/${provider}`, { method: 'DELETE' });
}
