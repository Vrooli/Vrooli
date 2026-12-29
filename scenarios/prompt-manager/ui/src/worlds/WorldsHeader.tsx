/**
 * Shared top-level navigation for the Worlds experience.
 *
 * Desktop shows six primary destinations (World, Chats, Activity, Teams,
 * Tasks, Library) plus More for Profile, Connect, Settings and Help, with the
 * attention bell and account button on the right. Phones keep World, Chats,
 * Activity, Tasks and More in the bottom bar while every destination stays
 * reachable from More.
 */
import { lazy, Suspense, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import {
  Activity,
  Bell,
  BookOpen,
  Compass,
  HelpCircle,
  ListChecks,
  Map,
  MessageCircle,
  MoreHorizontal,
  Orbit,
  Search,
  Settings,
  User,
  Users,
} from 'lucide-react'
const Dialog = lazy(() => import('@vrooli/react-component-library/Dialog/1').then(module => ({ default: module.Dialog })))
import { selectors } from '@/constants/selectors'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldTheme } from './worldTheme'
import './worlds.css'

const Attention = lazy(() => import('../world/hud/Attention'))

function LazyDialog(props: { open: boolean; onClose: () => void; title: string; closeLabel: string; fullScreenMobile?: boolean; children: ReactNode }) {
  return <Suspense fallback={null}><Dialog {...props} /></Suspense>
}

export type WorldsSection =
  | 'world'
  | 'chats'
  | 'activity'
  | 'teams'
  | 'tasks'
  | 'profile'
  | 'connect'
  | 'library'
  | 'graph'
  | 'settings'
  | 'account'

interface HeaderSearch {
  value: string
  onChange: (value: string) => void
  placeholder: string
  ariaLabel: string
  testId?: string
}

export interface WorldsHeaderProps {
  active?: WorldsSection
  search?: HeaderSearch
  previewExit?: string
  unread?: number
  onAttention?: () => void
}

const sectionLabels: Record<WorldsSection, string> = {
  world: 'World', chats: 'Chats', activity: 'Activity', teams: 'Teams', tasks: 'Tasks',
  profile: 'Profile', connect: 'Connect', library: 'Library', graph: 'Graph',
  settings: 'Settings', account: 'Account',
}

export function WorldsHeader({
  active,
  search,
  previewExit,
  unread = 0,
  onAttention,
}: WorldsHeaderProps) {
  const [dialog, setDialog] = useState<'attention' | 'more' | 'help' | null>(null)
  const { profile } = useLocalProfile()
  const theme = useWorldTheme()
  const initial = profile?.kind === 'operator' ? 'O' : 'M'
  const close = () => setDialog(null)

  return (
    <>
      <header>
        <Link className="pm-brand" to="/world" aria-label="Worlds home">
          <span className="pm-brand-mark" aria-hidden="true"><Orbit size={22} strokeWidth={2.4} /></span>
          <strong>Worlds</strong>
        </Link>
        {previewExit && <Link className="pm-sample-exit" to={previewExit}>Exit sample</Link>}
        {active && <span className="pm-mobile-title">{sectionLabels[active]}</span>}
        <nav aria-label="Workspace">
          <Link to="/world" aria-current={active === 'world' ? 'page' : undefined}><Map />World</Link>
          <Link to="/chats" aria-current={active === 'chats' ? 'page' : undefined}>
            <MessageCircle />Chats{unread > 0 && <span aria-label={`${unread} unread chats`}>{unread}</span>}
          </Link>
          <Link to="/activity" aria-current={active === 'activity' ? 'page' : undefined}><Activity />Activity</Link>
          <Link className="pm-nav-teams" to="/teams" aria-current={active === 'teams' ? 'page' : undefined}><Users />Teams</Link>
          <Link to="/tasks" aria-current={active === 'tasks' ? 'page' : undefined}><ListChecks />Tasks</Link>
          <Link className="pm-nav-library" to="/library" aria-current={active === 'library' ? 'page' : undefined}><BookOpen />Library</Link>
          <button type="button" className="pm-more-nav"
            aria-current={active && ['profile', 'connect', 'settings'].includes(active) ? 'page' : undefined}
            aria-label="More" title="More destinations" onClick={() => setDialog('more')}>
            <MoreHorizontal />More
          </button>
        </nav>
        {search && (
          <label className="pm-header-search">
            <Search size={18} aria-hidden="true" />
            <input
              type="search"
              aria-label={search.ariaLabel}
              placeholder={search.placeholder}
              data-testid={search.testId}
              value={search.value}
              onChange={event => search.onChange(event.target.value)}
            />
          </label>
        )}
        <button type="button" className="pm-attention" aria-label="Attention" title="Attention"
          onClick={() => { if (onAttention) onAttention(); else setDialog('attention') }}>
          <Bell /><span className="pm-attention-label">Attention</span>
        </button>
        <Link className="pm-account-button" to="/account" aria-label="Account" title="Account">
          <span className="pm-avatar"><User size={18} aria-hidden="true" /><b aria-hidden="true">{initial}</b></span>
        </Link>
      </header>
      {dialog === 'attention' && (
        <LazyDialog open onClose={close} title="Attention" closeLabel="Close attention" fullScreenMobile>
          <div className="pm-worlds-portal pm-worlds-dialog-body" data-world={theme}>
            <Suspense fallback={<p role="status">Opening Attention…</p>}><Attention /></Suspense>
          </div>
        </LazyDialog>
      )}
      {dialog === 'more' && (
        <LazyDialog open onClose={close} title="More" closeLabel="Close menu" fullScreenMobile>
          <div className="pm-worlds-portal" data-world={theme}>
            <nav className="pm-more-links" aria-label="More destinations">
              <button type="button" onClick={() => { setDialog('attention') }}><Bell />Attention</button>
              <Link to="/teams" aria-current={active === 'teams' ? 'page' : undefined} onClick={close}><Users />Teams</Link>
              <Link to="/profile" aria-current={active === 'profile' ? 'page' : undefined} onClick={close}><User />Profile</Link>
              <Link to="/connect" aria-current={active === 'connect' ? 'page' : undefined} onClick={close}><Compass />Connect</Link>
              <Link to="/library" aria-current={active === 'library' ? 'page' : undefined} onClick={close}><BookOpen />Library</Link>
              <Link to="/settings" aria-current={active === 'settings' ? 'page' : undefined} onClick={close} title="World Settings" data-testid={selectors.viewOverlay.settingsButton}>
                <Settings />Settings
              </Link>
              <button type="button" onClick={() => setDialog('help')}><HelpCircle />Help</button>
            </nav>
          </div>
        </LazyDialog>
      )}
      {dialog === 'help' && (
        <LazyDialog open onClose={close} title="Help" closeLabel="Close help" fullScreenMobile>
          <div className="pm-worlds-portal pm-worlds-help" data-world={theme}>
            <p>Worlds shows your agents, their conversations, and the work they produce.</p>
            <ul>
              <li><strong>World</strong> — browse your agents by island or list.</li>
              <li><strong>Chats</strong> — open a conversation and follow the run.</li>
              <li><strong>Activity</strong> — review reports and execution history.</li>
              <li><strong>Teams</strong> — see relationships, membership and execution limits.</li>
              <li><strong>Tasks</strong> — keep a personal inbox and follow team work.</li>
              <li><strong>Library</strong> — reuse prompts, templates and skills.</li>
              <li><strong>More</strong> — profiles, connections, settings and help.</li>
            </ul>
            <p>Local features work without a Vrooli account. Account linking is optional.</p>
          </div>
        </LazyDialog>
      )}
    </>
  )
}
