import { lazy, Suspense, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { PageFrame } from '../PageFrame'
import { PanelErrorBoundary } from '@/components/PanelErrorBoundary'
import { ViewOverlay } from '@/components/shared/ViewOverlay'
import { graphPath, worldPath } from '@/app/routes/route-paths'

const GraphView = lazy(() =>
  import('@/components/graph/GraphView').then(({ GraphView: Component }) => ({ default: Component })),
)
const OperatingMapFlow = lazy(() =>
  import('@/components/graph/OperatingMapFlow').then(({ OperatingMapFlow: Component }) => ({ default: Component })),
)
const GraphSettingsContent = lazy(() =>
  import('@/components/graph/GraphSettingsContent').then(({ GraphSettingsContent: Component }) => ({ default: Component })),
)
const GraphHelpContent = lazy(() =>
  import('@/components/graph/GraphHelpContent').then(({ GraphHelpContent: Component }) => ({ default: Component })),
)
const GraphQueryPanel = lazy(() =>
  import('@/components/graph/GraphQueryPanel').then(({ GraphQueryPanel: Component }) => ({ default: Component })),
)

function SurfaceLoading({ label }: { label: string }) {
  return (
    <div className="pm-graph-loading" role="status">
      Loading {label}…
    </div>
  )
}

export default function GraphExplorerPage() {
  const navigate = useNavigate()
  const [graphProjection, setGraphProjection] = useState<'relationships' | 'flow'>(() =>
    typeof window !== 'undefined' && localStorage.getItem('pm.graphProjection') === 'flow' ? 'flow' : 'relationships',
  )
  const selectGraphProjection = (projection: 'relationships' | 'flow') => {
    setGraphProjection(projection)
    localStorage.setItem('pm.graphProjection', projection)
  }
  return (
    <PageFrame active="graph">
      <div className="pm-worlds-page pm-worlds-page-wide pm-graph-explorer-page">
        <section className="pm-graph-explorer-shell" aria-label="Advanced graph">
          <div className="pm-graph-projection-toggle" role="group" aria-label="Graph projection">
            {(['relationships', 'flow'] as const).map((projection) => (
              <button
                key={projection}
                type="button"
                aria-pressed={graphProjection === projection}
                onClick={() => selectGraphProjection(projection)}
              >
                {projection === 'relationships' ? 'Relationships' : 'Flow'}
              </button>
            ))}
          </div>
          <PanelErrorBoundary panelName="Graph View" className="h-full">
            <div className="pm-graph-explorer-canvas">
              <Suspense fallback={<SurfaceLoading label="graph" />}>
                {graphProjection === 'flow' ? <OperatingMapFlow /> : <GraphView className="h-full" />}
              </Suspense>
            </div>
          </PanelErrorBoundary>
          <ViewOverlay
            homeView="graph"
            onHomeViewChange={(view) => navigate(view === 'graph' ? graphPath() : worldPath())}
            leftPanelContent={
              <PanelErrorBoundary panelName="Graph Queries">
                <Suspense fallback={<SurfaceLoading label="graph tools" />}>
                  <GraphQueryPanel />
                </Suspense>
              </PanelErrorBoundary>
            }
            settingsContent={
              <Suspense fallback={<SurfaceLoading label="graph settings" />}>
                <GraphSettingsContent />
              </Suspense>
            }
            settingsTitle="Graph Settings"
            helpContent={
              <Suspense fallback={<SurfaceLoading label="graph help" />}>
                <GraphHelpContent />
              </Suspense>
            }
            helpTitle="Graph Help"
          />
        </section>
      </div>
    </PageFrame>
  )
}
