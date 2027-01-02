import './ShellSkeleton.css'

/**
 * Route-level loading shell. Renders the same warm header and surface frame as
 * the Worlds pages so a cold load never flashes an empty white document.
 */
export function ShellSkeleton() {
  return (
    <div className="pm-shell-skeleton" role="status" aria-live="polite" aria-label="Opening Worlds">
      <header className="pm-shell-skeleton-head" aria-hidden="true">
        <span className="pm-shell-brand"><span className="pm-shell-brand-mark" />Worlds</span>
        <span className="pm-shell-nav">
          <i /><i /><i /><i /><i /><i />
        </span>
        <span className="pm-shell-search" />
        <span className="pm-shell-round" />
      </header>
      <main className="pm-shell-skeleton-main" aria-hidden="true">
        <div className="pm-shell-page">
          <span className="pm-shell-line" style={{ width: '18%' }} />
          <span className="pm-shell-title" />
          <span className="pm-shell-line" style={{ width: '54%' }} />
          <div className="pm-shell-card">
            <span className="pm-shell-line" style={{ width: '32%' }} />
            <span className="pm-shell-row" />
            <span className="pm-shell-row" />
            <span className="pm-shell-row" />
          </div>
          <div className="pm-shell-card">
            <span className="pm-shell-line" style={{ width: '24%' }} />
            <span className="pm-shell-row" />
            <span className="pm-shell-row" />
          </div>
        </div>
      </main>
      <span className="pm-shell-sr">Opening Worlds…</span>
    </div>
  )
}
