'use client';

import { Activity, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { Building2, GitBranch, MessagesSquare, X } from 'lucide-react';
import { useOffice } from '@/components/office/office-provider';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ChannelsTab } from './channels-tab';
import { GitHubCard } from './github-card';
import { WorkspaceTab } from './workspace-tab';

type Tab = 'workspace' | 'github' | 'channels';

const TABS: Array<{ id: Tab; label: string; icon: typeof Building2 }> = [
    { id: 'workspace', label: '工作空间', icon: Building2 },
    { id: 'github', label: 'GitHub', icon: GitBranch },
    { id: 'channels', label: '渠道', icon: MessagesSquare },
];

function useMediaQuery(query: string) {
    return useSyncExternalStore(
        (onChange) => {
            const media = window.matchMedia(query);
            media.addEventListener('change', onChange);
            return () => media.removeEventListener('change', onChange);
        },
        () => window.matchMedia(query).matches,
        () => true,
    );
}

export function SettingsDialog() {
    const { settingsTab, closeSettings, canEdit, snapshot, setSeasonPreview } = useOffice();
    const open = settingsTab !== null && canEdit;
    const [everOpened, setEverOpened] = useState(false);
    const [tab, setTab] = useState<Tab>('workspace');
    const panelRef = useRef<HTMLDivElement>(null);
    const desktop = useMediaQuery('(min-width: 640px)');

    if (open && !everOpened) setEverOpened(true);
    if (settingsTab && settingsTab !== 'connectors' && settingsTab !== tab && settingsTab !== 'workspace')
        setTab(settingsTab);
    if (settingsTab === 'connectors' && tab !== 'github') setTab('github');

    useEffect(() => {
        if (!open) return;
        const onKey = (event: KeyboardEvent) => {
            if (event.key === 'Escape') closeSettings();
        };
        window.addEventListener('keydown', onKey);
        panelRef.current?.focus();
        return () => window.removeEventListener('keydown', onKey);
    }, [closeSettings, open]);

    if (!everOpened || !canEdit) return null;

    return (
        <Activity mode={open ? 'visible' : 'hidden'} name="settings">
            <div className="fixed inset-0 z-50 grid place-items-center p-3">
                <div
                    className="animate-in fade-in absolute inset-0 bg-[#1f1a12]/40 backdrop-blur-[2px] duration-150"
                    onClick={closeSettings}
                    aria-hidden
                />
                <div
                    ref={panelRef}
                    role="dialog"
                    aria-modal="true"
                    aria-labelledby="settings-title"
                    tabIndex={-1}
                    className="animate-in fade-in zoom-in-95 relative flex w-full max-w-[880px] flex-col overflow-hidden rounded-[18px] border-2 border-ink bg-panel text-ink shadow-[0_5px_0_0_var(--lip)] duration-150 outline-none"
                    style={{ height: 'min(680px, calc(100dvh - 24px))', maxHeight: 'calc(100dvh - 24px)' }}
                >
                    <header className="flex shrink-0 items-start justify-between gap-3 border-b border-hairline px-4 pt-4 pb-3 sm:px-6 sm:pt-5 sm:pb-4">
                        <div>
                            <p className="font-mono text-[12px] text-ink-muted">工作空间设置</p>
                            <h2 id="settings-title" className="text-[22px] leading-tight font-extrabold">
                                设置
                            </h2>
                        </div>
                        <button
                            type="button"
                            onClick={closeSettings}
                            aria-label="关闭设置"
                            className="grid size-9 place-items-center rounded-[10px] text-ink-muted hover:bg-panel-sunken hover:text-ink"
                        >
                            <X className="size-5" />
                        </button>
                    </header>

                    <Tabs
                        orientation={desktop ? 'vertical' : 'horizontal'}
                        value={tab}
                        onValueChange={(value) => {
                            setTab(value as Tab);
                            if (value !== 'workspace') setSeasonPreview(null);
                        }}
                        className="min-h-0 flex-1 gap-0 overflow-hidden"
                    >
                        <TabsList
                            variant="line"
                            className={
                                desktop
                                    ? 'w-48 shrink-0 flex-col items-stretch justify-start gap-1 self-stretch rounded-none border-r border-hairline p-3 group-data-vertical/tabs:h-auto'
                                    : 'w-full shrink-0 flex-row justify-start gap-1 overflow-x-auto rounded-none border-b border-hairline px-2 py-1 group-data-horizontal/tabs:h-auto'
                            }
                        >
                            {TABS.map(({ id, label, icon: Icon }) => (
                                <TabsTrigger
                                    key={id}
                                    value={id}
                                    className={
                                        desktop
                                            ? 'h-9 flex-none justify-start gap-2 rounded-[10px] px-3 text-[14px] font-semibold text-ink/75 after:hidden data-active:bg-honey data-active:text-ink'
                                            : 'h-9 flex-1 justify-center gap-1.5 rounded-[10px] px-2 text-[13.5px] font-semibold text-ink/75 after:hidden data-active:bg-honey data-active:text-ink'
                                    }
                                >
                                    <Icon className="size-4" /> {label}
                                </TabsTrigger>
                            ))}
                        </TabsList>
                        <TabsContent value="github" className="min-h-0 overflow-y-auto px-2">
                            <div className="flex flex-col gap-4 px-4 py-5">
                                <div>
                                    <h3 className="text-[17px] font-extrabold">GitHub App</h3>
                                    <p className="mt-1 text-[13px] text-ink/75">
                                        在下方填写并保存 GitHub App 参数，然后连接安装、选择仓库，即可让 Bot
                                        读取仓库并创建草稿 PR。
                                    </p>
                                </div>
                                <ul className="grid gap-2">
                                    <GitHubCard workspaceId={snapshot.workspace.id} />
                                </ul>
                            </div>
                        </TabsContent>
                        <TabsContent value="channels" className="flex min-h-0 flex-col overflow-hidden">
                            <ChannelsTab />
                        </TabsContent>
                        <TabsContent value="workspace" className="min-h-0 overflow-y-auto px-1">
                            <WorkspaceTab />
                        </TabsContent>
                    </Tabs>
                </div>
            </div>
        </Activity>
    );
}
