export const SEASONS = [
    {
        id: 'spring',
        label: '春天',
        tagline: '春雨 · 淡绿',
        description: '淡绿色的花园，下着柔和的春雨',
        icon: 'rain',
        preview: 'linear-gradient(135deg, #edf6e6 0%, #cbe3ba 56%, #aece9d 100%)',
    },
    {
        id: 'summer',
        label: '夏天',
        tagline: '绿荫 · 明亮',
        description: '明亮的草地，充满夏日阳光',
        icon: 'sun',
        preview: 'linear-gradient(135deg, #eef8cf 0%, #a9d477 55%, #7db34f 100%)',
    },
    {
        id: 'autumn',
        label: '秋天',
        tagline: '金叶 · 暖黄',
        description: '暖金色的草地，飘落着秋叶',
        icon: 'leaf',
        preview: 'linear-gradient(135deg, #fbf0c9 0%, #e0bd6b 56%, #c48a43 100%)',
    },
    {
        id: 'winter',
        label: '冬天',
        tagline: '落雪 · 银白',
        description: '银白色的花园，正在安静地下雪',
        icon: 'snow',
        preview: 'linear-gradient(135deg, #f7fbfd 0%, #d8e7ed 56%, #adc9d5 100%)',
    },
] as const;

export type Season = (typeof SEASONS)[number]['id'];
export type SeasonIcon = (typeof SEASONS)[number]['icon'];

export function normalizeSeason(value: string | null | undefined): Season {
    const found = SEASONS.find((season) => season.id === value);
    return found?.id ?? 'summer';
}
