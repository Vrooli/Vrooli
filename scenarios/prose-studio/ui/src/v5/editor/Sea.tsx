import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { Stats } from "./findings";
export function Sea({
  stats,
  chosen,
  choose,
}: {
  stats: Stats;
  chosen?: number;
  choose: (index: number) => void;
}) {
  const { t } = useTranslation();

  const sampled = stats.lines.filter(
    (_, i) => i % Math.max(1, Math.ceil(stats.lines.length / 100)) === 0,
  );
  const points = sampled.map((line, i) => ({
    x: 54 + (i * 692) / Math.max(1, sampled.length - 1),
    y: 85 - Math.min(62, line.words * 2.7),
  }));
  let d = "M-30 115";
  let prev = { x: -30, y: 115 };
  for (const point of [...points, { x: 842, y: 130 }]) {
    const mid = (prev.x + point.x) / 2;
    d += ` C${mid} ${prev.y} ${mid} ${point.y} ${point.x} ${point.y}`;
    prev = point;
  }
  return (
    <div className="pfChart">
      <svg
        viewBox="0 0 800 120"
        className="pfSea"
        preserveAspectRatio="none"
        aria-hidden
      >
        <defs>
          <linearGradient id="edSea" x2="0" y2="1">
            <stop stopColor="#141639" />
            <stop offset="1" stopColor="#315a79" />
          </linearGradient>
          <linearGradient id="edWave" x2="0" y2="1">
            <stop stopColor="#448ca1" />
            <stop offset="1" stopColor="#10294c" />
          </linearGradient>
        </defs>
        <rect width="800" height="120" fill="url(#edSea)" />
        {Array.from({ length: 55 }, (_, i) => (
          <circle
            key={i}
            cx={(i * 313) % 800}
            cy={(i * i) % 87}
            r=".72"
            fill="#ffd692"
          />
        ))}
        <circle cx="735" cy="60" r="44" fill="#fda66933" />
        <circle cx="735" cy="60" r="32" fill="#ffd18a" />
        <path d={d + " V150 H-30 Z"} fill="url(#edWave)" />
        {Array.from({ length: 10 }, (_, i) => (
          <path
            key={i}
            d={d}
            transform={`translate(0 ${i * 5})`}
            fill="none"
            stroke="#acf5ec"
            opacity={1 - i * 0.095}
          />
        ))}
        {points.map(({ x, y }, i) => (
          <g key={x}>
            <path d={`M${x} ${y}V120`} stroke="#a3c8cb" strokeDasharray="2 4" />
            <circle
              cx={x}
              cy={y}
              r={4}
              stroke="#132746"
              strokeWidth={2}
              fill={chosen === i ? "#ffb856" : "#9de9df"}
            />
          </g>
        ))}
      </svg>
      <input
        type="range"
        aria-label={t(strings.studioEditor.exploreSentenceLengths)}
        min={0}
        max={Math.max(0, stats.lines.length - 1)}
        value={chosen ?? 0}
        disabled={!stats.lines.length}
        onChange={(e) => choose(Number(e.target.value))}
      />
    </div>
  );
}
