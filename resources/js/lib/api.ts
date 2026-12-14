export type ActionFailure = { ok: false; error: string; fieldErrors?: Record<string, string> };
export type ActionResult<T extends object = object> = ({ ok: true } & T) | ActionFailure;

function csrfToken() {
    if (typeof document === 'undefined') return '';
    return document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? '';
}

export function csrfHeaders(): Record<string, string> {
    const token = csrfToken();
    return token ? { 'X-CSRF-TOKEN': token } : {};
}

export async function api<T>(
    path: string,
    init: { method?: string; body?: unknown; signal?: AbortSignal } = {},
): Promise<T> {
    const method = (init.method ?? 'GET').toUpperCase();
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (method !== 'GET' && method !== 'HEAD') Object.assign(headers, csrfHeaders());
    if (init.body !== undefined) headers['Content-Type'] = 'application/json';
    const response = await fetch(`/api/browser/v1${path}`, {
        method,
        headers,
        body: init.body === undefined ? undefined : JSON.stringify(init.body),
        credentials: 'same-origin',
        cache: 'no-store',
        signal: init.signal,
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
        throw Object.assign(new Error(failureMessage(payload, response.status)), {
            status: response.status,
            fieldErrors: fieldErrors(payload),
        });
    }
    return payload as T;
}

export async function action<T extends object = object>(
    path: string,
    init: { method?: string; body?: unknown } = {},
): Promise<ActionResult<T>> {
    try {
        const payload = await api<{ ok: true } & T>(path, init);
        return payload;
    } catch (error) {
        return {
            ok: false,
            error: error instanceof Error ? error.message : '请求失败，请重试。',
            ...(error && typeof error === 'object' && 'fieldErrors' in error
                ? { fieldErrors: (error as { fieldErrors?: Record<string, string> }).fieldErrors }
                : {}),
        };
    }
}

export function streamFetch(path: string, init: { method?: string; body?: unknown; signal?: AbortSignal } = {}) {
    const method = (init.method ?? 'POST').toUpperCase();
    const headers: Record<string, string> = {
        Accept: 'text/event-stream',
        'Content-Type': 'application/json',
        ...csrfHeaders(),
    };
    return fetch(`/api/browser/v1${path}`, {
        method,
        headers,
        body: init.body === undefined ? undefined : JSON.stringify(init.body),
        credentials: 'same-origin',
        cache: 'no-store',
        signal: init.signal,
    });
}

function fieldErrors(payload: unknown) {
    if (!payload || typeof payload !== 'object') return undefined;
    const errors = (payload as { errors?: unknown }).errors;
    if (!errors || typeof errors !== 'object') return undefined;
    const result: Record<string, string> = {};
    for (const [field, value] of Object.entries(errors as Record<string, unknown>)) {
        if (Array.isArray(value) && typeof value[0] === 'string') result[field] = value[0];
    }
    return Object.keys(result).length ? result : undefined;
}

function failureMessage(payload: unknown, status: number) {
    if (payload && typeof payload === 'object') {
        const data = payload as { error?: unknown; message?: unknown };
        if (typeof data.error === 'string') return data.error;
        if (typeof data.message === 'string') return data.message;
    }
    return `请求失败（${status}）`;
}
