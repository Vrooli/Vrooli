import { useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { Search } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldRoster } from '@/world/data/roster'
import AgentProfile from '@/world/hud/AgentProfile'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'

export default function ProfilePage() {
  const { agentId } = useParams()
  const navigate = useNavigate()
  const location = useLocation()
  const allowDefaultTeam = location.pathname.startsWith('/profile/')
  const { profile, error } = useLocalProfile()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const [query, setQuery] = useState('')

  if (agentId) {
    return (
      <PageFrame active="profile">
        <div className="pm-worlds-scroll">
          {error && !profile ? <div className="pm-worlds-page"><p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p></div>
            : !profile ? <div className="pm-worlds-page"><p role="status">Checking local access…</p></div>
            : <div className="pm-worlds-embed">
                <AgentProfile
                  key={JSON.stringify([profile.scope, agentId])}
                  id={agentId}
                  scope={profile.scope}
                  roster={roster}
                  query={query}
                  clear={() => setQuery('')}
                  onChat={key => navigate(`/chats?c=${encodeURIComponent(key)}`)}
                  onReport={runId => navigate(`/activity?run=${encodeURIComponent(runId)}`)}
                  allowDefaultTeam={allowDefaultTeam}
                />
              </div>}
        </div>
      </PageFrame>
    )
  }

  const people = roster.agents.filter(agent => agent.memberType !== 'contractor')
  const term = query.trim().toLowerCase()
  const matches = people.filter(agent => !term || [agent.name, agent.id].some(value => value.toLowerCase().includes(term)))

  return (
    <PageFrame active="profile">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <div className="pm-worlds-eyebrow">Worlds / Agents</div>
        <h1>Your agents</h1>
        <p className="pm-worlds-subtitle">Open a profile to review instructions, access, automation and recent work.</p>
        <div className="pm-worlds-toolbar">
          <label className="pm-worlds-search">
            <Search size={18} aria-hidden="true" />
            <input type="search" aria-label="Find an agent" placeholder="Find an agent" value={query}
              onChange={event => setQuery(event.target.value)} />
          </label>
        </div>
        {error && !profile ? <p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p>
          : !roster.ready && !people.length ? <p role="status">Loading agents…</p>
          : matches.length === 0 ? <div className="pm-worlds-empty"><strong>No agents match</strong><p>Try another name or connect an agent.</p></div>
          : (
            <div className="pm-profile-grid">
              {matches.map(agent => {
                const teams = roster.teams.filter(item => item.memberIds.includes(agent.id))
                const team = teams[0]
                const label = teams.length > 1
                  ? `${teams.length} teams · ${team?.name}`
                  : team?.name || (agent.memberType === 'contractor' ? 'Active run' : 'Independent agent')
                return (
                  <Link className="pm-profile-card" key={agent.id} to={`/profile/${encodeURIComponent(agent.id)}`}>
                    <PortraitIcon agentId={agent.id} />
                    <span>
                      <strong>{agent.name}</strong>
                      <small>{label}</small>
                    </span>
                  </Link>
                )
              })}
            </div>
          )}
      </div>
    </PageFrame>
  )
}
