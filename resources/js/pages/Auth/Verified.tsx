import { Head } from '@inertiajs/react';

export default function Verified() {
    return (
        <>
            <Head title="邮箱已验证" />
            <main className="lawn-bg grid min-h-dvh place-items-center px-4">
                <section className="fn-panel max-w-md p-7 text-center">
                    <h1 className="text-[24px] font-extrabold">邮箱验证成功</h1>
                    <p className="mt-2 text-[14px] text-ink/75">你的账户现在可以正常使用。</p>
                    <a href="/workspace" className="fn-sticker mt-5 bg-[#1d6ff4] text-white">
                        进入办公室
                    </a>
                </section>
            </main>
        </>
    );
}
