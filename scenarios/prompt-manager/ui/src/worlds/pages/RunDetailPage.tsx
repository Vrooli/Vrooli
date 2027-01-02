import { Link, Navigate, useLocation, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { RunEditorPanel } from '@/components/editor/RunEditorPanel'

export default function RunDetailPage() {
  const { runId = '' } = useParams()
  const location = useLocation()
  const navigate = useNavigate()
  const { profile, error, refresh } = useLocalProfile()
  const state: unknown = location.state
  const workState = state && typeof state === 'object' && 'workScope' in state
    ? state as { workScope?: unknown }
    : null

  if (workState) {
    if (error) {
      return (
        <PageFrame active="activity">
          <div className="pm-worlds-page">
            <p className="pm-worlds-error" role="alert">
              Couldn’t check local access. <button type="button" className="pm-worlds-button" onClick={refresh}>Check again</button>
            </p>
          </div>
        </PageFrame>
      )
    }
    if (!profile) {
      return (
        <PageFrame active="activity">
          <div className="pm-worlds-page"><p role="status">Checking local access…</p></div>
        </PageFrame>
      )
    }
    if (profile.scope !== workState.workScope) return <Navigate to="/world" replace />
  }

  return (
    <PageFrame active="activity">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to="/activity">
          <ArrowLeft size={17} aria-hidden="true" />All activity
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card pm-run-detail-card" aria-label="Run details">
          {runId
            ? <RunEditorPanel runId={runId} onClose={() => navigate('/activity')} />
            : <p className="pm-team-muted-note">No run ID was provided.</p>}
        </section>
      </div>
    </PageFrame>
  )
}
