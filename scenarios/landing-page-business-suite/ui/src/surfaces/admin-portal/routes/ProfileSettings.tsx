import { AlertTriangle, CheckCircle2, KeyRound, Mail, ShieldCheck } from 'lucide-react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormSection } from '../components/FormSection';
import { FormField } from '../components/FormField';
import { inputClassName } from '../components/formFieldClasses';
import { Button } from '../../../shared/ui/button';
import { LAYOUT } from '../config/layout.constants';
import { useProfileForm } from '../hooks/useProfileForm';
import { useEffect, useState } from 'react';
import { getAdminSecurityEvents, type AdminSecurityEvent } from '../../../shared/api';
import { TwoFactorSettings } from '../components/TwoFactorSettings';

export function ProfileSettings() {
  const [securityEvents, setSecurityEvents] = useState<AdminSecurityEvent[]>([]);
  useEffect(() => { void getAdminSecurityEvents().then((response) => { setSecurityEvents(response.events ?? []); }).catch(() => { setSecurityEvents([]); }); }, []);
  const {
    profile,
    loading,
    loadError,
    emailForm,
    emailStatus,
    updateEmailForm,
    handleEmailSubmit,
    passwordForm,
    passwordStatus,
    updatePasswordForm,
    handlePasswordSubmit,
    defaultCredentialRisk,
    MIN_PASSWORD_LENGTH,
  } = useProfileForm();

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="Harden the default admin identity"
          description="Update the seeded admin email and password so deployments do not rely on defaults. Changes apply immediately to the current session."
          icon={Mail}
          iconBgClass="bg-app-info/10"
          iconColorClass="text-app-info"
          testId="profile-header"
          actions={
            profile?.email ? (
              <div className="rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-4 py-3 text-sm text-app-muted-foreground" data-testid="profile-current-email">
                <div className="flex items-center gap-2">
                  <Mail className="h-4 w-4 text-app-primary" />
                  <span className="font-medium">{profile.email}</span>
                </div>
                <p className="mt-1 text-xs text-app-muted-foreground">Current admin username</p>
              </div>
            ) : undefined
          }
        />

        {defaultCredentialRisk && (
          <div
            className="flex flex-col gap-2 rounded-xl border border-app-warning/30 bg-app-warning/10 px-4 py-3 text-app-warning"
            data-testid="profile-default-warning"
          >
            <div className="flex items-center gap-2 font-semibold">
              <AlertTriangle className="h-4 w-4" />
              Default credentials detected
            </div>
            <p className="text-sm text-app-warning/90">
              The seeded admin account should be replaced. Update the email and set a strong password (12+ chars, mix of letters and numbers).
            </p>
            <div className="flex flex-wrap gap-2 text-xs">
              {profile?.is_default_email && (
                <span className="rounded-full border border-app-warning/50 px-3 py-1">Email still {profile.email}</span>
              )}
              {profile?.is_default_password && (
                <span className="rounded-full border border-app-warning/50 px-3 py-1">Default password hash still active</span>
              )}
            </div>
          </div>
        )}

        {loading ? (
          <div className="text-app-muted-foreground">Loading profile...</div>
        ) : loadError ? (
          <div className="rounded-lg border border-app-danger/30 bg-app-danger/10 px-4 py-3 text-app-danger">Failed to load profile: {loadError}</div>
        ) : (
          <div className="grid gap-6 lg:grid-cols-2">
            <FormSection
              title="Update email"
              description="Replace the seeded admin email with a new owner address."
              icon={ShieldCheck}
              iconColorClass="text-app-success"
              testId="profile-email-section"
            >
              <form className="space-y-4" onSubmit={(event) => { void handleEmailSubmit(event); }} data-testid="profile-email-form">
                <FormField label="New email">
                  <input
                    type="email"
                    value={emailForm.newEmail}
                    onChange={(event) => { updateEmailForm('newEmail', event.target.value); }}
                    placeholder="you@company.com"
                    className={inputClassName}
                    data-testid="profile-email-new"
                  />
                </FormField>
                <FormField label="Current password">
                  <input
                    type="password"
                    value={emailForm.currentPassword}
                    onChange={(event) => { updateEmailForm('currentPassword', event.target.value); }}
                    placeholder="Confirm with current password"
                    className={inputClassName}
                    data-testid="profile-email-current-password"
                    autoComplete="current-password"
                  />
                </FormField>
                <div className="flex items-center justify-between text-xs text-app-muted-foreground">
                  <span>Session stays active after changing your email.</span>
                  <Button
                    type="submit"
                    size="sm"
                    className="gap-2"
                    disabled={emailStatus.saving}
                    data-testid="profile-email-submit"
                  >
                    {emailStatus.saving ? 'Saving...' : 'Update email'}
                  </Button>
                </div>
                {emailStatus.error && (
                  <div className="rounded-md border border-app-danger/30 bg-app-danger/10 px-3 py-2 text-sm text-app-danger" data-testid="profile-email-error">
                    {emailStatus.error}
                  </div>
                )}
                {emailStatus.message && (
                  <div className="flex items-center gap-2 rounded-md border border-app-success/30 bg-app-success/10 px-3 py-2 text-sm text-app-success" data-testid="profile-email-success">
                    <CheckCircle2 className="h-4 w-4" />
                    {emailStatus.message}
                  </div>
                )}
              </form>
            </FormSection>

            <FormSection
              title="Rotate password"
              description="Require a strong password and retire the seeded default."
              icon={KeyRound}
              iconColorClass="text-app-primary"
              testId="profile-password-section"
            >
              <form className="space-y-4" onSubmit={(event) => { void handlePasswordSubmit(event); }} data-testid="profile-password-form">
                <FormField label="New password">
                  <input
                    type="password"
                    value={passwordForm.newPassword}
                    onChange={(event) => { updatePasswordForm('newPassword', event.target.value); }}
                    placeholder="At least 12 characters, letters + numbers"
                    className={inputClassName}
                    data-testid="profile-password-new"
                    autoComplete="new-password"
                  />
                </FormField>
                <FormField label="Confirm new password">
                  <input
                    type="password"
                    value={passwordForm.confirmPassword}
                    onChange={(event) => { updatePasswordForm('confirmPassword', event.target.value); }}
                    placeholder="Re-enter new password"
                    className={inputClassName}
                    data-testid="profile-password-confirm"
                    autoComplete="new-password"
                  />
                </FormField>
                <FormField label="Current password">
                  <input
                    type="password"
                    value={passwordForm.currentPassword}
                    onChange={(event) => { updatePasswordForm('currentPassword', event.target.value); }}
                    placeholder="Confirm with current password"
                    className={inputClassName}
                    data-testid="profile-password-current"
                    autoComplete="current-password"
                  />
                </FormField>
                <div className="flex items-center justify-between text-xs text-app-muted-foreground">
                  <span>Min {MIN_PASSWORD_LENGTH} chars, include letters and numbers.</span>
                  <Button
                    type="submit"
                    size="sm"
                    className="gap-2"
                    disabled={passwordStatus.saving}
                    data-testid="profile-password-submit"
                  >
                    {passwordStatus.saving ? 'Updating...' : 'Update password'}
                  </Button>
                </div>
                {passwordStatus.error && (
                  <div className="rounded-md border border-app-danger/30 bg-app-danger/10 px-3 py-2 text-sm text-app-danger" data-testid="profile-password-error">
                    {passwordStatus.error}
                  </div>
                )}
                {passwordStatus.message && (
                  <div className="flex items-center gap-2 rounded-md border border-app-success/30 bg-app-success/10 px-3 py-2 text-sm text-app-success" data-testid="profile-password-success">
                    <CheckCircle2 className="h-4 w-4" />
                    {passwordStatus.message}
                  </div>
                )}
              </form>
            </FormSection>
          </div>
        )}
        {!loading && !loadError && <TwoFactorSettings />}
        {!loading && !loadError && <section className="mt-6 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-5" aria-label="Admin security events" data-testid="admin-security-events">
          <h2 className="text-lg font-semibold text-app-foreground">Recent security events</h2>
          <p className="mt-1 text-sm text-app-muted-foreground">Latest administrator sign-in and credential activity.</p>
          {securityEvents.length === 0 ? <p className="mt-4 text-sm text-app-muted-foreground">No security events recorded.</p> : <ul className="mt-4 divide-y divide-app-foreground/10" aria-live="polite">{securityEvents.map((event, index) => <li className="flex flex-wrap justify-between gap-2 py-3 text-sm" key={`${event.created_at}-${event.event}-${index}`}><span className="font-medium text-app-muted-foreground">{event.event}</span><span className="text-app-muted-foreground">{new Date(event.created_at).toLocaleString()}{event.ip_hint ? ` · ${event.ip_hint}` : ''}</span></li>)}</ul>}
        </section>}
      </div>
    </AdminLayout>
  );
}
