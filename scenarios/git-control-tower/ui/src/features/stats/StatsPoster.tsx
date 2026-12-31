import type { Ref } from "react";
import type { RepoStats } from "../../lib/api-repo-stats";

const colors = ["#62e4dc", "#839aff", "#c3a1ff", "#ffab93", "#f6d574", "#83d397", "#8799ac"];
const format = new Intl.NumberFormat("en-US").format;
const mono = "monospace";

function Composition({ groups, stats }: {
  groups: { language: string; lines: number }[];
  stats: RepoStats;
}) {
  const total = Math.max(1, stats.lines);
  return (
    <>
      <circle r="116" fill="none" stroke="#203245" strokeWidth="22" />
      {groups.map(({ language, lines }, i) => {
        const share = lines / total;
        const offset = groups.slice(0, i).reduce((sum, item) => sum + item.lines, 0) / total;
        return (
          <circle key={language} r="116" fill="none" stroke={colors[i]} strokeWidth="22"
            pathLength="100" strokeDasharray={`${share * 100} 100`}
            transform={`rotate(${offset * 360 - 90})`} />
        );
      })}
      {Array.from({ length: 120 }, (_, i) => (
        <path key={i} d={i % 10 ? "M0 -132v4" : "M0 -139v11"} stroke="#668099"
          transform={`rotate(${i * 3})`} />
      ))}
      <text textAnchor="middle" y="5" fontSize="46" fontWeight="600">{stats.languages.length}</text>
      <text textAnchor="middle" y="31" fontSize="13" fill="#b6c6da" letterSpacing="2">LANGUAGES</text>
    </>
  );
}

function Activity({ weeks, width }: { weeks: RepoStats["weeks"]; width: number }) {
  const peak = Math.max(1, ...weeks.map(w => w.commits));
  const step = width / Math.max(1, weeks.length);
  return (
    <g>
      {[0, 40, 80].map(y => <path key={y} d={`M0 ${y}h${width}`} stroke="#26374b" strokeDasharray="3 5" />)}
      {weeks.map(({ start, commits }, i) => {
        const height = 80 * commits / peak;
        return (
          <rect key={start} x={i * step} y={80 - height} width={Math.max(1, step * 0.75)}
            height={height} rx="2" fill="url(#stats-bars)">
            <title>{start} · {format(commits)} commits</title>
          </rect>
        );
      })}
      <text y="104" fill="#a8bbcf" fontSize="14" fontFamily={mono}>{weeks[0]?.start}</text>
      <text x={width} y="104" textAnchor="end" fill="#a8bbcf" fontSize="14">This week</text>
    </g>
  );
}

interface Props {
  stats: RepoStats;
  name: string;
  date: string;
  portrait: boolean;
  posterRef: Ref<SVGSVGElement>;
}

export function StatsPoster({ stats, name, date, portrait, posterRef }: Props) {
  const width = portrait ? 440 : 960;
  const height = portrait ? 912 : 658;
  const pad = portrait ? 28 : 52;
  const inner = width - 2 * pad;
  const commits = stats.weeks.reduce((sum, week) => sum + week.commits, 0);
  const languages = [...stats.languages].sort((a, b) => b.lines - a.lines);
  const rows = languages.length <= colors.length ? languages : [
    ...languages.slice(0, 6),
    { language: "Other", lines: languages.slice(6).reduce((sum, item) => sum + item.lines, 0) }
  ];
  const maxName = portrait ? 15 : 38;
  const title = name.length > maxName ? name.slice(0, maxName - 1) + "…" : name;
  return (
    <svg ref={posterRef} xmlns="http://www.w3.org/2000/svg" width={width} height={height}
      viewBox={`0 0 ${width} ${height}`} className="block h-auto w-full"
      role="img" aria-label={`${name}, ${format(stats.lines)} lines of code across ${format(stats.files)} source files, ${stats.languages.length} languages and ${format(commits)} commits in ${stats.weeks.length} weeks · Peak {format(Math.max(0, ...stats.weeks.map(week => week.commits)))}/wk`}
      fontFamily="system-ui, sans-serif" fill="#f3f7ff">
      <defs>
        <radialGradient id="stats-sky" cx="80%" cy="24%" r="78%">
          <stop stopColor="#15394a" />
          <stop offset=".56" stopColor="#101e33" />
          <stop offset="1" stopColor="#0a1323" />
        </radialGradient>
        <linearGradient id="stats-bars" x2="0" y2="1" gradientUnits="objectBoundingBox">
          <stop stopColor="#73f1df" />
          <stop offset="1" stopColor="#567de1" />
        </linearGradient>
      </defs>
      <rect width={width} height={height} fill="url(#stats-sky)" />
      <g transform={`translate(${pad} 0)`}>
        <g transform="translate(1 35)" stroke="#62e4dc" fill="none" strokeWidth="2.5">
          <path d="M4 4v19M4 18C4 10 20 16 20 6" />
          <circle cx="4" cy="2" r="3" /><circle cx="20" cy="3" r="3" /><circle cx="4" cy="24" r="3" />
        </g>
        <text x="39" y="56" fontSize="23" fontWeight="600">{title}</text>
        <text x={inner} y="54" textAnchor="end" fontFamily={mono} fontSize="15" fill="#a8bbcf">{date}</text>
        <text y="115" fill="#79e4dc" fontSize="15" fontWeight="600" letterSpacing="2.4">LINES OF CODE</text>
        <text y={portrait ? 189 : 204} fontSize={Math.min(portrait ? 70 : 94, (portrait ? 625 : 820) / format(stats.lines).length)}
          fontWeight="600" letterSpacing="-3">{format(stats.lines)}</text>
        <text y={portrait ? 223 : 246} fill="#c3d2e5" fontSize="20">{format(stats.files)} source files</text>
        <g transform={portrait ? "translate(192 390)" : "translate(674 235)"}>
          <Composition groups={rows} stats={stats} />
        </g>
        <g transform={portrait ? "translate(0 565)" : "translate(0 298)"}>
          {rows.map(({ language, lines }, i) => {
            const label = language === "Protocol Buffers" ? "Protobuf" : language;
            const maxLength = portrait ? 11 : 15;
            const x = (i % 2) * (portrait ? 202 : 246);
            const y = Math.floor(i / 2) * 29;
            const pct = stats.lines ? 100 * lines / stats.lines : 0;
            return (
              <g key={language} transform={`translate(${x} ${y})`}>
                <circle r="5" cy="-5" cx="5" fill={colors[i]} />
                <text x="20" fontSize="16">{label.length > maxLength ? label.slice(0, maxLength - 1) + "…" : label}</text>
                <text x={portrait ? 181 : 213} fontFamily={mono} fontSize="15" textAnchor="end" fill="#bacbdd">
                  {pct > 0 && pct < 0.1 ? "<0.1" : pct.toFixed(1)}%
                </text>
              </g>
            );
          })}
        </g>
        <g transform={`translate(0 ${height - 170})`}>
          <path d={`M0 -58h${inner}`} stroke="#2a3a50" />
          <text y="-24" fontSize="18" fontWeight="600">{format(commits)} commits</text>
          <text y="-24" x={inner} textAnchor="end" fontSize="15" fill="#bacbdd">{stats.weeks.length} weeks · Peak {format(Math.max(0, ...stats.weeks.map(week => week.commits)))}/wk</text>
          <Activity weeks={stats.weeks} width={inner} />
          <text y="145" fontFamily={mono} fontSize="14" fill="#a8bbcf">{stats.revision.slice(0, 9)}</text>
          <text y="145" x={inner} textAnchor="end" fontSize="14" fill="#a8bbcf">Git Control Tower</text>
        </g>
      </g>
    </svg>
  );
}
