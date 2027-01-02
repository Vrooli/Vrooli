/* eslint-disable react-refresh/only-export-components */
import React, { ReactNode, lazy } from 'react';
import { Navigate, Route, useLocation, useParams } from 'react-router-dom';
import { ErrorBoundary } from '../../shared/ui/ErrorBoundary';
import { PublicPresentationState } from '../../surfaces/public-landing/presentation/PublicPresentationState';
import { onProfilerRender } from '../../lib/profiler';

const PublicLanding = lazy(() =>
  import('../../surfaces/public-landing/routes/PublicLanding').then((module) => ({
    default: module.PublicLanding,
  }))
);
const CheckoutPage = lazy(() =>
  import('../../surfaces/public-landing/routes/CheckoutPage').then((module) => ({
    default: module.CheckoutPage,
  }))
);
const ServiceCheckoutPage = lazy(() =>
  import('../../surfaces/public-landing/routes/ServiceCheckoutPage').then((module) => ({
    default: module.ServiceCheckoutPage,
  }))
);
const ServiceOfferPage = lazy(() =>
  import('../../surfaces/public-landing/routes/ServiceOfferPage').then((module) => ({
    default: module.ServiceOfferPage,
  }))
);
const ContactPage = lazy(() => import('../../surfaces/public-landing/site/ContactPage').then(module => ({ default: module.ContactPage })));
const ThankYouPage = lazy(() => import('../../surfaces/public-landing/site/SitePages').then(module => ({ default: module.ThankYouPage })));
const LegalPage = lazy(() => import('../../surfaces/public-landing/site/SitePages').then(module => ({ default: module.LegalPage })));
const AppInformation = lazy(() => import('../../surfaces/public-landing/site/AppInformation').then(module => ({ default: module.AppInformation })));
const DownloadPage = lazy(() => import('../../surfaces/public-landing/night/DownloadPage').then(module => ({ default: module.DownloadPage })));

export function PublicRouteGuard({ children }: { children: ReactNode }) {
  return <>{children}</>;
}

function PublicRoute({ name, children }: { name: string; children: ReactNode }) {
  return (
    <ErrorBoundary level="route" name={name}>
      <React.Profiler id={name} onRender={onProfilerRender}>
        <PublicRouteGuard>{children}</PublicRouteGuard>
      </React.Profiler>
    </ErrorBoundary>
  );
}

/** Every app downloads from one page. Older per-app addresses keep working. */
function AppDownload() {
  const { slug = '' } = useParams(), { search } = useLocation();
  return <Navigate to={{ pathname: '/download', search, hash: slug }} replace />;
}

export const publicRoutes = (
  <>
    <Route path="/" element={<PublicRoute name="PublicLanding"><PublicLanding /></PublicRoute>} />
    <Route path="/apps/:slug" element={<PublicRoute name="AppDetail"><PublicLanding /></PublicRoute>} />
    <Route path="/apps/:slug/download" element={<AppDownload />} />
    {(['privacy', 'terms', 'help', 'leaving'] as const).map(kind => (
      <Route key={kind} path={`/apps/:slug/${kind}`} element={<PublicRoute name="AppInformation"><AppInformation kind={kind} /></PublicRoute>} />
    ))}
    <Route path="/support" element={<Navigate to="/contact" replace />} />
    <Route path="/download" element={<PublicRoute name="Download"><DownloadPage /></PublicRoute>} />
    <Route path="/pricing" element={<Navigate to="/#plans" replace />} />
    <Route path="/checkout" element={<PublicRoute name="Checkout"><CheckoutPage /></PublicRoute>} />
    <Route path="/service-checkout" element={<PublicRoute name="ServiceCheckout"><ServiceCheckoutPage /></PublicRoute>} />
    <Route path="/services/company-market-scan" element={<PublicRoute name="CompanyMarketScan"><ServiceOfferPage /></PublicRoute>} />
    <Route path="/contact" element={<PublicRoute name="Contact"><ContactPage /></PublicRoute>} />
    <Route path="/feedback" element={<Navigate to="/contact" replace />} />
    <Route path="/thank-you" element={<PublicRoute name="ThankYou"><ThankYouPage /></PublicRoute>} />
    <Route path="/privacy" element={<PublicRoute name="PrivacyPolicy"><LegalPage kind="privacy" /></PublicRoute>} />
    <Route path="/terms" element={<PublicRoute name="Terms"><LegalPage kind="terms" /></PublicRoute>} />
    <Route path="*" element={<PublicRoute name="NotFound"><PublicPresentationState state="not-found" /></PublicRoute>} />
  </>
);
