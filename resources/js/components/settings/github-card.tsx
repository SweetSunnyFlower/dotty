'use client';

import { useState, type FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Check, ExternalLink, Loader2, Unplug } from 'lucide-react';
import { toast } from 'sonner';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { inputClass, labelClass } from '@/components/team/form-bits';
import { cn } from '@/lib/utils';
import type { GitHubStatus } from '@/lib/office/types';

const LOGO = 'https://logos.composio.dev/api/github';

/** Settings → GitHub: save the workspace's GitHub App, then install it and choose repositories. */
export function GitHubCard({ workspaceId }: { workspaceId: string }) {
    const data = usePage<{ github?: GitHubStatus }>().props.github;
    const form = useForm({
        appId: '',
        slug: '',
        privateKey: '',
        clientId: '',
        clientSecret: '',
        webhookSecret: '',
    });
    const [actionPending, setActionPending] = useState(false);
    const pending = form.processing || actionPending;
    const [confirm, setConfirm] = useState(false);
    const [editing, setEditing] = useState(false);
    const [clearConfirm, setClearConfirm] = useState(false);
    const [formError, setFormError] = useState<string | null>(null);
    const app = data?.app;
    const configured = Boolean(data?.configured);
    const link = data?.link;
    const connected = link?.status === 'active';
    const installHref = `/api/github/install?workspace=${workspaceId}`;

    const openEditor = () => {
        form.setData({
            appId: app?.appId ?? '',
            slug: app?.slug ?? '',
            clientId: app?.clientId ?? '',
            privateKey: '',
            clientSecret: '',
            webhookSecret: '',
        });
        form.clearErrors();
        setFormError(null);
        setClearConfirm(false);
        setEditing(true);
    };

    const closeEditor = () => {
        setEditing(false);
        setClearConfirm(false);
        setFormError(null);
        form.reset();
        form.clearErrors();
    };

    const save = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        setFormError(null);
        form.transform((values) => ({
            appId: values.appId.trim(),
            slug: values.slug.trim(),
            privateKey: values.privateKey.trim(),
            clientId: values.clientId.trim(),
            clientSecret: values.clientSecret.trim(),
            webhookSecret: values.webhookSecret.trim(),
        }));
        form.put(`/workspace/${workspaceId}/github/config`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                toast.success('GitHub App 配置已保存');
                closeEditor();
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                setFormError(first ? String(first) : 'GitHub App 配置保存失败，请重试。');
            },
        });
    };

    const clearConfig = () => {
        setFormError(null);
        setActionPending(true);
        router.delete(`/workspace/${workspaceId}/github/config`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                toast.success('GitHub App 配置已清除');
                closeEditor();
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                setFormError(first ? String(first) : '清除配置失败，请重试。');
            },
            onFinish: () => setActionPending(false),
        });
    };

    const unlink = () => {
        setActionPending(true);
        router.delete(`/workspace/${workspaceId}/github`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                toast.success('GitHub 已断开', {
                    description: '仓库授权已断开，GitHub App 配置仍保留。',
                });
                setConfirm(false);
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                toast.error('断开 GitHub 失败', { description: first ? String(first) : '请稍后重试。' });
            },
            onFinish: () => setActionPending(false),
        });
    };

    if (!data) {
        return (
            <li className="flex items-center gap-2 rounded-[14px] border-2 border-ink/20 bg-field p-4 sm:col-span-2">
                <Loader2 className="size-4 animate-spin text-ink-muted" /> 正在加载 GitHub 状态…
            </li>
        );
    }
    const statusLine = !data
        ? '正在检查…'
        : !configured
          ? '尚未配置'
          : !link
            ? `已配置 App${app?.slug ? ` · ${app.slug}` : ''}，等待连接仓库`
            : !connected
              ? '需要重新连接'
              : [
                    `已连接${link.account ? ` · ${link.account}` : ''}`,
                    link.repoCount !== null ? `${link.repoCount} 个仓库` : null,
                ]
                    .filter(Boolean)
                    .join(' · ');

    return (
        <li
            className={cn(
                'flex flex-col gap-3 rounded-[14px] border-2 bg-field p-4 sm:col-span-2',
                connected ? 'border-ink/70' : configured ? 'border-ink/40' : 'border-ink/20',
            )}
        >
            <div className="flex flex-wrap items-start gap-3">
                <span className="grid size-10 shrink-0 place-items-center overflow-hidden rounded-[10px] border border-hairline bg-white">
                    <img src={LOGO} alt="" className="size-6 object-contain" loading="lazy" />
                </span>
                <div className="min-w-[180px] flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <h4 className="text-[15px] font-extrabold text-ink">GitHub App</h4>
                        {configured ? (
                            <span className="inline-flex items-center gap-1 rounded-full bg-ok-bg px-2 py-0.5 font-mono text-[11px] text-status-working">
                                <Check className="size-3" strokeWidth={3} /> 已配置
                            </span>
                        ) : (
                            <span className="rounded-full bg-panel-sunken px-2 py-0.5 font-mono text-[11px] text-ink-muted">
                                未配置
                            </span>
                        )}
                    </div>
                    <p
                        className={cn(
                            'mt-1 flex items-center gap-1 font-mono text-[11.5px]',
                            connected ? 'text-status-working' : link ? 'text-[#b5473f]' : 'text-ink-muted',
                        )}
                    >
                        {connected ? <Check className="size-3 shrink-0" strokeWidth={3} /> : null} {statusLine}
                    </p>
                    <p className="mt-1.5 text-[12.5px] leading-snug text-ink/75">
                        保存 GitHub App 的 App ID、私钥和 OAuth 参数后，再连接安装并选择仓库。
                    </p>
                </div>
                {!editing && (
                    <div className="ml-auto flex flex-wrap items-center gap-1.5">
                        {pending ? (
                            <Loader2 className="size-4 animate-spin text-ink-muted" />
                        ) : !configured ? (
                            <button
                                type="button"
                                onClick={openEditor}
                                className="fn-pill border-ink bg-ink px-3 text-panel hover:bg-ink/85"
                            >
                                配置 GitHub App
                            </button>
                        ) : connected ? (
                            <>
                                <a
                                    href={link.manageUrl}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="fn-pill px-2.5"
                                >
                                    <ExternalLink className="size-3.5" /> 选择仓库
                                </a>
                                <button type="button" onClick={openEditor} className="fn-pill px-2.5">
                                    修改配置
                                </button>
                                {!confirm && (
                                    <button
                                        type="button"
                                        onClick={() => setConfirm(true)}
                                        className="fn-pill px-2.5"
                                        aria-label="断开 GitHub"
                                    >
                                        <Unplug className="size-3.5" />
                                    </button>
                                )}
                            </>
                        ) : (
                            <>
                                <a
                                    href={installHref}
                                    className="fn-sticker h-8 bg-[#1d6ff4] px-3 text-[13px] text-white"
                                >
                                    {link ? '重新连接' : '连接 GitHub'}
                                </a>
                                <button type="button" onClick={openEditor} className="fn-pill">
                                    修改配置
                                </button>
                            </>
                        )}
                    </div>
                )}
            </div>

            {confirm && connected ? (
                <div className="flex flex-wrap items-center gap-2 rounded-[10px] border border-[#b5473f]/30 bg-danger-bg/60 px-3 py-2 text-[12.5px] leading-snug">
                    <span className="min-w-[12rem] flex-1">
                        确定断开 GitHub？Bot 将无法继续读取仓库、Issue 和 Pull Request。
                    </span>
                    <button
                        type="button"
                        onClick={unlink}
                        disabled={pending}
                        className="fn-pill border-[#b5473f] bg-[#dd6d62] px-2.5 text-white"
                    >
                        {pending ? <Loader2 className="size-3.5 animate-spin" /> : '确认断开'}
                    </button>
                    <button type="button" onClick={() => setConfirm(false)} className="fn-pill px-2.5">
                        保留
                    </button>
                </div>
            ) : null}

            {connected && link.repos?.length ? (
                <p className="truncate font-mono text-[11.5px] text-ink-muted">
                    {link.repos.join(' · ')}
                    {link.repoCount && link.repoCount > link.repos.length
                        ? ` · 另有 ${link.repoCount - link.repos.length} 个`
                        : ''}
                </p>
            ) : connected && link.repoCount === 0 ? (
                <p className="text-[12.5px] text-ink/75">还没有选择仓库，请点击“选择仓库”授权给 Dotty。</p>
            ) : null}

            {editing && (
                <form onSubmit={save} className="flex flex-col gap-3 border-t border-hairline pt-3">
                    <p className="rounded-[10px] bg-panel-sunken px-3 py-2 text-[12px] leading-snug text-ink/80">
                        在 GitHub App 设置中把 Webhook URL 设为{' '}
                        <code className="rounded bg-white px-1 font-mono text-[11px] break-all">
                            https://你的域名/api/webhooks/github
                        </code>
                        ，并保存 Webhook Secret 与 Private key。
                    </p>
                    {formError && (
                        <p
                            role="alert"
                            className="rounded-[10px] border border-[#b5473f]/50 bg-danger-bg px-3 py-2 text-[12.5px] leading-snug text-ink"
                        >
                            {formError}
                        </p>
                    )}
                    <div className="grid gap-3 sm:grid-cols-2">
                        <label className="flex flex-col gap-1.5">
                            <span className={labelClass}>App ID</span>
                            <Input
                                value={form.data.appId}
                                onChange={(e) => form.setData('appId', e.target.value)}
                                inputMode="numeric"
                                placeholder="例如：1234567"
                                autoComplete="off"
                                required
                                className={inputClass}
                            />
                        </label>
                        <label className="flex flex-col gap-1.5">
                            <span className={labelClass}>App slug</span>
                            <Input
                                value={form.data.slug}
                                onChange={(e) => form.setData('slug', e.target.value)}
                                placeholder="例如：dotty-local"
                                autoComplete="off"
                                spellCheck={false}
                                required
                                className={inputClass}
                            />
                        </label>
                        <label className="flex flex-col gap-1.5">
                            <span className={labelClass}>Client ID</span>
                            <Input
                                value={form.data.clientId}
                                onChange={(e) => form.setData('clientId', e.target.value)}
                                placeholder="例如：Iv1.0123456789abcdef"
                                autoComplete="off"
                                spellCheck={false}
                                required
                                className={inputClass}
                            />
                        </label>
                        <label className="flex flex-col gap-1.5">
                            <span className={labelClass}>
                                Client Secret
                                {app?.hasClientSecret && (
                                    <span className="text-ink-muted/75">（已保存，留空保持不变）</span>
                                )}
                            </span>
                            <Input
                                type="text"
                                value={form.data.clientSecret}
                                onChange={(e) => form.setData('clientSecret', e.target.value)}
                                placeholder={app?.hasClientSecret ? '留空保持不变' : 'GitHub App 的 Client Secret'}
                                autoComplete="off"
                                required={!app?.hasClientSecret}
                                className={cn(inputClass, 'secret-input')}
                            />
                        </label>
                        <label className="flex flex-col gap-1.5 sm:col-span-2">
                            <span className={labelClass}>
                                Webhook Secret
                                {app?.hasWebhookSecret && (
                                    <span className="text-ink-muted/75">（已保存，留空保持不变）</span>
                                )}
                            </span>
                            <Input
                                type="text"
                                value={form.data.webhookSecret}
                                onChange={(e) => form.setData('webhookSecret', e.target.value)}
                                placeholder={
                                    app?.hasWebhookSecret ? '留空保持不变' : '与 GitHub App 的 Webhook Secret 一致'
                                }
                                autoComplete="off"
                                required={!app?.hasWebhookSecret}
                                className={cn(inputClass, 'secret-input')}
                            />
                        </label>
                        <label className="flex flex-col gap-1.5 sm:col-span-2">
                            <span className={labelClass}>
                                Private key（PEM）
                                {app?.hasPrivateKey && (
                                    <span className="text-ink-muted/75">（已保存，留空保持不变）</span>
                                )}
                            </span>
                            <Textarea
                                value={form.data.privateKey}
                                onChange={(e) => form.setData('privateKey', e.target.value)}
                                rows={5}
                                placeholder={
                                    app?.hasPrivateKey
                                        ? '已保存私钥，留空保持不变'
                                        : '-----BEGIN RSA PRIVATE KEY-----\n...\n-----END RSA PRIVATE KEY-----'
                                }
                                autoComplete="off"
                                spellCheck={false}
                                required={!app?.hasPrivateKey}
                                className="min-h-32 rounded-[10px] border-2 border-ink/70 bg-field font-mono text-[12px] leading-snug"
                            />
                        </label>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        <button
                            type="submit"
                            disabled={pending}
                            className="fn-pill border-ink bg-ink px-3 text-panel hover:bg-ink/85 disabled:opacity-50"
                        >
                            {pending ? <Loader2 className="size-3.5 animate-spin" /> : null} 保存配置
                        </button>
                        <button type="button" disabled={pending} onClick={closeEditor} className="fn-pill">
                            取消
                        </button>
                        {configured && !clearConfirm ? (
                            <button
                                type="button"
                                disabled={pending}
                                onClick={() => setClearConfirm(true)}
                                className="fn-pill ml-auto text-[#b5473f]"
                            >
                                清除配置
                            </button>
                        ) : null}
                    </div>
                    {clearConfirm ? (
                        <div className="flex flex-wrap items-center gap-2 rounded-[10px] border border-[#b5473f]/30 bg-danger-bg/60 px-3 py-2 text-[12.5px] leading-snug">
                            <span className="min-w-[12rem] flex-1">
                                确定清除已保存的 GitHub App 配置？当前仓库连接也会断开。
                            </span>
                            <button
                                type="button"
                                disabled={pending}
                                onClick={clearConfig}
                                className="fn-pill border-[#b5473f] bg-[#dd6d62] px-2.5 text-white"
                            >
                                {pending ? <Loader2 className="size-3.5 animate-spin" /> : '确认清除'}
                            </button>
                            <button type="button" onClick={() => setClearConfirm(false)} className="fn-pill">
                                保留
                            </button>
                        </div>
                    ) : null}
                </form>
            )}
        </li>
    );
}
