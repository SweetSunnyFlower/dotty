'use client';

import { useState } from 'react';
import { ArrowUp } from 'lucide-react';
import { BotAvatar } from '@/components/office/bot-avatar';
import { useOffice } from '@/components/office/office-provider';

/** Always-visible "Ask the Head" box: opens the Head bot's chat and sends the message there. */
export function AskHead() {
    const { snapshot, canEdit, askBot } = useOffice();
    const [text, setText] = useState('');
    const head = snapshot.bots.find((b) => b.role === 'head');
    if (!head || !canEdit) return null;

    const submit = () => {
        const message = text.trim();
        if (!message) return;
        askBot(head.id, message);
        setText('');
    };

    return (
        <form
            onSubmit={(e) => {
                e.preventDefault();
                submit();
            }}
            className="fn-sticker pointer-events-auto h-12 w-[min(520px,92vw)] items-center gap-2 rounded-full py-1 pr-1 pl-1.5 font-normal"
        >
            <BotAvatar bot={head} size={34} className="shrink-0" />
            <input
                type="text"
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                        e.preventDefault();
                        submit();
                    }
                }}
                maxLength={4000}
                placeholder={`让 ${head.name} 帮你做…`}
                aria-label={`向 ${head.name} 提问（Enter 发送）`}
                className="h-full min-w-0 flex-1 truncate bg-transparent text-[14.5px] leading-5 text-ink outline-none placeholder:text-ink-muted"
            />
            <button
                type="submit"
                disabled={!text.trim()}
                aria-label="发送给总控 Bot"
                className="grid size-9 shrink-0 place-items-center rounded-full border-2 border-ink bg-[#1d6ff4] text-white disabled:opacity-40"
            >
                <ArrowUp className="size-4" strokeWidth={3} />
            </button>
        </form>
    );
}
