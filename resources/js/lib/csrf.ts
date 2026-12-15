export function csrfHeaders(): Record<string, string> {
    if (typeof document === 'undefined') return {};
    const token = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content;
    return token ? { 'X-CSRF-TOKEN': token } : {};
}
