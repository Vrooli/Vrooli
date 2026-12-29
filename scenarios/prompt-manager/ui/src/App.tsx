/**
 * App.tsx - Main application entry point.
 *
 * Provides:
 * - Error boundaries for graceful error handling
 * - Theme context for light/dark mode support
 *
 * Note: QueryClientProvider is already configured in main.tsx.
 * Route-first navigation keeps world, graph, and detail surfaces in browser
 * history instead of treating detail surfaces like transient dialogs.
 */

import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { getProxyInfo } from '@vrooli/api-base/client/detect'
import { ErrorBoundary } from './components/AppErrorBoundary'
import { ThemeProvider } from './hooks/use-theme'
import { WorldThemeProvider } from './worlds/worldTheme'
import { lazy, Suspense } from 'react'
import { Toast, ToastManagerProvider } from './components/shared/ToastManager'

import { PageFrame } from './worlds/PageFrame'
import { startView } from './worlds/world/playPreferences'
import { ShellSkeleton } from './worlds/ShellSkeleton'
const ConnectAgents = lazy(() => import('./components/sources/ConnectAgents'))
const WorldPage = lazy(() => import('./worlds/pages/WorldPage'))
const Connections = lazy(() => import('./world/hud/Connections'))
const ChatsPage = lazy(() => import('./worlds/pages/ChatsPage'))
const ActivityPage = lazy(() => import('./worlds/pages/ActivityPage'))
const TasksPage = lazy(() => import('./worlds/pages/TasksPage'))
const ProfilePage = lazy(() => import('./worlds/pages/ProfilePage'))
const SettingsPage = lazy(() => import('./worlds/pages/SettingsPage'))
const AccountPage = lazy(() => import('./worlds/pages/AccountPage'))
const LibraryPage = lazy(() => import('./worlds/pages/LibraryPage'))
const TeamsPage = lazy(() => import('./worlds/pages/TeamsPage'))
const TeamDetailPage = lazy(() => import('./worlds/pages/TeamDetailPage'))
const AgentWorkspacePage = lazy(() => import('./worlds/pages/AgentWorkspacePage'))
const RunDetailPage = lazy(() => import('./worlds/pages/RunDetailPage'))
const GraphExplorerPage = lazy(() => import('./worlds/pages/GraphExplorerPage'))
const SkillDetailPage = lazy(() => import('./worlds/pages/SkillDetailPage'))
const TopicDetailPage = lazy(() => import('./worlds/pages/TopicDetailPage'))
const TopicWizardPage = lazy(() => import('./worlds/pages/TopicWizardPage'))
const ActionDetailPage = lazy(() => import('./worlds/pages/ActionDetailPage'))

function HomeRedirect() {
  const destination = startView.useChoice() === 'chats' ? '/chats' : '/world'
  return <Navigate to={destination} replace />
}

function ConnectRoute() {
  return <PageFrame active="connect"><div className="pm-worlds-embed"><ConnectAgents embedded /></div></PageFrame>
}

function WorkspaceRoute() {
  return new URLSearchParams(useLocation().search).get('mode') === 'advanced'
    ? <GraphExplorerPage />
    : <PageFrame active="graph"><div className="pm-worlds-embed"><Connections query="" clear={() => undefined} /></div></PageFrame>
}

function getRouterBasename(): string {
	const proxyInfo = getProxyInfo()
	const proxyPath = proxyInfo ? proxyInfo.primary.path ?? proxyInfo.basePath : undefined
  return proxyPath ? proxyPath.replace(/\/+$/, '') : ''
}

export default function App() {
  const basename = getRouterBasename()

  return (
    <ErrorBoundary>
      <WorldThemeProvider>
        <ThemeProvider>
        <ToastManagerProvider defaultDurationMs={4000} maxVisible={5}>
          <BrowserRouter basename={basename}>
            <Suspense fallback={<ShellSkeleton />}>
            <Routes>
              <Route path="/" element={<HomeRedirect />} />
              <Route path="/world" element={<WorldPage />} />
              <Route path="/chats" element={<ChatsPage />} />
              <Route path="/chats/:agentId" element={<ChatsPage />} />
              <Route path="/activity" element={<ActivityPage />} />
              <Route path="/tasks" element={<TasksPage />} />
              <Route path="/teams" element={<TeamsPage />} />
              <Route path="/profile" element={<ProfilePage />} />
              <Route path="/profile/:agentId" element={<ProfilePage />} />
              <Route path="/settings" element={<SettingsPage />} />
              <Route path="/account" element={<AccountPage />} />
              <Route path="/connect" element={<ConnectRoute />} />
              <Route path="/library" element={<LibraryPage />} />
              <Route path="/graph" element={<WorkspaceRoute />} />
              <Route path="/skills/:skillId" element={<SkillDetailPage />} />
              <Route path="/agents/:agentId/profile" element={<ProfilePage />} />
              <Route path="/agents/:agentId" element={<AgentWorkspacePage />} />
              <Route path="/teams/:teamId" element={<TeamDetailPage />} />
              <Route path="/runs/:runId" element={<RunDetailPage />} />
              <Route path="/topics/new" element={<TopicWizardPage />} />
              <Route path="/topics/:topicId" element={<TopicDetailPage />} />
              <Route path="/actions/:actionId" element={<ActionDetailPage />} />
              <Route path="*" element={<Navigate to="/world" replace />} />
            </Routes>
            </Suspense>
          </BrowserRouter>
          <Toast label="Notifications" />
        </ToastManagerProvider>
        </ThemeProvider>
      </WorldThemeProvider>
    </ErrorBoundary>
  )
}
