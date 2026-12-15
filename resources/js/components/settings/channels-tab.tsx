'use client';

import { useState, type FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Check, Loader2, MessageCircle, MessagesSquare, Send, Unplug, type LucideIcon } from 'lucide-react';
import { toast } from 'sonner';
import { useOffice } from '@/components/office/office-provider';
import { Input } from '@/components/ui/input';
import { LoadingLabel, Skeleton } from '@/components/ui/skeleton';
import { inputClass, labelClass } from '@/components/team/form-bits';
import { cn } from '@/lib/utils';
import type { ChannelProvider, ChannelState, ChannelStatus } from '@/lib/office/types';

interface ChannelMeta {
    id: ChannelProvider;
    name: string;
    icon: LucideIcon;
    color: string;
    description: string;
    setup: string;
    urlPlaceholder: string;
    secret?: { label: string; placeholder: string };
}

const CHANNELS: ChannelMeta[] = [
    {
        id: 'wecom',
        name: '企业微信',
        icon: MessagesSquare,
        color: '#2f7cf6',
        description: '将任务进展、审批待办和完成报告推送到企业微信群。',
        setup: '在企业微信群中打开「群设置 → 群机器人 → 添加机器人」，然后复制 Webhook 地址。',
        urlPlaceholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
    },
    {
        id: 'dingtalk',
        name: '钉钉',
        icon: Send,
        color: '#1677ff',
        description: '将任务进展、审批待办和完成报告推送到钉钉群。',
        setup: '在钉钉群中打开「群设置 → 机器人 → 添加自定义机器人」，复制 Webhook 地址；开启加签时同时填写 SEC 密钥。',
        urlPlaceholder: 'https://oapi.dingtalk.com/robot/send?access_token=...',
        secret: { label: '加签密钥（可选）', placeholder: 'SEC...' },
    },
    {
        id: 'feishu',
        name: '飞书',
        icon: MessageCircle,
        color: '#3370ff',
        description: '将任务进展、审批待办和完成报告推送到飞书群。',
        setup: '在飞书群中打开「群设置 → 群机器人 → 添加自定义机器人」，复制 Webhook 地址；开启签名校验时同时填写签名密钥。',
        urlPlaceholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
        secret: { label: '签名密钥（可选）', placeholder: '复制飞书机器人的签名密钥' },
    },
];

/** Settings → Channels: push task reports and waiting-on-me reminders to Chinese group robots. */
export function ChannelsTab() {
    const { snapshot } = useOffice();
    const workspaceId = snapshot.workspace.id;
    const data = usePage<{ channels?: ChannelStatus }>().props.channels;

    if (!data) {
        return (
            <div className="flex flex-col gap-4 px-6 py-5" aria-busy="true">
                <LoadingLabel>正在加载渠道…</LoadingLabel>
                <div className="flex flex-col gap-2">
                    <Skeleton className="h-5 w-28" />
                    <Skeleton className="h-3 w-full" />
                    <Skeleton className="h-3 w-3/4" />
                </div>
                {[0, 1, 2].map((i) => (
                    <div key={i} className="flex items-center gap-3 rounded-[12px] border-2 border-ink/15 p-4">
                        <Skeleton className="size-10 shrink-0 rounded-[10px]" />
                        <span className="flex flex-1 flex-col gap-1.5">
                            <Skeleton className="h-4 w-24" />
                            <Skeleton className="h-3 w-2/3" />
                        </span>
                        <Skeleton className="h-8 w-24 rounded-full" />
                    </div>
                ))}
            </div>
        );
    }
    return (
        <div className="flex min-h-0 flex-col gap-4 overflow-y-auto px-4 py-5 sm:px-6">
            <div>
                <h3 className="text-[17px] font-extrabold">渠道</h3>
                <p className="text-[13px] leading-snug text-ink-muted">
                    将任务进展、审批待办、提问和完成报告推送到企业微信、钉钉或飞书群。无需公网回调地址，配置后可直接发送测试消息。
                </p>
            </div>
            <div className="flex flex-col gap-3">
                {CHANNELS.map((channel) => (
                    <ChannelCard
                        key={channel.id}
                        meta={channel}
                        status={data.channels[channel.id]}
                        workspaceId={workspaceId}
                    />
                ))}
            </div>
        </div>
    );
}

function ChannelCard({ meta, status, workspaceId }: { meta: ChannelMeta; status: ChannelState; workspaceId: string }) {
    const Icon = meta.icon;
    const [editing, setEditing] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const form = useForm({ webhookUrl: '', signingSecret: '', name: '' });
    const pending = form.processing;
    const [testing, setTesting] = useState(false);
    const [unlinking, setUnlinking] = useState(false);

    const closeForm = () => {
        setEditing(false);
        setError(null);
        form.reset();
        form.clearErrors();
    };

    const submit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        setError(null);
        form.transform((data) => ({
            webhookUrl: data.webhookUrl.trim(),
            signingSecret: data.signingSecret.trim(),
            name: data.name.trim(),
        }));
        form.put(`/workspace/${workspaceId}/channels/${meta.id}`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                toast.success(`${meta.name}已连接，测试消息已发送`);
                closeForm();
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                setError(first ? String(first) : `${meta.name}连接失败，请重试。`);
            },
        });
    };

    const test = () => {
        setError(null);
        setTesting(true);
        router.post(
            `/workspace/${workspaceId}/channels/${meta.id}/test`,
            {},
            {
                preserveState: true,
                preserveScroll: true,
                onSuccess: () => toast.success(`${meta.name}测试消息已发送`),
                onError: (errors) => {
                    const first = Object.values(errors)[0];
                    setError(first ? String(first) : `${meta.name}测试失败，请重试。`);
                },
                onFinish: () => setTesting(false),
            },
        );
    };

    const unlink = () => {
        setError(null);
        setUnlinking(true);
        router.delete(`/workspace/${workspaceId}/channels/${meta.id}`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                toast.success(`${meta.name}已断开`);
                closeForm();
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                setError(first ? String(first) : `${meta.name}断开失败，请重试。`);
            },
            onFinish: () => setUnlinking(false),
        });
    };

    return (
        <section
            className={cn(
                'flex flex-col gap-3 rounded-[14px] border-2 bg-field p-4 transition-colors',
                status.connected ? 'border-ink/70' : 'border-ink/20',
            )}
        >
            <div className="flex flex-wrap items-start gap-3">
                <span className="grid size-10 shrink-0 place-items-center rounded-[10px] border border-hairline bg-white">
                    <Icon className="size-5" style={{ color: meta.color }} strokeWidth={2.3} />
                </span>
                <div className="min-w-[180px] flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <h4 className="text-[15px] font-extrabold text-ink">{meta.name}</h4>
                        {status.connected ? (
                            <span className="inline-flex items-center gap-1 rounded-full bg-ok-bg px-2 py-0.5 font-mono text-[11px] text-status-working">
                                <Check className="size-3" strokeWidth={3} /> 已连接
                            </span>
                        ) : (
                            <span className="rounded-full bg-panel-sunken px-2 py-0.5 font-mono text-[11px] text-ink-muted">
                                未连接
                            </span>
                        )}
                        {status.connected && status.name && (
                            <span className="max-w-full truncate font-mono text-[11.5px] text-ink-muted">
                                · {status.name}
                            </span>
                        )}
                    </div>
                    <p className="mt-1.5 text-[12.5px] leading-snug text-ink/75">{meta.description}</p>
                    <p className="mt-1 text-[12px] leading-snug text-ink-muted">{meta.setup}</p>
                </div>
                {!editing && (
                    <div className="ml-auto flex flex-wrap items-center gap-1.5">
                        {status.connected ? (
                            <>
                                <button type="button" disabled={testing || pending} onClick={test} className="fn-pill">
                                    {testing ? (
                                        <Loader2 className="size-3.5 animate-spin" />
                                    ) : (
                                        <Send className="size-3.5" />
                                    )}
                                    发送测试
                                </button>
                                <button
                                    type="button"
                                    disabled={pending || unlinking}
                                    onClick={() => {
                                        setError(null);
                                        setEditing(true);
                                    }}
                                    className="fn-pill"
                                >
                                    更换配置
                                </button>
                                <button
                                    type="button"
                                    disabled={pending}
                                    onClick={unlink}
                                    className="fn-pill text-[#b5473f]"
                                >
                                    {unlinking ? (
                                        <Loader2 className="size-3.5 animate-spin" />
                                    ) : (
                                        <Unplug className="size-3.5" />
                                    )}
                                    断开
                                </button>
                            </>
                        ) : (
                            <button
                                type="button"
                                onClick={() => {
                                    setError(null);
                                    setEditing(true);
                                }}
                                className="fn-pill border-ink bg-ink text-panel hover:bg-ink/85"
                            >
                                配置并连接
                            </button>
                        )}
                    </div>
                )}
            </div>

            {error && (
                <p
                    role="alert"
                    className="rounded-[10px] border border-[#b5473f]/50 bg-danger-bg px-3 py-2 text-[12.5px] leading-snug text-ink"
                >
                    {error}
                </p>
            )}

            {editing && (
                <form onSubmit={submit} className="flex flex-col gap-3 border-t border-hairline pt-3">
                    <label className="flex flex-col gap-1.5">
                        <span className={labelClass}>Webhook 地址</span>
                        <Input
                            type="url"
                            value={form.data.webhookUrl}
                            onChange={(e) => form.setData('webhookUrl', e.target.value)}
                            placeholder={meta.urlPlaceholder}
                            autoComplete="off"
                            spellCheck={false}
                            required
                            className={inputClass}
                        />
                    </label>
                    {meta.secret && (
                        <label className="flex flex-col gap-1.5">
                            <span className={labelClass}>{meta.secret.label}</span>
                            <Input
                                type="text"
                                value={form.data.signingSecret}
                                onChange={(e) => form.setData('signingSecret', e.target.value)}
                                placeholder={meta.secret.placeholder}
                                autoComplete="off"
                                className={cn(inputClass, 'secret-input')}
                            />
                        </label>
                    )}
                    <label className="flex flex-col gap-1.5">
                        <span className={labelClass}>群名称（可选）</span>
                        <Input
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            maxLength={80}
                            placeholder="例如：研发通知群"
                            className={inputClass}
                        />
                    </label>
                    <div className="flex flex-wrap items-center gap-2">
                        <button
                            type="submit"
                            disabled={pending}
                            className="fn-pill border-ink bg-ink px-3 text-panel hover:bg-ink/85 disabled:opacity-50"
                        >
                            {pending ? <Loader2 className="size-3.5 animate-spin" /> : null} 保存并发送测试
                        </button>
                        <button type="button" disabled={pending} onClick={closeForm} className="fn-pill">
                            取消
                        </button>
                    </div>
                </form>
            )}
        </section>
    );
}
