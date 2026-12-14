import { action } from '@/lib/api';
import type { RoutineInput } from '@/lib/routines/schema';

export type RoutineResult =
    | { ok: true; id?: string }
    | { ok: false; error: string; fieldErrors?: Record<string, string> };

export async function saveRoutine(
    workspaceId: string,
    routineId: string | null,
    input: RoutineInput,
): Promise<RoutineResult> {
    const path = routineId
        ? `/workspaces/${encodeURIComponent(workspaceId)}/routines/${encodeURIComponent(routineId)}`
        : `/workspaces/${encodeURIComponent(workspaceId)}/routines`;
    return action(path, { method: routineId ? 'PATCH' : 'POST', body: input });
}

export async function setRoutineEnabled(routineId: string, enabled: boolean): Promise<RoutineResult> {
    return action(`/routines/${encodeURIComponent(routineId)}/enabled`, { method: 'PATCH', body: { enabled } });
}

export async function deleteRoutine(routineId: string): Promise<RoutineResult> {
    return action(`/routines/${encodeURIComponent(routineId)}`, { method: 'DELETE' });
}

export async function runRoutineNow(routineId: string): Promise<RoutineResult> {
    return action(`/routines/${encodeURIComponent(routineId)}/run`, { method: 'POST', body: {} });
}
