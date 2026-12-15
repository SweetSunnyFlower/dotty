import { Head, Link } from '@inertiajs/react';
import { LoginCard } from '@/components/auth/login-card';

export default function Login({
    next,
    error,
    envReady,
    signupReady,
}: {
    next: string;
    error?: string;
    envReady: boolean;
    signupReady: boolean;
}) {
    return (
        <>
            <Head title="登录" />
            <main className="lawn-bg relative grid min-h-dvh place-items-center overflow-hidden px-4 py-10">
                <GardenDecor />
                <Link href="/" className="fn-sticker absolute top-4 left-4 h-10 text-[14px]">
                    ← Dotty
                </Link>
                <LoginCard next={next} error={error} envReady={envReady} signupReady={signupReady} />
            </main>
        </>
    );
}

function GardenDecor() {
    const trees = [
        { left: '7%', top: '18%', s: 1.1 },
        { left: '14%', top: '72%', s: 0.9 },
        { left: '84%', top: '14%', s: 0.95 },
        { left: '90%', top: '64%', s: 1.2 },
        { left: '76%', top: '86%', s: 0.8 },
    ];
    return (
        <div className="pointer-events-none absolute inset-0" aria-hidden>
            <div className="absolute top-[58%] -left-[10%] h-16 w-[130%] -rotate-[8deg] bg-[#efd5a4]/80" />
            {trees.map((tree, index) => (
                <svg
                    key={index}
                    viewBox="0 0 60 80"
                    className="absolute"
                    style={{ left: tree.left, top: tree.top, width: 60 * tree.s, height: 80 * tree.s }}
                >
                    <rect x="26" y="50" width="8" height="26" rx="2" fill="#8a5a3b" />
                    <circle cx="30" cy="32" r="26" fill="#5fa046" />
                    <circle cx="40" cy="42" r="14" fill="#4e8c3b" />
                </svg>
            ))}
        </div>
    );
}
