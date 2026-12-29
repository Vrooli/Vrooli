import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { TopicSelectionWizard } from '@/components/topic/TopicSelectionWizard'

export default function TopicWizardPage() {
  const navigate = useNavigate()
  return (
    <PageFrame active="library">
      <div className="pm-worlds-page pm-worlds-page-wide pm-advanced-editor-page">
        <Link className="pm-team-back" to="/library">
          <ArrowLeft size={17} aria-hidden="true" />Library
        </Link>
        <section className="pm-worlds-card pm-worlds-editor-card" aria-label="Topic selection wizard">
          <TopicSelectionWizard onClose={() => navigate('/library')} className="h-full" />
        </section>
      </div>
    </PageFrame>
  )
}
