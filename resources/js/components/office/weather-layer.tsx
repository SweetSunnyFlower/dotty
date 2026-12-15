'use client';

import type { CSSProperties } from 'react';
import type { Season } from '@/lib/office/seasons';

interface WeatherParticle {
    x: number;
    drift: number;
    driftMid: number;
    duration: number;
    delay: number;
    length: number;
    width: number;
    opacity: number;
    spin: number;
    spinMid: number;
    color?: string;
}

const LEAF_COLORS = ['#e5762c', '#f0a135', '#c84f2b', '#f2bd45', '#d96a28'];

function particles(count: number, seed: number, create: (next: () => number, index: number) => WeatherParticle) {
    let state = seed >>> 0;
    const next = () => {
        state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
        return state / 4294967296;
    };
    return Array.from({ length: count }, (_, index) => create(next, index));
}

const RAIN = particles(44, 20260320, (next) => {
    const drift = 42 + next() * 62;
    return {
        x: next() * 108 - 4,
        drift,
        driftMid: drift / 2,
        duration: 0.82 + next() * 0.75,
        delay: next() * 2.4,
        length: 18 + next() * 19,
        width: 1.5 + next() * 0.8,
        opacity: 0.42 + next() * 0.38,
        spin: 0,
        spinMid: 0,
    };
});

const LEAVES = particles(34, 20260923, (next, index) => {
    const drift = -85 + next() * 180;
    const spin = 190 + next() * 320;
    const size = 11 + next() * 9;
    return {
        x: next() * 104 - 2,
        drift,
        driftMid: drift * 0.48,
        duration: 6.5 + next() * 6.5,
        delay: next() * 13,
        length: size * 0.64,
        width: size,
        opacity: 0.68 + next() * 0.3,
        spin,
        spinMid: spin * 0.45,
        color: LEAF_COLORS[index % LEAF_COLORS.length],
    };
});

const SNOW = particles(46, 20261221, (next) => {
    const drift = -46 + next() * 92;
    const size = 3 + next() * 5;
    return {
        x: next() * 104 - 2,
        drift,
        driftMid: drift * 0.5,
        duration: 6 + next() * 8,
        delay: next() * 14,
        length: size,
        width: size,
        opacity: 0.58 + next() * 0.4,
        spin: 140 + next() * 260,
        spinMid: 90 + next() * 130,
    };
});

export function WeatherLayer({ season }: { season: Season }) {
    if (season === 'summer') return null;
    const list = season === 'spring' ? RAIN : season === 'autumn' ? LEAVES : SNOW;
    return (
        <div
            className="season-weather pointer-events-none absolute inset-0 z-[1] overflow-hidden"
            data-weather={season}
            aria-hidden
        >
            {list.map((particle, index) => {
                const style = {
                    '--x': `${particle.x}%`,
                    '--drift': `${particle.drift}px`,
                    '--drift-mid': `${particle.driftMid}px`,
                    '--duration': `${particle.duration}s`,
                    '--delay': `-${particle.delay}s`,
                    '--length': `${particle.length}px`,
                    '--width': `${particle.width}px`,
                    '--opacity': particle.opacity,
                    '--spin': `${particle.spin}deg`,
                    '--spin-mid': `${particle.spinMid}deg`,
                    ...(particle.color ? { '--leaf-color': particle.color } : {}),
                } as CSSProperties;
                return <span key={index} className="season-particle" style={style} />;
            })}
        </div>
    );
}
