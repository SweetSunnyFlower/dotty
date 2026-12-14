import { action, api } from '@/lib/api';

export interface WorkspaceSettings {
    name: string;
    icon: string;
    dailySpendCapCents: number;
    dailyEngineeringCapCents: number;
    perRunCapCents: number;
    dailyTaskCap: number;
    timezone: string;
    today: { spentCents: number; engineeringCents: number; tasks: number };
}

export type SettingsInput = {
    name: string;
    icon: string;
    dailySpendCap: number | string;
    dailyEngineeringCap: number | string;
    dailyTaskCap: number | string;
    timezone: string;
};

type Result<T = object> = ({ ok: true } & T) | { ok: false; error: string };

export async function getWorkspaceSettings(workspaceId: string): Promise<Result<{ settings: WorkspaceSettings }>> {
    try {
        return await api(`/workspaces/${encodeURIComponent(workspaceId)}/settings`);
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : '加载设置失败。' };
    }
}

export async function saveWorkspaceSettings(workspaceId: string, input: SettingsInput): Promise<Result> {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/settings`, {
        method: 'PATCH',
        body: {
            ...input,
            dailySpendCap: Number(input.dailySpendCap),
            dailyEngineeringCap: Number(input.dailyEngineeringCap),
            dailyTaskCap: Number(input.dailyTaskCap),
        },
    });
}

export async function deleteWorkspace(workspaceId: string, confirmName: string): Promise<Result> {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}`, { method: 'DELETE', body: { confirmName } });
}
