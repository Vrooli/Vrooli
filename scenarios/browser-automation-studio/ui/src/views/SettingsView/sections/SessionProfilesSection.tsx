import { useCallback, useMemo, useState } from 'react';
import { useSessionProfiles } from '@/domains/recording';
import type { BrowserProfile, RecordingSessionProfile } from '@/domains/recording';
import { SessionManager } from './sessions';
import { useConfirmDialog } from '@hooks/useConfirmDialog';
import { ConfirmDialog } from '@shared/ui/ConfirmDialog';

const formatLastUsed = (value: string | undefined) => {
  if (!value) return 'Unknown';
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return 'Unknown';
  }
  return parsed.toLocaleString();
};

export function SessionProfilesTab() {
  const { profiles, loading, error, create, rename, remove, refresh, updateBrowserProfile } = useSessionProfiles();
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [nameDraft, setNameDraft] = useState('');
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [managingProfile, setManagingProfile] = useState<RecordingSessionProfile | null>(null);
  const { dialogState, requestConfirmation, close } = useConfirmDialog();

  const handleSaveBrowserProfile = useCallback(
    async (browserProfile: BrowserProfile) => {
      if (!managingProfile) return;
      await updateBrowserProfile(managingProfile.id, browserProfile);
    },
    [managingProfile, updateBrowserProfile]
  );

  const sortedProfiles = useMemo(
    () =>
      [...profiles].sort((a, b) => new Date(b.last_used_at).getTime() - new Date(a.last_used_at).getTime()),
    [profiles]
  );

  const handleStartRename = useCallback((profile: RecordingSessionProfile) => {
    setRenamingId(profile.id);
    setNameDraft(profile.name);
  }, []);

  const handleRenameSave = useCallback(async () => {
    if (!renamingId || !nameDraft.trim()) return;
    await rename(renamingId, nameDraft.trim());
    setRenamingId(null);
    setNameDraft('');
  }, [nameDraft, rename, renamingId]);

  const handleDelete = useCallback(
    async (id: string) => {
      const confirmed = await requestConfirmation({ title: 'Delete saved session?', message: 'This will remove saved login state.', confirmLabel: 'Delete', danger: true });
      if (!confirmed) return;
      setDeletingId(id);
      await remove(id);
      setDeletingId(null);
    },
    [requestConfirmation, remove]
  );

  return (
    <div className="space-y-4">
      <ConfirmDialog state={dialogState} onClose={close} />
      <div className="flex items-center justify-between">
        <div>
          <h3 className="text-lg font-semibold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)]">Playwright sessions</h3>
          <p className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">
            Reuse saved sessions to stay signed in while recording and replaying workflows.
          </p>
        </div>
        <div className="flex gap-2">
          <button
            className="px-3 py-1.5 text-sm font-medium text-[color:var(--color-contrast-light)] bg-app-primary rounded-md hover:bg-[color:var(--color-primary-blue-700)] disabled:opacity-60"
            onClick={() => void create()}
            disabled={loading}
          >
            New session
          </button>
          <button
            className="px-3 py-1.5 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)] bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] rounded-md hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
            onClick={() => void refresh()}
            disabled={loading}
          >
            Refresh
          </button>
        </div>
      </div>

      {error && (
        <div className="rounded-md border border-[color:var(--color-danger-red-200)] bg-[color:var(--color-danger-red-50)] px-3 py-2 text-sm text-[color:var(--color-danger-red-700)] dark:border-[color:var(--color-danger-red-800)] dark:bg-[color:var(--color-danger-red-900)]/40 dark:text-[color:var(--color-danger-red-200)]">
          {error}
        </div>
      )}

      <div className="rounded-lg border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)]">
        <div className="flex items-center justify-between px-4 py-2 border-b border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
          <span className="text-sm text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)]">
            {loading ? 'Loading sessions…' : `${profiles.length} saved session${profiles.length === 1 ? '' : 's'}`}
          </span>
        </div>

        {sortedProfiles.length === 0 && !loading ? (
          <div className="px-4 py-6 text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-300)]">
            No saved sessions yet. Start recording to create one automatically.
          </div>
        ) : (
          <ul className="divide-y divide-[color:var(--color-neutral-gray-200)] dark:divide-[color:var(--color-neutral-gray-800)]">
            {sortedProfiles.map((profile) => (
              <li key={profile.id} className="px-4 py-3 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  {renamingId === profile.id ? (
                    <div className="flex items-center gap-2">
                      <input
                        className="w-48 rounded-md border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-700)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] px-2 py-1 text-sm text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)]"
                        value={nameDraft}
                        onChange={(e) => setNameDraft(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            void handleRenameSave();
                          }
                        }}
                      />
                      <button
                        className="px-2 py-1 text-xs font-medium text-[color:var(--color-contrast-light)] bg-[color:var(--color-success-green-600)] rounded-md hover:bg-[color:var(--color-success-green-700)] disabled:opacity-60"
                        onClick={() => void handleRenameSave()}
                        disabled={!nameDraft.trim()}
                      >
                        Save
                      </button>
                      <button
                        className="px-2 py-1 text-xs font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)] bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] rounded-md hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
                        onClick={() => {
                          setRenamingId(null);
                          setNameDraft('');
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  ) : (
                    <>
                      <div className="flex items-center gap-2">
                        <p className="text-sm font-semibold text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] truncate">{profile.name}</p>
                        {profile.has_storage_state && (
                          <span className="text-[10px] px-2 py-0.5 rounded-full bg-[color:var(--color-success-green-100)] text-[color:var(--color-success-green-700)] dark:bg-[color:var(--color-success-green-900)]/40 dark:text-[color:var(--color-success-green-200)]">
                            Auth saved
                          </span>
                        )}
                      </div>
                      <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
                        Last used {formatLastUsed(profile.last_used_at)}
                      </p>
                    </>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  {renamingId !== profile.id && (
                    <>
                      <button
                        className="px-2 py-1 text-xs font-medium text-[color:var(--color-primary-blue-700)] dark:text-[color:var(--color-primary-blue-200)] bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/40 rounded-md hover:bg-[color:var(--color-primary-blue-100)] dark:hover:bg-[color:var(--color-primary-blue-900)]/60"
                        onClick={() => setManagingProfile(profile)}
                      >
                        Manage
                      </button>
                      <button
                        className="px-2 py-1 text-xs font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)] bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] rounded-md hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
                        onClick={() => handleStartRename(profile)}
                      >
                        Rename
                      </button>
                    </>
                  )}
                  <button
                    className="px-2 py-1 text-xs font-medium text-[color:var(--color-danger-red-700)] dark:text-[color:var(--color-danger-red-200)] bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-900)]/40 rounded-md hover:bg-[color:var(--color-danger-red-100)] dark:hover:bg-[color:var(--color-danger-red-900)]/60 disabled:opacity-60"
                    onClick={() => void handleDelete(profile.id)}
                    disabled={deletingId === profile.id}
                  >
                    {deletingId === profile.id ? 'Deleting…' : 'Delete'}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>

      {managingProfile && (
        <SessionManager
          profileId={managingProfile.id}
          profileName={managingProfile.name}
          initialProfile={managingProfile.browser_profile}
          hasStorageState={managingProfile.has_storage_state}
          onSave={handleSaveBrowserProfile}
          onClose={() => setManagingProfile(null)}
        />
      )}
    </div>
  );
}
