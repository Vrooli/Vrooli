import type { CSSProperties } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

/** One shimmering placeholder bar. Width is required; height and radius default. */
function Bar({ w, h = 12, r = 6, style }: { w: number | string; h?: number; r?: number; style?: CSSProperties }) {
  return <span className="sk-bar" style={{ width: w, height: h, borderRadius: r, ...style }} />;
}

/**
 * The app frame as a skeleton — rail, topbar and cards — so the first paint
 * already looks like Planner instead of a bare loading label. Shown while the
 * private workspace is being resolved.
 */
export function AccessSkeleton() {
  const { t } = useTranslation();
  return (
    <main className="app" role="status" aria-live="polite" aria-label={t(strings.workspaceAccess.checking)}>
      <div className="world" aria-hidden="true"><div className="skyg" /></div>
      <aside className="sk-rail" aria-hidden="true">
        <div className="sk-brand"><Bar w={30} h={30} r={9} /><Bar w={92} h={15} /></div>
        {[102, 84, 96, 72, 88].map((w, i) => (
          <div className="sk-nav" key={i}><Bar w={18} h={18} r={6} /><Bar w={w} /></div>
        ))}
      </aside>
      <div className="sk-main" aria-hidden="true">
        <div className="sk-topbar"><Bar w="30%" h={34} r={9} /><Bar w={122} h={32} r={11} style={{ marginLeft: "auto" }} /></div>
        <div className="sk-content">
          <Bar w={74} h={11} />
          <Bar w={300} h={38} r={9} style={{ marginTop: 12 }} />
          <div className="sk-grid">
            <div className="glass sk-card"><Bar w="46%" h={14} /><Bar w="92%" /><Bar w="84%" /><Bar w="70%" /></div>
            <div className="glass sk-card"><Bar w="52%" h={14} /><Bar w="88%" /><Bar w="64%" /></div>
          </div>
        </div>
      </div>
    </main>
  );
}

/** A page-area skeleton while a route's code or first data loads. */
export function PageSkeleton() {
  const { t } = useTranslation();
  return (
    <div className="page-skeleton" role="status" aria-live="polite" aria-label={t(strings.observatory.common.loading)}>
      <Bar w={74} h={11} />
      <Bar w={280} h={38} r={9} style={{ marginTop: 12 }} />
      <div className="sk-grid">
        <div className="glass sk-card"><Bar w="40%" h={14} /><Bar w="90%" /><Bar w="76%" /></div>
        <div className="glass sk-card"><Bar w="52%" h={14} /><Bar w="84%" /><Bar w="68%" /></div>
        <div className="glass sk-card"><Bar w="46%" h={14} /><Bar w="88%" /><Bar w="72%" /></div>
      </div>
    </div>
  );
}
