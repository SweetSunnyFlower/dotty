import { Head } from '@inertiajs/react';
import { CreateWorkspaceCard } from '@/components/workspace/create-workspace-card';

export default function NewWorkspace({ firstTime, cancelHref }: { firstTime: boolean; cancelHref?: string }) {
    return (
        <>
            <Head title="新建工作空间" />
            <main className="lawn-bg grid min-h-dvh place-items-center px-4 py-10">
                <CreateWorkspaceCard firstTime={firstTime} cancelHref={cancelHref} />
            </main>
        </>
    );
}
