/* eslint-disable react-refresh/only-export-components */
import React, { ReactNode, lazy } from 'react';
import { Outlet, Route } from 'react-router-dom';
import { useUserAuth } from '../providers/useUserAuth';
import { ErrorBoundary } from '../../shared/ui/ErrorBoundary';
import { onProfilerRender } from '../../lib/profiler';

const AuthPageLayout = lazy(() => import('../../shared/ui/AuthPageLayout').then(({ AuthPageLayout }) => ({ default: AuthPageLayout })));
const AdminLogin = lazy(() =>
  import('../../surfaces/admin-portal/routes/AdminLogin').then((module) => ({
    default: module.AdminLogin,
  }))
);
const UserLogin = lazy(() =>
  import('../../surfaces/user-auth').then((module) => ({
    default: module.UserLogin,
  }))
);
const VerifyMagicLink = lazy(() =>
  import('../../surfaces/user-auth').then((module) => ({
    default: module.VerifyMagicLink,
  }))
);
const HostedConsent = lazy(() => import('../../surfaces/user-auth/routes/HostedConsent'));
const DeviceConsent = lazy(() => import('../../surfaces/user-auth/routes/DeviceConsent'));
const AccountSecurity = lazy(() => import('../../surfaces/account-security/AccountSecurity'));
const AccountHub = lazy(() => import('../../surfaces/account-hub/AccountHub'));
const AccountCredits = lazy(() => import('../../surfaces/account-hub/AccountCredits'));

function AppRoute({ name, children }: { name: string; children: ReactNode }) {
  return (
    <ErrorBoundary level="route" name={name}>
      <React.Profiler id={name} onRender={onProfilerRender}>
        {children}
      </React.Profiler>
    </ErrorBoundary>
  );
}

// Keep the destination (including a pending approval fragment) in place
// while the authority is unreachable. No private route mounts until retry.
function CustomerSession() {
  const { sessionError, refreshSession } = useUserAuth();
  if (!sessionError) return <Outlet />;
  return (
    <AuthPageLayout title="We couldn’t check your session">
      <div className="auth-step">
        <p role="alert">Check your connection and try again. You don’t need to request another code.</p>
        <button type="button" className="button button-primary auth-submit" onClick={() => void refreshSession()}>
          Retry session check
        </button>
      </div>
    </AuthPageLayout>
  );
}

export const userAuthRoutes = (
  <>
    <Route path="/admin/login" element={<AppRoute name="AdminLogin"><AdminLogin /></AppRoute>} />
    <Route path="/auth/login" element={<AppRoute name="UserLogin"><UserLogin /></AppRoute>} />
    <Route path="/auth/verify" element={<AppRoute name="VerifyMagicLink"><VerifyMagicLink /></AppRoute>} />
    <Route element={<CustomerSession />}>
      <Route path="/auth/hosted" element={<AppRoute name="HostedConsent"><HostedConsent /></AppRoute>} />
      <Route path="/auth/device" element={<AppRoute name="DeviceConsent"><DeviceConsent /></AppRoute>} />
      <Route path="/account" element={<AppRoute name="AccountHub"><AccountHub /></AppRoute>} />
      <Route path="/account/credits" element={<AppRoute name="AccountCredits"><AccountCredits /></AppRoute>} />
      <Route path="/account/security" element={<AppRoute name="AccountSecurity"><AccountSecurity /></AppRoute>} />
    </Route>
  </>
);
