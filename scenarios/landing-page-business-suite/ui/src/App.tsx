// DOC: docs/concepts/ARCHITECTURE.md - UI architecture and component structure
// DOC: docs/QUICKSTART.md - Getting started guide
// DOC: docs/guides/ADMIN_GUIDE.md - Admin portal usage
//
// App.tsx is a thin composer: it wires the providers and delegates the
// route table to per-surface modules under app/routes/.
import { Suspense } from 'react';
import { BrowserRouter, Routes } from 'react-router-dom';
import { getProxyInfo } from '@vrooli/api-base';
import { AdminAuthProvider } from './app/providers/AdminAuthProvider';
import { UserAuthProvider } from './app/providers/UserAuthProvider';
import { LandingVariantProvider } from './app/providers/LandingVariantProvider';
import { ErrorBoundary } from './shared/ui/ErrorBoundary';
import { Toast } from '@vrooli/react-component-library/Toast/1';
import { ToastManagerProvider } from '@vrooli/react-component-library/ToastManager/1';
import { publicRoutes } from './app/routes/publicRoutes';
import { adminRoutes } from './app/routes/adminRoutes';
import { userAuthRoutes } from './app/routes/userAuthRoutes';
import { PublicPresentationState } from './surfaces/public-landing/presentation/PublicPresentationState';
import { ActionDialogProvider } from './shared/ui/ActionDialogProvider';

export default function App() {
  // INTEROP-CRITICAL: BrowserRouter must retain the proxy path when this UI is
  // served inside a scenario host or tunnel rather than at the origin root.
  const proxyInfo = getProxyInfo();
  const basename = (proxyInfo?.primary.path ?? proxyInfo?.basePath ?? '').replace(/\/+$/, '');

  return (
    <ErrorBoundary level="app" name="App">
      <BrowserRouter basename={basename}>
        <ToastManagerProvider defaultDurationMs={4000} maxVisible={5}>
          <ActionDialogProvider>
          <AdminAuthProvider>
            <UserAuthProvider>
              <LandingVariantProvider>
                <Suspense fallback={<RouteLoadingFallback />}>
                  <Routes>
                    {publicRoutes}
                    {userAuthRoutes}
                    {adminRoutes}
                  </Routes>
                </Suspense>
              </LandingVariantProvider>
            </UserAuthProvider>
          </AdminAuthProvider>
          </ActionDialogProvider>
          <Toast />
        </ToastManagerProvider>
      </BrowserRouter>
    </ErrorBoundary>
  );
}

function RouteLoadingFallback() {
  // Admin screens keep their own surface; public pages load over the night canvas.
  return window.location.pathname.includes('/admin')
    ? <div className="min-h-full bg-bg-base flex items-center justify-center"><div className="animate-pulse text-app-muted-foreground">Loading...</div></div>
    : <PublicPresentationState state="loading" />;
}
