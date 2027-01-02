import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { TopicEditorPanel } from '@/components/topic/TopicEditorPanel'

export default function TopicDetailPage() {
  const { topicId = '' } = useParams()
  const navigate = useNavigate()
  return (
    <PageFrame active="library">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to="/library">
          <ArrowLeft size={17} aria-hidden="true" />Library
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card" aria-label="Topic editor">
          {topicId
            ? <TopicEditorPanel topicId={topicId} onClose={() => navigate('/library')} className="h-full" />
            : <p className="pm-team-muted-note">No topic was provided.</p>}
        </section>
      </div>
    </PageFrame>
  )
}
