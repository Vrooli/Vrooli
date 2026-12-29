import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { ActionEditorPanel } from '@/components/action/ActionEditorPanel'

export default function ActionDetailPage() {
  const { actionId = '' } = useParams()
  const navigate = useNavigate()
  return (
    <PageFrame active="library">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to="/library">
          <ArrowLeft size={17} aria-hidden="true" />Library
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card" aria-label="Action editor">
          {actionId
            ? <ActionEditorPanel actionId={actionId} onClose={() => navigate('/library')} className="h-full" />
            : <p className="pm-team-muted-note">No action was provided.</p>}
        </section>
      </div>
    </PageFrame>
  )
}
