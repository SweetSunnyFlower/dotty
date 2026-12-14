/** Composio is intentionally not part of the Laravel Go migration. */
export async function connectToolkit(
    _workspaceId: string,
    _slug: string,
): Promise<{ ok: true; redirectUrl: string } | { ok: false; error: string }> {
    return { ok: false as const, error: 'Composio 连接器未迁移，请使用内置能力或 GitHub App。' };
}
