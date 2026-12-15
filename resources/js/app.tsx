import '../css/app.css';
import '@bible-strong/avatar-react/styles.css';
import 'streamdown/styles.css';
import { createInertiaApp } from '@inertiajs/react';
import { configureEcho } from '@laravel/echo-react';
import { createElement, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { ThemeProvider } from '@/components/theme-provider';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import { FlashToaster } from '@/components/flash-toaster';

configureEcho({
    broadcaster: 'reverb',
    namespace: false,
});

const pages = import.meta.glob('./pages/**/*.tsx') as Record<
    string,
    () => Promise<{ default: (props: Record<string, unknown>) => ReactNode }>
>;

function AppShell({ children }: { children: ReactNode }) {
    return (
        <ThemeProvider>
            <TooltipProvider>
                {children}
                <Toaster position="top-center" offset={{ top: 84 }} mobileOffset={{ top: 16 }} closeButton />
            </TooltipProvider>
        </ThemeProvider>
    );
}

void createInertiaApp({
    title: (title) => (title ? `${title} · Dotty` : 'Dotty — 3D 办公室里的 AI 团队'),
    resolve: (name) => {
        const load = pages[`./pages/${name}.tsx`];
        if (!load) throw new Error(`Inertia page not found: ${name}`);
        return load().then((page) => page.default);
    },
    setup({ el, App, props }) {
        createRoot(el).render(
            <AppShell>
                <App {...props}>
                    {({ Component, key, props: pageProps }) => (
                        <>
                            {createElement(Component, { key, ...pageProps })}
                            <FlashToaster />
                        </>
                    )}
                </App>
            </AppShell>,
        );
    },
});
