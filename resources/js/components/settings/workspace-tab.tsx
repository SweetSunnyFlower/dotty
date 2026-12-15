'use client';

import { useEffect, useMemo, useState } from 'react';
import { useForm, usePage } from '@inertiajs/react';
import { Loader2, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { useOffice } from '@/components/office/office-provider';
import { Input } from '@/components/ui/input';
import { inputClass, labelClass } from '@/components/team/form-bits';
import { cn } from '@/lib/utils';
import { LoadingLabel, Skeleton } from '@/components/ui/skeleton';
import type { WorkspaceSettings } from '@/lib/office/types';
import { SeasonPicker } from './season-picker';

const money = (cents: number) => `$${(cents / 100).toFixed(2)}`;

function timeZones(): string[] {
    try {
        return Intl.supportedValuesOf('timeZone');
    } catch {
        return ['UTC'];
    }
}

/** Settings → Workspace: name and icon, daily limits with today's usage, timezone, delete. */
export function WorkspaceTab() {
    const { snapshot } = useOffice();
    const workspaceId = snapshot.workspace.id;
    const settings = usePage<{ workspaceSettings?: WorkspaceSettings }>().props.workspaceSettings;

    if (!settings) {
        return (
            <div className="flex flex-col gap-6 px-6 py-5" aria-busy="true">
                <LoadingLabel>正在加载工作空间…</LoadingLabel>
                <div className="flex flex-col gap-2">
                    <Skeleton className="h-5 w-32" />
                    <Skeleton className="h-3 w-2/3" />
                </div>
                <div className="grid grid-cols-[88px_minmax(0,1fr)] gap-3">
                    <Skeleton className="h-10 rounded-[10px]" />
                    <Skeleton className="h-10 rounded-[10px]" />
                </div>
                {[0, 1, 2].map((i) => (
                    <div key={i} className="flex gap-4 rounded-[12px] border-2 border-ink/15 p-3">
                        <Skeleton className="h-10 w-[150px] shrink-0 rounded-[10px]" />
                        <div className="flex flex-1 flex-col justify-end gap-2">
                            <Skeleton className="h-3 w-4/5" />
                            <Skeleton className="h-2 w-full rounded-full" />
                        </div>
                    </div>
                ))}
            </div>
        );
    }
    return <WorkspaceForm key={workspaceId} workspaceId={workspaceId} settings={settings} />;
}

function WorkspaceForm({ workspaceId, settings }: { workspaceId: string; settings: WorkspaceSettings }) {
    const { setSeasonPreview } = useOffice();
    const initial = useMemo(
        () => ({
            name: settings.name,
            icon: settings.icon,
            season: settings.season,
            dailySpendCap: (settings.dailySpendCapCents / 100).toFixed(2),
            dailyEngineeringCap: (settings.dailyEngineeringCapCents / 100).toFixed(2),
            dailyTaskCap: String(settings.dailyTaskCap),
            timezone: settings.timezone,
        }),
        [settings],
    );
    const form = useForm({ ...initial });
    const pending = form.processing;
    const dirty = (Object.keys(form.data) as Array<keyof typeof form.data>).some(
        (key) => form.data[key] !== initial[key],
    );
    const allErrors = form.errors as Record<string, unknown>;
    const formError = [
        allErrors.form,
        form.errors.name,
        form.errors.icon,
        form.errors.season,
        form.errors.dailySpendCap,
        form.errors.dailyEngineeringCap,
        form.errors.dailyTaskCap,
        form.errors.timezone,
    ].find(Boolean) as string | undefined;
    const zones = useMemo(() => timeZones(), []);
    const set =
        (key: 'name' | 'icon' | 'dailySpendCap' | 'dailyEngineeringCap' | 'dailyTaskCap' | 'timezone') =>
        (e: React.ChangeEvent<HTMLInputElement>) =>
            form.setData(key, e.target.value);

    useEffect(() => {
        form.setDefaults(initial);
        form.setData({ ...initial });
        setSeasonPreview(null);
        return () => setSeasonPreview(null);
        // The server settings prop is the source of truth after every save.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [initial, setSeasonPreview]);

    const save = (e: React.FormEvent) => {
        e.preventDefault();
        form.patch(`/workspace/${workspaceId}/settings`, {
            preserveState: true,
            preserveScroll: true,
            onSuccess: () => {
                setSeasonPreview(null);
                toast.success('工作空间已保存');
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                if (first) toast.error('保存失败', { description: String(first) });
            },
        });
    };

    const { today } = settings;
    return (
        <div className="flex flex-col gap-6 px-6 py-5">
            <div>
                <h3 className="text-[17px] font-extrabold">工作空间</h3>
                <p className="text-[13px] text-ink-muted">
                    设置名称、季节主题、每日额度和时区。每日额度按你的时区在午夜重置。
                </p>
            </div>

            <form onSubmit={save} className="flex flex-col gap-6">
                <section className="grid grid-cols-[88px_minmax(0,1fr)] gap-3">
                    <label className="flex flex-col gap-1.5">
                        <span className={labelClass}>图标</span>
                        <Input
                            value={form.data.icon}
                            onChange={set('icon')}
                            maxLength={16}
                            aria-label="工作空间图标"
                            className={cn(inputClass, 'text-center text-[18px]')}
                        />
                    </label>
                    <label className="flex flex-col gap-1.5">
                        <span className={labelClass}>名称</span>
                        <Input value={form.data.name} onChange={set('name')} maxLength={60} className={inputClass} />
                    </label>
                </section>

                <section className="flex flex-col gap-3">
                    <div>
                        <h4 className="text-[14px] font-bold">季节主题</h4>
                        <p className="mt-0.5 text-[12.5px] text-ink-muted">
                            为这个工作空间选择一个季节。点击后会立即预览，保存后生效。
                        </p>
                    </div>
                    <SeasonPicker
                        value={form.data.season}
                        onChange={(season) => {
                            form.setData('season', season);
                            setSeasonPreview(season);
                        }}
                    />
                </section>

                <section className="flex flex-col gap-3">
                    <h4 className="text-[14px] font-bold">每日额度</h4>
                    <Limit
                        label="费用上限"
                        hint="聊天、Bot 后台任务和例行任务的总花费。达到上限后，新的 AI 请求会暂停到第二天。"
                        prefix="$"
                        value={form.data.dailySpendCap}
                        onChange={set('dailySpendCap')}
                        used={today.spentCents}
                        cap={Math.round(Number(form.data.dailySpendCap) * 100)}
                        usedLabel={money(today.spentCents)}
                    />
                    <Limit
                        label="工程上限"
                        hint={`沙箱代码运行费用，单独计算。每次代码运行最多使用 ${money(settings.perRunCapCents)}。`}
                        prefix="$"
                        value={form.data.dailyEngineeringCap}
                        onChange={set('dailyEngineeringCap')}
                        used={today.engineeringCents}
                        cap={Math.round(Number(form.data.dailyEngineeringCap) * 100)}
                        usedLabel={money(today.engineeringCents)}
                    />
                    <Limit
                        label="任务上限"
                        hint="每天可创建的任务数，包括 Bot 互相分派和例行任务产生的任务。"
                        value={form.data.dailyTaskCap}
                        onChange={set('dailyTaskCap')}
                        used={today.tasks}
                        cap={Number(form.data.dailyTaskCap)}
                        usedLabel={`${today.tasks} 个任务`}
                        step={1}
                    />
                </section>

                <label className="flex flex-col gap-1.5">
                    <span className={labelClass}>你的时区</span>
                    <Input
                        value={form.data.timezone}
                        onChange={set('timezone')}
                        list="workspace-tz-list"
                        className={cn(inputClass, 'max-w-[320px]')}
                    />
                    <datalist id="workspace-tz-list">
                        {zones.map((z) => (
                            <option key={z} value={z} />
                        ))}
                    </datalist>
                    <span className="text-[12.5px] text-ink-muted">用于新建例行任务和 Bot 提到的具体时间。</span>
                </label>

                {formError && (
                    <p
                        role="alert"
                        className="rounded-[10px] border-2 border-[#b5473f]/60 bg-danger-bg px-3 py-2 text-[13px]"
                    >
                        {formError}
                    </p>
                )}

                <div className="flex flex-wrap items-center gap-2">
                    <button
                        type="submit"
                        disabled={!dirty || pending}
                        className="fn-pill border-ink bg-ink px-4 text-panel hover:bg-ink/85 disabled:opacity-50"
                    >
                        {pending ? <Loader2 className="size-3.5 animate-spin" /> : null} 保存修改
                    </button>
                    {dirty && !pending ? (
                        <button
                            type="button"
                            onClick={() => {
                                form.setData({ ...initial });
                                setSeasonPreview(null);
                            }}
                            className="fn-pill px-3"
                        >
                            撤销
                        </button>
                    ) : null}
                </div>
            </form>

            <DangerZone workspaceId={workspaceId} name={settings.name} />
        </div>
    );
}

function Limit({
    label,
    hint,
    prefix,
    value,
    onChange,
    used,
    cap,
    usedLabel,
    step = 0.5,
}: {
    label: string;
    hint: string;
    prefix?: string;
    value: string;
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => void;
    used: number;
    cap: number;
    usedLabel: string;
    step?: number;
}) {
    const ratio = cap > 0 ? Math.min(1, used / cap) : used > 0 ? 1 : 0;
    const full = cap <= used;
    return (
        <div className="grid gap-x-4 gap-y-1.5 rounded-[12px] border-2 border-ink/20 bg-field p-3 sm:grid-cols-[150px_minmax(0,1fr)]">
            <label className="flex flex-col gap-1.5">
                <span className={labelClass}>{label}</span>
                <span className="relative">
                    {prefix ? (
                        <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[14.5px] text-ink-muted">
                            {prefix}
                        </span>
                    ) : null}
                    <Input
                        type="number"
                        inputMode="decimal"
                        min={0}
                        max={1000}
                        step={step}
                        value={value}
                        onChange={onChange}
                        className={cn(inputClass, prefix && 'pl-6')}
                    />
                </span>
            </label>
            <div className="flex min-w-0 flex-col justify-end gap-1.5">
                <p className="text-[12.5px] text-ink/75">{hint}</p>
                <div className="flex items-center gap-2">
                    <span
                        className="h-2 flex-1 overflow-hidden rounded-full bg-ink/10"
                        role="meter"
                        aria-label={`${label}今日已用`}
                        aria-valuemin={0}
                        aria-valuemax={Math.max(cap, 0)}
                        aria-valuenow={used}
                    >
                        <span
                            className={cn('block h-full rounded-full', full ? 'bg-[#dd6d62]' : 'bg-ink/70')}
                            style={{ width: `${ratio * 100}%` }}
                        />
                    </span>
                    <span
                        className={cn('shrink-0 font-mono text-[11.5px]', full ? 'text-[#b5473f]' : 'text-ink-muted')}
                    >
                        今日 {usedLabel}
                        {full ? ' · 已达上限' : ''}
                    </span>
                </div>
            </div>
        </div>
    );
}

function DangerZone({ workspaceId, name }: { workspaceId: string; name: string }) {
    const { closeSettings } = useOffice();
    const [open, setOpen] = useState(false);
    const form = useForm({ confirmName: '' });
    const pending = form.processing;
    const remove = () => {
        form.delete(`/workspace/${workspaceId}`, {
            preserveScroll: true,
            onSuccess: () => {
                toast.success(`${name} 已删除`);
                closeSettings();
            },
            onError: (errors) => {
                const first = Object.values(errors)[0];
                if (first) toast.error('删除失败', { description: String(first) });
            },
        });
    };

    return (
        <section className="flex flex-col gap-2 rounded-[12px] border-2 border-[#dd6d62]/60 p-3">
            <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                    <h4 className="text-[14px] font-bold">删除工作空间</h4>
                    <p className="text-[12.5px] text-ink/75">
                        会删除其中的 Bot、任务、聊天、例行任务和连接，且无法恢复。
                    </p>
                </div>
                {!open ? (
                    <button
                        type="button"
                        onClick={() => setOpen(true)}
                        className="fn-pill shrink-0 px-3 text-[#b5473f]"
                    >
                        <Trash2 className="size-3.5" /> 删除…
                    </button>
                ) : null}
            </div>
            {open ? (
                <div className="flex flex-wrap items-center gap-2">
                    <Input
                        value={form.data.confirmName}
                        onChange={(e) => form.setData('confirmName', e.target.value)}
                        placeholder={`输入“${name}”以确认`}
                        aria-label="输入工作空间名称确认"
                        className={cn(inputClass, 'max-w-[280px] min-w-[200px] flex-1')}
                        autoFocus
                    />
                    <button
                        type="button"
                        onClick={remove}
                        disabled={pending || form.data.confirmName.trim() !== name}
                        className="fn-pill border-[#b5473f] bg-[#dd6d62] px-3 text-white disabled:opacity-50"
                    >
                        {pending ? <Loader2 className="size-3.5 animate-spin" /> : null} 永久删除
                    </button>
                    <button
                        type="button"
                        onClick={() => {
                            setOpen(false);
                            form.reset();
                            form.clearErrors();
                        }}
                        className="fn-pill px-3"
                    >
                        保留
                    </button>
                </div>
            ) : null}
        </section>
    );
}
