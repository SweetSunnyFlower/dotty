import { Head, Link, useForm } from '@inertiajs/react';
import { Loader2, MailCheck } from 'lucide-react';

export default function VerifyEmail({ email }: { email: string }) {
    const form = useForm({});

    return (
        <>
            <Head title="验证邮箱" />
            <main className="lawn-bg grid min-h-dvh place-items-center px-4 py-10">
                <section className="w-full max-w-[460px] rounded-[18px] border-2 border-ink bg-panel p-6 shadow-[0_5px_0_0_var(--lip)] sm:p-7">
                    <div className="flex items-center gap-2.5">
                        <span className="grid size-10 place-items-center rounded-[10px] border-2 border-ink bg-chip-sky text-ink">
                            <MailCheck className="size-5" />
                        </span>
                        <div>
                            <p className="font-mono text-[12px] text-ink-muted">现场笔记 · 邮箱验证</p>
                            <h1 className="text-[24px] leading-tight font-extrabold text-ink">检查你的邮箱</h1>
                        </div>
                    </div>
                    <p className="mt-4 text-[14px] leading-relaxed text-ink/80">
                        验证链接已发送到 <strong className="break-all">{email}</strong>
                        。点击邮件中的链接即可启用办公室，链接 60 分钟内有效。
                    </p>
                    <form
                        className="mt-5"
                        onSubmit={(event) => {
                            event.preventDefault();
                            form.post('/email/verification-notification', { preserveScroll: true });
                        }}
                    >
                        <button
                            type="submit"
                            disabled={form.processing}
                            className="fn-sticker h-11 w-full justify-center bg-[#1d6ff4] text-[14px] text-white disabled:opacity-50"
                        >
                            {form.processing && <Loader2 className="size-4 animate-spin" />}
                            重新发送验证邮件
                        </button>
                    </form>
                    <Link
                        href="/logout"
                        method="post"
                        as="button"
                        className="mt-3 w-full text-center font-mono text-[12px] text-ink-muted underline underline-offset-2"
                    >
                        更换账号
                    </Link>
                </section>
            </main>
        </>
    );
}
