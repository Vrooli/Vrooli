import { useMemo, useState } from 'react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormField } from '../components/FormField';
import { inputClassName } from '../components/formFieldClasses';
import { PasswordInput } from '../components/PasswordInput';
import { AdminCallout } from '../components/AdminCallout';
import { LAYOUT } from '../config/layout.constants';
import { Button } from '../../../shared/ui/button';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { useNotifications } from '../../../shared/ui/useNotifications';
import { formatDateTime } from '../../../shared/lib/dateFormatters';
import type { RemoteProfile } from '../../../shared/api';
import { RemoteProfileOwnerSettingsDialog } from '../components/RemoteProfileOwnerSettingsDialog';
import { useRemoteProfilesForm } from '../hooks/useRemoteProfilesForm';
import { useActionDialogs } from '../../../shared/ui/ActionDialogProvider';
import {
  DEFAULT_REMOTE_PROFILE_FORM,
  DEFAULT_REMOTE_PROFILE_LOGIN,
  getRemoteProfileStatusMeta,
  validateRemoteProfileForm,
  validateRemoteProfileLoginForm,
} from '../services/remoteProfiles.service';
import {
  RefreshCw,
  Plus,
  Server,
  LogIn,
  LogOut,
  Trash2,
  Edit,
  Link2,
  ShieldCheck,
  XCircle,
  CheckCircle2,
  AlertCircle,
} from 'lucide-react';

const STATUS_STYLES: Record<'success' | 'warning' | 'error' | 'info', string> = {
  success: 'border-app-success/30 bg-app-success/10 text-app-success',
  warning: 'border-app-warning/30 bg-app-warning/10 text-app-warning',
  error: 'border-app-danger/30 bg-app-danger/10 text-app-danger',
  info: 'border-app-border/30 bg-app-surface/10 text-app-muted-foreground',
};

const STATUS_ICONS = {
  success: CheckCircle2,
  warning: AlertCircle,
  error: XCircle,
  info: ShieldCheck,
};

export function RemoteProfiles() {
  const { requestConfirmation } = useActionDialogs();
  const { addToast } = useNotifications();
  const {
    profiles,
    incomingSessions,
    sessionLinksByProfileId,
    loading,
    error,
    actions,
    refresh,
    refreshIncomingSessions,
    handleLoadSessionLinks,
    handleRevokeRemoteSessions,
    handleRevokeIncomingSession,
    handleCreate,
    handleUpdate,
    handleDelete,
    handleLogin,
    handleLogout,
    handleTest,
  } = useRemoteProfilesForm();

  const [showProfileModal, setShowProfileModal] = useState(false);
  const [editingProfile, setEditingProfile] = useState<RemoteProfile | null>(null);
  const [profileForm, setProfileForm] = useState(DEFAULT_REMOTE_PROFILE_FORM);
  const [profileError, setProfileError] = useState<string | null>(null);

  const [showLoginModal, setShowLoginModal] = useState(false);
  const [loginProfile, setLoginProfile] = useState<RemoteProfile | null>(null);
  const [loginForm, setLoginForm] = useState(DEFAULT_REMOTE_PROFILE_LOGIN);
  const [loginError, setLoginError] = useState<string | null>(null);
  const [ownerSettingsProfile, setOwnerSettingsProfile] = useState<RemoteProfile | null>(null);

  const openCreateModal = () => {
    setEditingProfile(null);
    setProfileForm(DEFAULT_REMOTE_PROFILE_FORM);
    setProfileError(null);
    setShowProfileModal(true);
  };

  const openEditModal = (profile: RemoteProfile) => {
    setEditingProfile(profile);
    setProfileForm({
      tag: profile.tag,
      label: profile.label ?? '',
      apiBase: profile.api_base,
    });
    setProfileError(null);
    setShowProfileModal(true);
  };

  const openLoginModal = (profile: RemoteProfile) => {
    setLoginProfile(profile);
    setLoginForm(DEFAULT_REMOTE_PROFILE_LOGIN);
    setLoginError(null);
    setShowLoginModal(true);
  };

  const closeProfileModal = () => {
    setShowProfileModal(false);
    setEditingProfile(null);
    setProfileForm(DEFAULT_REMOTE_PROFILE_FORM);
    setProfileError(null);
  };

  const closeLoginModal = () => {
    setShowLoginModal(false);
    setLoginProfile(null);
    setLoginForm(DEFAULT_REMOTE_PROFILE_LOGIN);
    setLoginError(null);
  };

  const handleSaveProfile = async () => {
    const validationError = validateRemoteProfileForm(profileForm);
    if (validationError) {
      setProfileError(validationError);
      return;
    }

    const result = editingProfile
      ? await handleUpdate(editingProfile.id, profileForm)
      : await handleCreate(profileForm);

    if (result.success) {
      addToast({
        type: 'success',
        message: result.message ?? 'Remote profile saved',
      });
      closeProfileModal();
    } else {
      const message = result.message ?? 'Failed to save remote profile';
      setProfileError(message);
      addToast({ type: 'error', message });
    }
  };

  const handleLoginProfile = async () => {
    if (!loginProfile) return;
    const validationError = validateRemoteProfileLoginForm(loginForm);
    if (validationError) {
      setLoginError(validationError);
      return;
    }

    const result = await handleLogin(loginProfile.id, loginForm);
    if (result.success) {
      addToast({
        type: 'success',
        message: result.message ?? 'Remote session established',
      });
      closeLoginModal();
    } else {
      const message = result.message ?? 'Remote login failed';
      setLoginError(message);
      addToast({ type: 'error', message });
    }
  };

  const handleDeleteProfile = async (profile: RemoteProfile) => {
    if (!await requestConfirmation({ title: 'Delete remote profile?', message: `Delete remote profile "${profile.tag}"? This cannot be undone.`, danger: true })) {
      return;
    }
    const result = await handleDelete(profile.id);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Remote profile deleted' : 'Failed to delete profile'),
    });
  };

  const handleTestProfile = async (profile: RemoteProfile) => {
    const result = await handleTest(profile.id);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Remote session verified' : 'Remote test failed'),
    });
  };

  const handleLogoutProfile = async (profile: RemoteProfile) => {
    const result = await handleLogout(profile.id);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Remote session revoked' : 'Remote logout failed'),
    });
  };

  const handleInspectRemoteProfile = async (profile: RemoteProfile) => {
    const result = await handleLoadSessionLinks(profile.id);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Remote state loaded' : 'Failed to inspect remote state'),
    });
  };

  const handleRemoteRevokeProfile = async (profile: RemoteProfile) => {
    if (!await requestConfirmation({ title: 'Revoke remote sessions?', message: `Revoke remote session(s) for "${profile.tag}" and clear local stored session?`, danger: true })) {
      return;
    }
    const result = await handleRevokeRemoteSessions(profile.id);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Remote sessions revoked' : 'Failed to revoke remote sessions'),
    });
  };

  const handleIncomingRevoke = async (sessionID: string) => {
    if (!await requestConfirmation({ title: 'Revoke incoming session?', message: `Revoke incoming remote session "${sessionID}"?`, danger: true })) {
      return;
    }
    const result = await handleRevokeIncomingSession(sessionID);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message ?? (result.success ? 'Incoming remote session revoked' : 'Failed to revoke incoming remote session'),
    });
  };

  const sortedProfiles = useMemo(() => profiles, [profiles]);

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="Remote Profiles"
          description="Connect to deployed Landing Page Business Suite instances for secure admin automation."
          icon={Server}
          iconBgClass="bg-app-info/10"
          iconColorClass="text-app-info"
          testId="remote-profiles-header"
          actions={(
            <>
              <Button
                variant="outline"
                size="sm"
                onClick={() => { void refresh(); }}
                disabled={actions.refreshing}
                className="gap-2"
              >
                <RefreshCw className={`h-4 w-4 ${actions.refreshing ? 'animate-spin' : ''}`} />
                Refresh
              </Button>
              <Button size="sm" onClick={openCreateModal} className="gap-2">
                <Plus className="h-4 w-4" />
                Add Profile
              </Button>
            </>
          )}
        />

        <AdminCallout
          type="info"
          title="Secure remote administration"
          message="Remote profiles store encrypted admin sessions for deployed LPBS instances. Use them to route admin actions through the local API while keeping credentials off the CLI."
        />

        {error && (
          <AdminCallout type="error" message={error} />
        )}

        {loading ? (
          <div className="text-center py-10 text-app-muted-foreground">Loading remote profiles...</div>
        ) : (
          <div className={LAYOUT.sectionSpacing}>
            <Card className={LAYOUT.card.base}>
              <CardHeader className="pb-3">
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <CardTitle className="text-lg">Incoming Remote Sessions</CardTitle>
                    <CardDescription>
                      Sessions created by remote-profile connectors logging into this LPBS instance.
                    </CardDescription>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => { void refreshIncomingSessions(); }}
                    disabled={actions.incomingRefreshing}
                    className="gap-2"
                  >
                    <RefreshCw className={`h-4 w-4 ${actions.incomingRefreshing ? 'animate-spin' : ''}`} />
                    Refresh Incoming
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                {incomingSessions.length === 0 ? (
                  <p className="text-sm text-app-muted-foreground">No incoming remote-profile sessions detected.</p>
                ) : (
                  <div className="space-y-3">
                    {incomingSessions.map((session) => (
                      <div key={session.session_id} className="rounded-lg border border-app-border p-3">
                        <div className="flex items-start justify-between gap-4">
                          <div className="space-y-1 text-sm">
                            <p className="text-app-muted-foreground font-medium">
                              {session.profile_tag ? `#${session.profile_tag}` : session.connector_id}
                            </p>
                            <p className="text-app-muted-foreground">
                              Admin: {session.admin_email} • Origin: {session.origin || 'unknown'}
                            </p>
                            <p className="text-app-muted-foreground font-mono text-xs">Session: {session.session_id}</p>
                            <p className="text-app-muted-foreground text-xs">
                              Last activity: {formatDateTime(session.last_activity, 'short')} • Expires: {formatDateTime(session.expires_at, 'short')}
                            </p>
                          </div>
                          <Button
                            variant="outline"
                            size="sm"
                            onClick={() => { void handleIncomingRevoke(session.session_id); }}
                            disabled={actions.incomingRevokeSessionId === session.session_id}
                            className="gap-1 text-app-danger hover:text-app-danger hover:border-app-danger/50"
                          >
                            <LogOut className="h-4 w-4" />
                            Revoke
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </CardContent>
            </Card>
            {sortedProfiles.length === 0 ? (
              <Card className={`${LAYOUT.card.base} border-dashed`}>
                <CardContent className="pt-6 text-center">
                  <Server className="h-12 w-12 text-app-muted-foreground mx-auto mb-4" />
                  <p className="text-app-muted-foreground mb-4">No remote profiles configured yet</p>
                  <Button onClick={openCreateModal} className="gap-2">
                    <Plus className="h-4 w-4" />
                    Add Your First Profile
                  </Button>
                </CardContent>
              </Card>
            ) : (
              sortedProfiles.map((profile) => {
                const links = sessionLinksByProfileId[profile.id];
                const status = getRemoteProfileStatusMeta(profile);
                const StatusIcon = STATUS_ICONS[status.tone];
                const busy = {
                  login: actions.loginId === profile.id,
                  logout: actions.logoutId === profile.id,
                  test: actions.testingId === profile.id,
                  delete: actions.deletingId === profile.id,
                  update: actions.updatingId === profile.id,
                };
                const canTest = profile.has_session && !busy.login;
                return (
                  <Card key={profile.id} className={LAYOUT.card.base}>
                    <CardHeader className="pb-3">
                      <div className="flex items-start justify-between gap-4">
                        <div className="flex items-center gap-3">
                          <div className="p-2 rounded-lg bg-app-surface">
                            <Server className="h-5 w-5 text-app-info" />
                          </div>
                          <div>
                            <CardTitle className="text-lg">
                              {profile.label?.trim() || profile.tag}
                            </CardTitle>
                            <CardDescription className="flex items-center gap-2">
                              <span className="font-mono text-xs text-app-muted-foreground">#{profile.tag}</span>
                              <span className="text-app-muted-foreground">•</span>
                              <span className="inline-flex items-center gap-1">
                                <Link2 className="h-3 w-3" />
                                {profile.api_base}
                              </span>
                            </CardDescription>
                          </div>
                        </div>
                        <div className={`flex items-center gap-2 rounded-full border px-3 py-1 text-xs ${STATUS_STYLES[status.tone]}`}>
                          <StatusIcon className="h-3 w-3" />
                          <span className="font-semibold">{status.label}</span>
                          <span className="text-app-muted-foreground">{status.description}</span>
                        </div>
                      </div>
                    </CardHeader>
                    <CardContent>
                      <div className="grid gap-4 md:grid-cols-3 text-sm text-app-muted-foreground">
                        <div>
                          <p className="text-xs uppercase tracking-wide text-app-muted-foreground">Session</p>
                          <p className="text-app-muted-foreground">
                            {profile.has_session ? 'Stored session' : 'Not logged in'}
                          </p>
                          <p className="text-xs text-app-muted-foreground font-mono">
                            Connector: {profile.connector_id || 'pending'}
                          </p>
                          <p className="text-xs text-app-muted-foreground font-mono">
                            Remote session ID: {profile.remote_session_id || 'unknown'}
                          </p>
                          <p className="text-xs text-app-muted-foreground">
                            Expires: {formatDateTime(profile.session_expires_at, 'short')}
                          </p>
                        </div>
                        <div>
                          <p className="text-xs uppercase tracking-wide text-app-muted-foreground">Last login</p>
                          <p className="text-app-muted-foreground">{formatDateTime(profile.last_login_at, 'short')}</p>
                        </div>
                        <div>
                          <p className="text-xs uppercase tracking-wide text-app-muted-foreground">Last used</p>
                          <p className="text-app-muted-foreground">{formatDateTime(profile.last_used_at, 'short')}</p>
                        </div>
                      </div>

                      <div className="mt-4 flex flex-wrap items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { openLoginModal(profile); }}
                          disabled={busy.login}
                          className="gap-1"
                        >
                          <LogIn className={`h-4 w-4 ${busy.login ? 'animate-pulse' : ''}`} />
                          {profile.has_session ? 'Re-login' : 'Login'}
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { void handleTestProfile(profile); }}
                          disabled={!canTest || busy.test}
                          className="gap-1"
                        >
                          <RefreshCw className={`h-4 w-4 ${busy.test ? 'animate-spin' : ''}`} />
                          Test
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { void handleLogoutProfile(profile); }}
                          disabled={!profile.has_session || busy.logout}
                          className="gap-1"
                        >
                          <LogOut className={`h-4 w-4 ${busy.logout ? 'animate-pulse' : ''}`} />
                          Logout
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { void handleInspectRemoteProfile(profile); }}
                          disabled={actions.loadingLinksId === profile.id || !profile.has_session}
                          className="gap-1"
                        >
                          <RefreshCw className={`h-4 w-4 ${actions.loadingLinksId === profile.id ? 'animate-spin' : ''}`} />
                          Inspect Remote
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { setOwnerSettingsProfile(profile); }}
                          disabled={!profile.has_session}
                          className="gap-1"
                        >
                          <ShieldCheck className="h-4 w-4" />
                          Owner Settings
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { void handleRemoteRevokeProfile(profile); }}
                          disabled={actions.remoteRevokeId === profile.id || !profile.has_session}
                          className="gap-1 text-app-danger hover:text-app-danger hover:border-app-danger/50"
                        >
                          <LogOut className={`h-4 w-4 ${actions.remoteRevokeId === profile.id ? 'animate-pulse' : ''}`} />
                          Revoke Remote
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { openEditModal(profile); }}
                          disabled={busy.update}
                          className="gap-1"
                        >
                          <Edit className="h-4 w-4" />
                          Edit
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => { void handleDeleteProfile(profile); }}
                          disabled={busy.delete}
                          className="gap-1 text-app-danger hover:text-app-danger hover:border-app-danger/50"
                        >
                          <Trash2 className="h-4 w-4" />
                          Delete
                        </Button>
                      </div>
                      {links && (
                        <div className="mt-4 rounded-lg border border-app-border/60 bg-app-surface/60 p-3">
                          <p className="text-xs uppercase tracking-wide text-app-muted-foreground mb-2">Remote Side Visibility</p>
                          <p className="text-sm text-app-muted-foreground">
                            Linked sessions on remote instance: <span className="font-semibold">{links.remote_sessions?.length ?? 0}</span>
                          </p>
                          {(links.remote_sessions?.length ?? 0) > 0 && (
                            <div className="mt-2 space-y-1">
                              {links.remote_sessions?.map((session) => (
                                <p key={session.session_id} className="text-xs text-app-muted-foreground font-mono">
                                  {session.session_id} • {session.origin || 'unknown'} • {formatDateTime(session.last_activity, 'short')}
                                </p>
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </CardContent>
                  </Card>
                );
              })
            )}
          </div>
        )}
      </div>

      {showProfileModal && (
        <ResponsiveDialog
          open
          onClose={closeProfileModal}
          title={editingProfile ? 'Edit Remote Profile' : 'Add Remote Profile'}
          subheader={<>Provide the remote API base including <code>/api/v1</code>.</>}
          closeLabel="Close remote profile form"
          size="lg"
          contentClassName={LAYOUT.contentSpacing}
        >
            <div className={LAYOUT.contentSpacing}>
              <FormField label="Tag" htmlFor="remote-profile-tag" helpText="Lowercase letters, numbers, '-' or '_' (used in CLI commands).">
                <input
                  id="remote-profile-tag"
                  type="text"
                  value={profileForm.tag}
                  onChange={(e) => { setProfileForm((prev) => ({ ...prev, tag: e.target.value })); }}
                  className={inputClassName}
                />
              </FormField>
              <FormField label="Label" htmlFor="remote-profile-label" helpText="Human-friendly display name. Optional.">
                <input
                  id="remote-profile-label"
                  type="text"
                  value={profileForm.label}
                  onChange={(e) => { setProfileForm((prev) => ({ ...prev, label: e.target.value })); }}
                  className={inputClassName}
                />
              </FormField>
              <FormField label="API Base" htmlFor="remote-profile-api-base" helpText="Full remote base URL ending with /api/v1. Changing this clears the stored session.">
                <input
                  id="remote-profile-api-base"
                  type="url"
                  value={profileForm.apiBase}
                  onChange={(e) => { setProfileForm((prev) => ({ ...prev, apiBase: e.target.value })); }}
                  className={inputClassName}
                />
              </FormField>
            </div>

            {profileError && (
              <div className="mt-4 rounded-lg border border-app-danger/20 bg-app-danger/10 px-3 py-2 text-sm text-app-danger">
                {profileError}
              </div>
            )}

            <div className="mt-6 flex justify-end gap-2">
              <Button variant="ghost" onClick={closeProfileModal}>
                Cancel
              </Button>
              <Button
                onClick={() => { void handleSaveProfile(); }}
                disabled={actions.creating || (editingProfile !== null && actions.updatingId === editingProfile.id)}
                className="gap-2"
              >
                <CheckCircle2 className="h-4 w-4" />
                {editingProfile ? 'Save Changes' : 'Create Profile'}
              </Button>
            </div>
        </ResponsiveDialog>
      )}

      {showLoginModal && loginProfile && (
        <ResponsiveDialog
          open
          onClose={closeLoginModal}
          title="Authenticate Remote Admin"
          subheader={<>Login to <span>{loginProfile.api_base}</span></>}
          closeLabel="Close remote administrator login"
          size="lg"
          contentClassName={LAYOUT.contentSpacing}
        >
            <div className={LAYOUT.contentSpacing}>
              <FormField label="Admin Email" htmlFor="remote-profile-admin-email">
                <input
                  id="remote-profile-admin-email"
                  type="email"
                  value={loginForm.email}
                  onChange={(e) => { setLoginForm((prev) => ({ ...prev, email: e.target.value })); }}
                  className={inputClassName}
                />
              </FormField>
              <FormField label="Admin Password" htmlFor="remote-profile-admin-password">
                <PasswordInput
                  id="remote-profile-admin-password"
                  value={loginForm.password}
                  onChange={(e) => { setLoginForm((prev) => ({ ...prev, password: e.target.value })); }}
                  placeholder="Enter remote admin password"
                  autoComplete="current-password"
                />
              </FormField>
            </div>

            {loginError && (
              <div className="mt-4 rounded-lg border border-app-danger/20 bg-app-danger/10 px-3 py-2 text-sm text-app-danger">
                {loginError}
              </div>
            )}

            <div className="mt-6 flex justify-end gap-2">
              <Button variant="ghost" onClick={closeLoginModal}>
                Cancel
              </Button>
              <Button
                onClick={() => { void handleLoginProfile(); }}
                disabled={actions.loginId === loginProfile.id}
                className="gap-2"
              >
                <LogIn className="h-4 w-4" />
                Authenticate
              </Button>
            </div>
        </ResponsiveDialog>
      )}

      <RemoteProfileOwnerSettingsDialog
        profile={ownerSettingsProfile}
        open={ownerSettingsProfile !== null}
        onOpenChange={(open) => { if (!open) setOwnerSettingsProfile(null); }}
      />
    </AdminLayout>
  );
}
