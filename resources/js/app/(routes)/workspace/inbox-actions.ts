import { action } from '@/lib/api';

type Result = { ok: true; message?: string } | { ok: false; error: string };

export async function decideApproval(
    itemId: string,
    decision: 'approve' | 'reject',
    options: { edits?: Array<Record<string, string>>; note?: string } = {},
): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/approval`, { method: 'POST', body: { decision, ...options } });
}

export async function answerQuestion(itemId: string, answer: string): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/answer`, { method: 'POST', body: { answer } });
}

export async function skipQuestion(itemId: string): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/skip`, { method: 'POST', body: {} });
}

export async function grantAppAccess(itemId: string): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/access/grant`, { method: 'POST', body: {} });
}

export async function handOffForApp(itemId: string, botId: string): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/access/handoff`, { method: 'POST', body: { botId } });
}

export async function declineAppAccess(itemId: string): Promise<Result> {
    return action(`/inbox/${encodeURIComponent(itemId)}/access/decline`, { method: 'POST', body: {} });
}
