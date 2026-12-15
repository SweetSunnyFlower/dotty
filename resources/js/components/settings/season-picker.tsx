'use client';

import { Check, CloudRain, Leaf, Snowflake, SunMedium } from 'lucide-react';
import { cn } from '@/lib/utils';
import { SEASONS, type Season, type SeasonIcon } from '@/lib/office/seasons';

const ICONS: Record<SeasonIcon, typeof CloudRain> = {
    rain: CloudRain,
    sun: SunMedium,
    leaf: Leaf,
    snow: Snowflake,
};

export function SeasonPicker({ value, onChange }: { value: Season; onChange: (season: Season) => void }) {
    return (
        <div role="radiogroup" aria-label="季节主题" className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            {SEASONS.map((season) => {
                const selected = value === season.id;
                const Icon = ICONS[season.icon];
                return (
                    <button
                        key={season.id}
                        type="button"
                        role="radio"
                        aria-checked={selected}
                        aria-label={`${season.label}：${season.description}`}
                        title={season.description}
                        onClick={() => onChange(season.id)}
                        className={cn(
                            'group flex min-h-[112px] flex-col gap-2 rounded-[13px] border-2 p-2 text-left transition-[border-color,background-color,box-shadow,transform] duration-150',
                            'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
                            selected
                                ? 'border-ink bg-honey shadow-[0_2px_0_0_var(--lip)]'
                                : 'border-ink/20 bg-field hover:-translate-y-0.5 hover:border-ink/55',
                        )}
                    >
                        <span
                            className="relative grid h-[52px] shrink-0 place-items-center overflow-hidden rounded-[9px] border border-ink/15"
                            style={{ background: season.preview }}
                        >
                            <Icon className="size-6 text-ink/80" strokeWidth={2.2} />
                            {selected ? (
                                <span className="absolute top-1.5 right-1.5 grid size-4 place-items-center rounded-full bg-ink text-panel">
                                    <Check className="size-2.5" strokeWidth={3.5} />
                                </span>
                            ) : null}
                        </span>
                        <span className="min-w-0 px-0.5">
                            <span className="block text-[13.5px] leading-4 font-extrabold">{season.label}</span>
                            <span className="mt-0.5 block text-[11.5px] leading-4 text-ink-muted">
                                {season.tagline}
                            </span>
                        </span>
                    </button>
                );
            })}
        </div>
    );
}
