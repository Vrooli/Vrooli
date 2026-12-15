import type { ReactNode } from 'react';
import { Activity, Bell, CalendarClock, History, Layers, Server } from 'lucide-react';
import { Link, useLocation } from 'react-router-dom';

const destinations = [
  { id: 'dashboard', label: 'Overview', path: '/', icon: Activity },
  { id: 'plan', label: 'Plan', path: '/plan', icon: CalendarClock },
  { id: 'workloads', label: 'Workloads', path: '/workloads', icon: Layers },
  { id: 'history', label: 'History', path: '/history', icon: History },
  { id: 'incidents', label: 'Incidents', path: '/incidents', icon: Bell },
];

interface Props {
  subjectSearch: string;
  prepare: (id: string) => void;
  header: ReactNode;
  children: ReactNode;
}

export function VegaShell({ subjectSearch, prepare, header, children }: Props) {
  const { pathname } = useLocation();
  const active = pathname.startsWith('/metrics/') ? '/'
    : ['/logs', '/forensics', '/scripts', '/reports'].includes(pathname) ? '/incidents' : pathname;
  return <div className="app" data-testid="app-shell">
    <a className="vega-skip" href="#vega-main" onClick={event => { event.preventDefault(); document.getElementById('vega-main')?.focus(); }}>Skip to content</a>
    <header className="vega-header">
      <Link className="vega-brand" aria-label="Vega home" to={{ pathname: '/', search: subjectSearch }}>
        <Activity aria-hidden="true" size={24} /><span className="vega-wordmark">Vega</span><span className="vega-page">{destinations.find(item => item.path === pathname)?.label ?? 'Vega'}</span>
      </Link>
      <nav className="vega-nav" aria-label="Primary" data-testid="app-shell-tabs">
        {destinations.map(({ id, label, path, icon: Icon }) => (
          <Link key={id} to={{ pathname: path, search: subjectSearch }} data-testid={'nav-' + id}
            aria-current={active === path ? 'page' : undefined}
            onFocus={() => { prepare(id); }} onPointerEnter={() => { prepare(id); }} onPointerDown={() => { prepare(id); }}>
            <Icon size={18} aria-hidden="true" />{label}
          </Link>
        ))}
        <Link className="vega-fleet" to="/fleet" aria-current={pathname === '/fleet' ? 'page' : undefined}><Server size={18} aria-hidden="true" />Fleet</Link>
      </nav>
      {header}
    </header>
    <main id="vega-main" className="main-content" data-testid="app-shell-main" tabIndex={-1}>{children}</main>
  </div>;
}
