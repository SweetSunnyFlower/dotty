'use client';

import { useCallback, useEffect, useRef } from 'react';
import { router } from '@inertiajs/react';
import { useEcho } from '@laravel/echo-react';
import { useOffice } from './office-provider';

interface WorkspaceChange {
    workspaceId: string;
    table?: string;
    operation?: string;
    botId?: string;
    taskId?: string;
}

/** Keeps the office snapshot fresh from Laravel Reverb broadcasts. */
export function RealtimeSync({ workspaceId, enabled = true }: { workspaceId: string; enabled?: boolean }) {
    if (!enabled || workspaceId === 'demo') return null;
    return <LiveWorkspaceSync workspaceId={workspaceId} />;
}

function LiveWorkspaceSync({ workspaceId }: { workspaceId: string }) {
    const { refreshOffice } = useOffice();
    const timer = useRef<number | undefined>(undefined);

    const refresh = useCallback(() => {
        window.clearTimeout(timer.current);
        timer.current = window.setTimeout(() => {
            void refreshOffice();
        }, 120);
    }, [refreshOffice]);

    useEcho<WorkspaceChange>(
        `workspaces.${workspaceId}`,
        '.office.changed',
        (change) => {
            if (change.workspaceId !== workspaceId) return;
            const query = new URLSearchParams(window.location.search);
            if (change.table === 'messages' && change.botId && query.get('bot') === change.botId) {
                router.reload({ data: Object.fromEntries(query), only: ['thread'], replace: true });
                return;
            }
            refresh();
        },
        [refresh, workspaceId],
    );

    useEffect(() => {
        const onVisible = () => {
            if (document.visibilityState === 'visible') refresh();
        };
        document.addEventListener('visibilitychange', onVisible);
        return () => {
            window.clearTimeout(timer.current);
            document.removeEventListener('visibilitychange', onVisible);
        };
    }, [refresh]);

    return null;
}
