import '../css/app.css';
import '@bible-strong/avatar-react/styles.css';
import 'streamdown/styles.css';
import { createInertiaApp } from '@inertiajs/react';
import type { ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryProvider } from '@/components/query-provider';
import { ThemeProvider } from '@/components/theme-provider';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';

const pages = import.meta.glob('./pages/**/*.tsx', { eager: true }) as Record<
    string,
    { default: (props: Record<string, unknown>) => ReactNode }
>;

function AppShell({ children }: { children: ReactNode }) {
    return (
        <ThemeProvider>
            <QueryProvider>
                <TooltipProvider>
                    {children}
                    <Toaster position="bottom-center" closeButton />
                </TooltipProvider>
            </QueryProvider>
        </ThemeProvider>
    );
}

void createInertiaApp({
    title: (title) => (title ? `${title} · Dotty` : 'Dotty — 3D 办公室里的 AI 团队'),
    resolve: (name) => {
        const page = pages[`./pages/${name}.tsx`];
        if (!page) throw new Error(`Inertia page not found: ${name}`);
        return page;
    },
    setup({ el, App, props }) {
        createRoot(el).render(
            <AppShell>
                <App {...props} />
            </AppShell>,
        );
    },
});
