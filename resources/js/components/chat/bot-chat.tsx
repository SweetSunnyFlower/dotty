'use client';

import { useEffect, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Chat, useChat } from '@ai-sdk/react';
import { DefaultChatTransport, type UIMessage } from 'ai';
import {
    ArrowUp,
    ClipboardList,
    Download,
    NotebookPen,
    RotateCcw,
    Search,
    Square,
    SquarePen,
    Terminal,
} from 'lucide-react';
import { describeAppTool, isAppTool } from '@/lib/integrations/tool-labels';
import { toast } from 'sonner';
import { Streamdown } from 'streamdown';
import { csrfHeaders } from '@/lib/csrf';
import { BotAvatar } from '@/components/office/bot-avatar';
import { InboxCard } from '@/components/inbox/inbox-card';
import { useOffice } from '@/components/office/office-provider';
import { Bubble, BubbleContent } from '@/components/ui/bubble';
import { Message, MessageAvatar, MessageContent } from '@/components/ui/message';
import {
    MessageScroller,
    MessageScrollerButton,
    MessageScrollerContent,
    MessageScrollerItem,
    MessageScrollerProvider,
    MessageScrollerViewport,
} from '@/components/ui/message-scroller';
import { Marker, MarkerContent, MarkerIcon } from '@/components/ui/marker';
import { Spinner } from '@/components/ui/spinner';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import type { Bot } from '@/lib/office/types';
import type { ChatThreadProp } from '@/lib/office/types';
import { LoadingLabel, Skeleton } from '@/components/ui/skeleton';
import { mergeThreadMessages } from '@/lib/chat/merge-thread';

/** Words the bot "says" while it works on a reply (shimmering, like Claude's). */
const THINKING_WORDS = [
    '运转中',
    '思考中',
    '构思中',
    '梳理中',
    '推演中',
    '调整中',
    '琢磨中',
    '酝酿中',
    '规划中',
    '整理中',
];

/** At most this many messages of the current conversation are on screen; older ones sit behind a button. */
const VISIBLE_LIMIT = 40;

/** Chat instances by bot id — module-level so they survive tab switches and drawer close/open. */
const chats = new Map<string, Chat<ThreadMessage>>();
/** When each bot's Chat was last filled from the saved thread (query `dataUpdatedAt`). */
const seededAt = new Map<string, string>();

export type ThreadMessage = UIMessage<{ createdAt: string; divider?: boolean }>;

function chatFor(workspaceId: string, botId: string) {
    const key = `${workspaceId}:${botId}`;
    let chat = chats.get(key);
    if (!chat) {
        chat = new Chat<ThreadMessage>({
            id: `bot-${botId}`,
            transport: new DefaultChatTransport<ThreadMessage>({
                api: `/workspace/${workspaceId}/bots/${botId}/chat`,
                headers: csrfHeaders(),
                // The server keeps the thread; send only the new message.
                prepareSendMessagesRequest: ({ messages }) => ({ body: { message: messages[messages.length - 1] } }),
            }),
        });
        chats.set(key, chat);
    }
    return chat;
}

function reloadThread(workspaceId: string, botId: string) {
    const query = new URLSearchParams(window.location.search);
    query.set('bot', botId);
    router.reload({ data: Object.fromEntries(query), only: ['thread'], replace: true });
}

/** One continuous thread per bot. "New chat" adds a divider; the bot only remembers what's below it. */
export function BotChat({ bot }: { bot: Bot }) {
    const { canEdit, snapshot, pendingAsk, clearPendingAsk, focusMessage, clearFocusMessage } = useOffice();
    const [highlightId, setHighlightId] = useState<string | null>(null);
    /** The bot whose earlier messages the user chose to see (switching bots or "New chat" hides them again). */
    const [showAllFor, setShowAllFor] = useState<string | null>(null);
    const [input, setInput] = useState('');

    const chatKey = `${snapshot.workspace.id}:${bot.id}`;
    const threadProp = usePage<{ thread?: ChatThreadProp }>().props.thread;
    const savedMessages = threadProp?.botId === bot.id ? threadProp.messages : undefined;

    // One Chat per bot, kept across mounts — a reply keeps streaming even while you're on another tab.
    const { messages, setMessages, sendMessage, status, error, stop, regenerate, clearError } = useChat<ThreadMessage>({
        chat: chatFor(snapshot.workspace.id, bot.id),
    });
    const loaded = savedMessages !== undefined || seededAt.has(chatKey);
    const loadError = null;

    useEffect(() => {
        if (!canEdit) return;
        reloadThread(snapshot.workspace.id, bot.id);
    }, [bot.id, canEdit, snapshot.workspace.id]);

    // Show the saved thread when it (re)loads — but never swap messages out mid-reply.
    useEffect(() => {
        if (!savedMessages || status === 'submitted' || status === 'streaming') return;
        const signature = JSON.stringify(savedMessages);
        if (seededAt.get(chatKey) === signature) return;
        seededAt.set(chatKey, signature);
        setMessages((current) => {
            const next = mergeThreadMessages(current, savedMessages as unknown as ThreadMessage[]);
            return next.length === current.length && next.every((message, index) => message === current[index])
                ? current
                : next;
        });
    }, [savedMessages, status, chatKey, setMessages]);

    const previousStatus = useRef(status);
    useEffect(() => {
        const wasBusy = previousStatus.current === 'submitted' || previousStatus.current === 'streaming';
        if (wasBusy && status === 'ready' && canEdit) reloadThread(snapshot.workspace.id, bot.id);
        previousStatus.current = status;
    }, [status, canEdit, snapshot.workspace.id, bot.id]);

    // Like Claude: only the current conversation (below the last "New chat") is on screen, and at
    // most its last VISIBLE_LIMIT messages. Everything older is one click away.
    const showAll = showAllFor === bot.id;
    let lastDivider = -1;
    for (let i = messages.length - 1; i >= 0; i--) {
        if (messages[i].metadata?.divider) {
            lastDivider = i;
            break;
        }
    }
    const visibleStart = showAll ? 0 : Math.max(lastDivider + 1, messages.length - VISIBLE_LIMIT);
    const visible = messages.slice(visibleStart);
    const hiddenCount = messages.slice(0, visibleStart).filter((m) => !m.metadata?.divider).length;

    // "Read reply": scroll to the task's report and highlight it for a moment.
    useEffect(() => {
        if (!loaded || !focusMessage || focusMessage.botId !== bot.id) return;
        const index = messages.findLastIndex((m) => m.id.startsWith(focusMessage.prefix));
        if (index === -1) return; // not arrived yet — this runs again when messages update
        if (index < visibleStart) {
            const frame = window.requestAnimationFrame(() => setShowAllFor(bot.id));
            return () => window.cancelAnimationFrame(frame);
        }
        const target = messages[index];
        let clear: number | undefined;
        const frame = window.requestAnimationFrame(() => {
            clearFocusMessage();
            setHighlightId(target.id);
            document.getElementById(`msg-${target.id}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
            clear = window.setTimeout(() => setHighlightId(null), 2600);
        });
        return () => {
            window.cancelAnimationFrame(frame);
            window.clearTimeout(clear);
        };
    }, [loaded, focusMessage, bot.id, messages, visibleStart, clearFocusMessage]);

    // "Ask the Head" hands its message over once the thread is loaded. The nonce is remembered
    // because clearPendingAsk() only takes effect on the next render: without it React would run
    // this effect again with the same pendingAsk (it always does in development) and send twice.
    const sentAskRef = useRef<number | null>(null);
    useEffect(() => {
        if (!loaded || !pendingAsk || pendingAsk.botId !== bot.id) return;
        if (sentAskRef.current === pendingAsk.nonce) return;
        sentAskRef.current = pendingAsk.nonce;
        clearPendingAsk();
        void sendMessage({ text: pendingAsk.text });
    }, [loaded, pendingAsk, bot.id, clearPendingAsk, sendMessage]);

    const busy = status === 'submitted' || status === 'streaming';
    const last = messages[messages.length - 1];
    // Show the thinking shimmer until the reply's first words arrive.
    const thinking =
        status === 'submitted' || (status === 'streaming' && !(last?.role === 'assistant' && hasText(last)));
    const waiting = snapshot.inbox.filter((i) => i.botId === bot.id);

    const send = () => {
        const text = input.trim();
        if (!text || busy) return;
        setInput('');
        void sendMessage({ text });
    };

    const [newChatPending, setNewChatPending] = useState(false);
    const newChat = () => {
        setNewChatPending(true);
        router.post(
            `/workspace/${snapshot.workspace.id}/bots/${bot.id}/messages/new`,
            {},
            {
                preserveState: true,
                preserveScroll: true,
                onSuccess: () => {
                    setShowAllFor(null);
                    clearError();
                },
                onError: (errors) => {
                    const first = Object.values(errors)[0];
                    toast.error('无法开始新对话', { description: first ? String(first) : '请稍后重试。' });
                },
                onFinish: () => setNewChatPending(false),
            },
        );
    };

    if (!canEdit) {
        return (
            <p className="m-4 rounded-[12px] bg-panel-sunken p-3 text-[13px] text-ink/80">
                这是演示办公室。登录并打开你自己的工作空间后，就可以和 Bot 聊天。
            </p>
        );
    }

    return (
        <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex items-start justify-between gap-3 border-b border-hairline px-4 py-2.5">
                <div className="min-w-0">
                    <p className="truncate text-[14px] font-bold text-ink">与 {bot.name} 聊天</p>
                    <p className="truncate text-[12px] text-ink-muted">{memoryNote(messages)}</p>
                </div>
                <Tooltip>
                    <TooltipTrigger
                        onClick={newChat}
                        disabled={
                            busy ||
                            newChatPending ||
                            !loaded ||
                            messages.length === 0 ||
                            Boolean(last?.metadata?.divider)
                        }
                        aria-label="开始新对话"
                        className="fn-sticker h-9 shrink-0 gap-1.5 px-3 text-[13px]"
                    >
                        {newChatPending ? <Spinner className="size-3.5" /> : <SquarePen className="size-3.5" />}
                        新对话
                    </TooltipTrigger>
                    <TooltipContent className="max-w-56 text-center">
                        重新开始：{bot.name} 会忘记上方消息，但不会删除任何记录。
                    </TooltipContent>
                </Tooltip>
            </div>

            <MessageScrollerProvider autoScroll>
                <MessageScroller className="min-h-0 flex-1">
                    <MessageScrollerViewport>
                        <MessageScrollerContent className="gap-4 px-3 py-3">
                            {!loaded ? (
                                <ChatSkeleton />
                            ) : loadError ? (
                                <p className="rounded-[10px] bg-danger-bg px-3 py-2 text-[13px]">{loadError}</p>
                            ) : (
                                <>
                                    {hiddenCount > 0 && (
                                        <button
                                            type="button"
                                            onClick={() => setShowAllFor(bot.id)}
                                            className="mx-auto rounded-full border border-hairline bg-panel-sunken px-3 py-1 font-mono text-[12px] text-ink-muted transition-colors hover:text-ink"
                                        >
                                            显示之前 {hiddenCount} 条消息
                                        </button>
                                    )}
                                    {visible.length === 0 && !busy ? (
                                        <Greeting bot={bot} />
                                    ) : (
                                        visible.map((m) => (
                                            <MessageScrollerItem
                                                key={m.id}
                                                id={`msg-${m.id}`}
                                                messageId={m.id}
                                                className={cn(
                                                    'scroll-my-6 rounded-[14px] transition-[background-color,box-shadow] duration-700',
                                                    highlightId === m.id &&
                                                        'bg-honey/60 ring-2 ring-[#f0dab1] ring-offset-4 ring-offset-panel',
                                                )}
                                            >
                                                {m.metadata?.divider ? (
                                                    <Divider at={m.metadata.createdAt} />
                                                ) : (
                                                    <ChatMessage
                                                        message={m}
                                                        bot={bot}
                                                        streaming={status === 'streaming' && m.id === last?.id}
                                                    />
                                                )}
                                            </MessageScrollerItem>
                                        ))
                                    )}
                                </>
                            )}

                            {thinking && (
                                <MessageScrollerItem messageId="thinking">
                                    <Thinking bot={bot} />
                                </MessageScrollerItem>
                            )}

                            {waiting.map((item) => (
                                <MessageScrollerItem key={item.id} messageId={`inbox-${item.id}`}>
                                    <InboxCard item={item} bot={bot} inline />
                                </MessageScrollerItem>
                            ))}

                            {error && (
                                <MessageScrollerItem messageId="error">
                                    <div
                                        role="alert"
                                        className="flex items-start gap-2 rounded-[10px] border-2 border-[#b5473f]/50 bg-danger-bg px-3 py-2 text-[13px]"
                                    >
                                        <span className="flex-1">{readError(error)}</span>
                                        <button
                                            type="button"
                                            className="fn-pill shrink-0 px-2 py-0.5 text-[11.5px]"
                                            onClick={() => void regenerate()}
                                        >
                                            <RotateCcw className="size-3" /> 重试
                                        </button>
                                    </div>
                                </MessageScrollerItem>
                            )}
                        </MessageScrollerContent>
                    </MessageScrollerViewport>
                    <MessageScrollerButton className="border-2 border-ink bg-panel text-ink hover:bg-panel-sunken" />
                </MessageScroller>
            </MessageScrollerProvider>

            <form
                className="shrink-0 border-t border-hairline px-3 py-2.5"
                onSubmit={(e) => {
                    e.preventDefault();
                    send();
                }}
            >
                <div className="flex h-12 items-center gap-2 rounded-full border-2 border-ink/60 bg-field py-1 pr-1 pl-3 transition-colors focus-within:border-ink">
                    <input
                        type="text"
                        value={input}
                        onChange={(e) => setInput(e.target.value)}
                        onKeyDown={(e) => {
                            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                e.preventDefault();
                                send();
                            }
                        }}
                        maxLength={4000}
                        placeholder={`给 ${bot.name} 发消息…`}
                        aria-label={`给 ${bot.name} 发消息（Enter 发送）`}
                        className="h-full min-w-0 flex-1 truncate bg-transparent text-[14px] leading-5 text-ink outline-none placeholder:text-ink-muted"
                    />
                    {busy ? (
                        <button
                            type="button"
                            onClick={() => void stop()}
                            aria-label="停止"
                            className="grid size-9 shrink-0 place-items-center rounded-full border-2 border-ink bg-panel text-ink transition-colors hover:bg-panel-sunken"
                        >
                            <Square className="size-3.5 fill-current" />
                        </button>
                    ) : (
                        <button
                            type="submit"
                            disabled={!input.trim()}
                            aria-label="发送"
                            className="grid size-9 shrink-0 place-items-center rounded-full border-2 border-ink bg-[#1d6ff4] text-white transition-colors hover:bg-[#1a62d8] disabled:opacity-40"
                        >
                            <ArrowUp className="size-4" strokeWidth={3} />
                        </button>
                    )}
                </div>
            </form>
        </div>
    );
}

function hasText(m: ThreadMessage) {
    return m.parts.some((p) => p.type === 'text' && p.text.trim().length > 0);
}

/** Whirring… Thinking… Ideating… — a shimmering word that changes while the bot works. */
function Thinking({ bot }: { bot: Bot }) {
    const [i, setI] = useState(() => Math.floor(Math.random() * THINKING_WORDS.length));
    useEffect(() => {
        const t = window.setInterval(() => setI((n) => (n + 1) % THINKING_WORDS.length), 1800);
        return () => window.clearInterval(t);
    }, []);
    return (
        <Message align="start">
            <MessageAvatar className="mt-0.5 self-start">
                <BotAvatar bot={{ ...bot, status: 'working' }} size={26} animated />
            </MessageAvatar>
            <MessageContent>
                <Marker role="status" aria-live="polite" className="pt-1 text-ink-muted">
                    <MarkerIcon>
                        <Spinner className="size-3.5" />
                    </MarkerIcon>
                    <MarkerContent key={i} className="shimmer animate-in fade-in font-mono text-[13px] duration-300">
                        {THINKING_WORDS[i]}…
                    </MarkerContent>
                </Marker>
            </MessageContent>
        </Message>
    );
}

/** The bot's name, on the first line so it lines up with the avatar beside it. */
function SenderName({ bot }: { bot: Bot }) {
    return <span className="font-mono text-[12px] leading-[1.25] text-ink-muted">{bot.name}</span>;
}

function ChatMessage({ message, bot, streaming }: { message: ThreadMessage; bot: Bot; streaming: boolean }) {
    if (message.role === 'user') {
        const text = message.parts.map((p) => (p.type === 'text' ? p.text : '')).join('');
        return (
            <Message align="end">
                <MessageContent>
                    <Bubble align="end" variant="outline">
                        <BubbleContent className="rounded-[14px] rounded-tr-sm border-ink/25 !bg-honey text-[13.5px] whitespace-pre-wrap text-ink">
                            {text}
                        </BubbleContent>
                    </Bubble>
                </MessageContent>
            </Message>
        );
    }
    return (
        <Message align="start">
            <MessageAvatar className="mt-0.5 self-start">
                <BotAvatar bot={bot} size={26} />
            </MessageAvatar>
            <MessageContent className="gap-2">
                {!streaming && <SenderName bot={bot} />}
                {message.parts.map((part, i) => {
                    if (part.type === 'text') {
                        if (!part.text.trim()) return null;
                        return (
                            <Streamdown
                                key={i}
                                isAnimating={streaming}
                                className="text-[13.5px] leading-relaxed text-ink [&_a]:underline [&_code]:rounded [&_code]:bg-panel-sunken [&_code]:px-1"
                            >
                                {part.text}
                            </Streamdown>
                        );
                    }
                    if (part.type.startsWith('tool-')) return <ToolChip key={i} part={part as ToolPart} />;
                    return null;
                })}
            </MessageContent>
        </Message>
    );
}

function Greeting({ bot }: { bot: Bot }) {
    return (
        <div className="flex flex-col items-center gap-2 py-6 text-center">
            <BotAvatar bot={{ ...bot, status: 'working' }} size={64} animated />
            <p className="text-[14px] font-bold">和 {bot.name} 打个招呼</p>
            <p className="max-w-[260px] text-[12.5px] text-ink/70">
                {bot.role === 'head'
                    ? '告诉我你想完成什么，我会制定计划并把任务交给合适的楼层。'
                    : '你可以询问我的工作进度，也可以直接给我安排任务。较大的工作会进入任务看板。'}
            </p>
        </div>
    );
}

function Divider({ at }: { at: string }) {
    return (
        <Marker
            variant="separator"
            role="separator"
            className="font-mono text-[11.5px] text-ink-muted before:bg-hairline after:bg-hairline"
        >
            <MarkerContent>新对话 · {formatWhen(at)}</MarkerContent>
        </Marker>
    );
}

function formatWhen(at: string) {
    return new Date(at).toLocaleString(undefined, {
        weekday: 'short',
        day: 'numeric',
        month: 'short',
        hour: '2-digit',
        minute: '2-digit',
    });
}

/** Subtitle: what the bot currently remembers. */
function memoryNote(messages: ThreadMessage[]) {
    const lastDivider = [...messages].reverse().find((m) => m.metadata?.divider);
    return lastDivider ? `将记住 ${formatWhen(lastDivider.metadata!.createdAt)} 之后的内容` : '将记住整段对话';
}

type ToolPart = {
    type: string;
    state: string;
    input?: Record<string, unknown>;
    output?: Record<string, unknown>;
    errorText?: string;
};

function textValue(value: unknown, fallback = '') {
    return typeof value === 'string' || typeof value === 'number' ? String(value) : fallback;
}

/** Compact line for each tool the bot used. */
function ToolChip({ part }: { part: ToolPart }) {
    const name = part.type.slice('tool-'.length);
    if (isAppTool(name)) return <AppToolChip name={name} part={part} />;
    if (name === 'run_sandbox_task') return <SandboxToolChip part={part} />;
    const done = part.state === 'output-available';
    const failed = part.state === 'output-error' || (done && part.output?.ok === false);
    let label: string;
    let Icon = ClipboardList;
    if (name === 'create_task') {
        const title = textValue(part.output?.title ?? part.input?.title, '任务');
        const assignee = textValue(part.output?.assignee);
        const who = assignee ? `，负责人：${assignee}` : '';
        const queued = done && part.output?.started === false ? ' · 等待开始' : done ? ' · 正在运行' : '';
        label = failed
            ? `创建“${title}”失败：${textValue(part.output?.error, '错误')}`
            : done
              ? `已创建任务“${title}”${who}${queued}`
              : `正在创建“${title}”…`;
    } else if (name === 'update_notes') {
        Icon = NotebookPen;
        label = done ? '已更新笔记' : '正在更新笔记…';
    } else if (name === 'read_notes') {
        Icon = NotebookPen;
        label = done ? '已读取笔记' : '正在读取笔记…';
    } else if (name === 'list_tasks') {
        label = done ? '已检查任务看板' : '正在检查任务看板…';
    } else if (name === 'propose_routine') {
        const routine = textValue(part.output?.proposed ?? part.input?.name, '例行任务');
        label = failed
            ? `提议“${routine}”失败：${textValue(part.output?.error, '错误')}`
            : done
              ? `已提议例行任务“${routine}” · ${textValue(part.output?.schedule)} · 等待你确认`
              : `正在提议“${routine}”…`;
    } else {
        label = name;
    }
    return (
        <Marker
            role={done || failed ? undefined : 'status'}
            className={cn('font-mono text-[12px]', failed ? 'text-[#b5473f]' : 'text-ink-muted')}
        >
            <MarkerIcon>{done || failed ? <Icon className="size-3.5" /> : <Spinner className="size-3.5" />}</MarkerIcon>
            <MarkerContent className={cn(!done && !failed && 'shimmer')}>{label}</MarkerContent>
        </Marker>
    );
}

function SandboxToolChip({ part }: { part: ToolPart }) {
    const done = part.state === 'output-available';
    const failed = part.state === 'output-error' || (done && part.output?.ok === false);
    const fileCount = typeof part.output?.fileCount === 'number' ? part.output.fileCount : 0;
    const downloadUrl = textValue(part.output?.downloadUrl);
    const summary = textValue(part.output?.summary);
    const label = failed
        ? `沙箱执行失败：${textValue(part.output?.error ?? part.errorText, '错误')}`
        : done
          ? fileCount > 0
              ? `沙箱执行完成 · ${fileCount} 个文件`
              : '沙箱执行完成'
          : '正在沙箱中执行…';
    return (
        <div className="flex flex-wrap items-center gap-2">
            <Marker
                role={done || failed ? undefined : 'status'}
                title={summary || undefined}
                className={cn('font-mono text-[12px]', failed ? 'text-[#b5473f]' : 'text-ink-muted')}
            >
                <MarkerIcon>
                    {done || failed ? <Terminal className="size-3.5" /> : <Spinner className="size-3.5" />}
                </MarkerIcon>
                <MarkerContent>{label}</MarkerContent>
            </Marker>
            {done && !failed && downloadUrl ? (
                <a
                    href={downloadUrl}
                    download
                    className="inline-flex h-7 items-center gap-1 rounded-full border border-hairline bg-panel-sunken px-2.5 font-mono text-[11.5px] text-ink-muted transition-colors hover:text-ink"
                >
                    <Download className="size-3.5" />
                    下载产物
                </a>
            ) : null}
        </div>
    );
}

/** An app action (any connected app): its logo(s) and "Notion · create page" instead of COMPOSIO_*. */
function AppToolChip({ name, part }: { name: string; part: ToolPart }) {
    const info = describeAppTool(name, part.input);
    const done = part.state === 'output-available';
    const error = part.state === 'output-error' || (done && part.output?.successful === false);
    const reason = textValue(part.output?.error);
    const label = error
        ? /approval/i.test(reason)
            ? `${info.done} — 需要你审批`
            : /rejected|NOT done/i.test(reason)
              ? `${info.done} — 你已拒绝`
              : `${info.done} — 执行失败`
        : done
          ? info.done
          : info.running;
    return (
        <Marker
            role={done || error ? undefined : 'status'}
            className={cn(
                'font-mono text-[12px]',
                error ? 'text-[#b5473f]' : info.lookup ? 'text-ink-muted/80' : 'text-ink-muted',
            )}
        >
            <MarkerIcon>
                {!done && !error ? (
                    <Spinner className="size-3.5" />
                ) : info.apps.length ? (
                    <span className="flex -space-x-1">
                        {info.apps.slice(0, 3).map((app) => (
                            <img
                                key={app.slug}
                                src={app.logo}
                                alt={app.name}
                                title={app.name}
                                className="size-3.5 rounded-[3px] bg-white object-contain"
                                loading="lazy"
                            />
                        ))}
                    </span>
                ) : (
                    <Search className="size-3.5" />
                )}
            </MarkerIcon>
            <MarkerContent className={cn(!done && !error && 'shimmer')}>{label}</MarkerContent>
        </Marker>
    );
}

/** Server errors arrive as JSON `{ error }` or plain text. */
function readError(error: Error) {
    try {
        const parsed = JSON.parse(error.message) as { error?: string };
        if (parsed.error) return parsed.error;
    } catch {
        /* not JSON */
    }
    return /fetch|network/i.test(error.message) ? '无法连接服务器，请检查网络后重试。' : error.message;
}

/** Placeholder bubbles while the conversation loads. */
function ChatSkeleton() {
    return (
        <div className="flex flex-col gap-4" aria-busy="true">
            <LoadingLabel>正在加载对话…</LoadingLabel>
            <div className="flex items-start gap-2">
                <Skeleton className="size-7 shrink-0 rounded-full" />
                <div className="flex w-[70%] flex-col gap-1.5">
                    <Skeleton className="h-3 w-full" />
                    <Skeleton className="h-3 w-4/5" />
                </div>
            </div>
            <Skeleton className="h-9 w-[55%] self-end rounded-[14px]" />
            <div className="flex items-start gap-2">
                <Skeleton className="size-7 shrink-0 rounded-full" />
                <div className="flex w-[60%] flex-col gap-1.5">
                    <Skeleton className="h-3 w-full" />
                    <Skeleton className="h-3 w-2/3" />
                    <Skeleton className="h-3 w-5/6" />
                </div>
            </div>
        </div>
    );
}
