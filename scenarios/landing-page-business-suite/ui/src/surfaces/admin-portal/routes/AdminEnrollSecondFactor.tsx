import { TwoFactorSettings } from '../components/TwoFactorSettings';
import { AuthPageLayout } from '../../../shared/ui/AuthPageLayout';

export function AdminEnrollSecondFactor() {
  return (
    <AuthPageLayout pageTitle="Secure your administrator account" stepKey="admin-mfa-enrollment" wide>
      <div className="auth-step auth-mfa-page">
        <header className="auth-head"><h1 id="admin-enroll-title">Secure your administrator account</h1><p>Set up two-factor authentication now, or confirm that you want to continue for this session and we’ll remind you next time.</p></header>
        <TwoFactorSettings enrollmentOnly onDeferred={() => { window.location.assign('/admin'); }} onEnrollmentComplete={() => { window.location.assign('/admin'); }} />
      </div>
    </AuthPageLayout>
  );
}
