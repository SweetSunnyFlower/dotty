import { action, api } from '@/lib/api';

export interface GitHubStatus {
    configured: boolean;
    link: {
        account: string | null;
        selection: 'all' | 'selected';
        manageUrl: string;
        status: 'active' | 'needs_reconnect';
        repos: string[] | null;
        repoCount: number | null;
    } | null;
}

type Result<T> = ({ ok: true } & T) | { ok: false; error: string };

export async function getGitHubStatus(workspaceId: string): Promise<Result<{ status: GitHubStatus }>> {
    try {
        return await api(`/workspaces/${encodeURIComponent(workspaceId)}/github`);
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '加载 GitHub 状态失败。' };
    }
}

export async function unlinkGitHub(workspaceId: string) {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/github`, { method: 'DELETE' });
}
