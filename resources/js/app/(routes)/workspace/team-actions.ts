import { action } from '@/lib/api';
import type { BotInput, DepartmentInput } from '@/lib/office/schemas';

export type ActionResult =
    | { ok: true; id?: string }
    | { ok: false; error: string; fieldErrors?: Record<string, string> };

export async function saveDepartment(
    workspaceId: string,
    departmentId: string | null,
    input: DepartmentInput,
): Promise<ActionResult> {
    const path = departmentId
        ? `/workspaces/${encodeURIComponent(workspaceId)}/departments/${encodeURIComponent(departmentId)}`
        : `/workspaces/${encodeURIComponent(workspaceId)}/departments`;
    return action(path, { method: departmentId ? 'PATCH' : 'POST', body: input });
}

export async function reorderDepartments(workspaceId: string, bottomUp: string[]): Promise<ActionResult> {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/departments/order`, {
        method: 'POST',
        body: { bottomUp },
    });
}

export async function deleteDepartment(departmentId: string, moveBotsTo: string | null): Promise<ActionResult> {
    return action(`/departments/${encodeURIComponent(departmentId)}`, { method: 'DELETE', body: { moveBotsTo } });
}

export async function saveBot(workspaceId: string, botId: string | null, input: BotInput): Promise<ActionResult> {
    const path = botId
        ? `/workspaces/${encodeURIComponent(workspaceId)}/bots/${encodeURIComponent(botId)}`
        : `/workspaces/${encodeURIComponent(workspaceId)}/bots`;
    return action(path, { method: botId ? 'PATCH' : 'POST', body: input });
}

export async function retryTask(taskId: string): Promise<ActionResult> {
    return action(`/tasks/${encodeURIComponent(taskId)}/retry`, { method: 'POST', body: {} });
}

export async function deleteBot(workspaceId: string, botId: string): Promise<ActionResult> {
    return action(`/workspaces/${encodeURIComponent(workspaceId)}/bots/${encodeURIComponent(botId)}`, {
        method: 'DELETE',
    });
}
