import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { useSearchParams } from "react-router-dom";
import {
  AlertCircle,
  Bot,
  Plus,
  RefreshCw,
  Settings2,
} from "lucide-react";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1";
import {
  DialogRoot as Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@vrooli/react-component-library/Dialog/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Label } from "../components/ui/label";
import { RoleSelector } from "../components/RoleSelector";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { durationMs, type Duration } from "@bufbuild/protobuf/wkt";
import { profileSandboxModeFormValue } from "../lib/utils";
import type { RolePolicyCatalog } from "@vrooli/proto-types/agent-manager/v1/api/service_pb";
import type { AgentProfile, ProfileFormData } from "../types";
import { NetworkAccess } from "../types";
import { ProfileDetail } from "../components/ProfileDetail";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { formatStandardDateTime } from "../lib/dateTime";

import { MasterDetailLayout, ListPanel, DetailPanel } from "../components/patterns/MasterDetail";
import { useConfirmAction } from "../components/feedback/useConfirmAction";
import { SearchToolbar, type FilterConfig, type SortOption } from "../components/patterns/SearchToolbar";
import { BoundedList, ListItem, ListItemTitle, ListItemSubtitle } from "../components/patterns/ListItem";

interface ProfilesPageProps {
  profiles: AgentProfile[];
  loading: boolean;
  error: string | null;
  onCreateProfile: (profile: ProfileFormData) => Promise<AgentProfile>;
  onUpdateProfile: (id: string, profile: ProfileFormData) => Promise<AgentProfile>;
  onDeleteProfile: (id: string) => Promise<void>;
  onRefresh: () => void;
  rolePolicyCatalog?: RolePolicyCatalog;
}

const SORT_OPTIONS: SortOption[] = [
  { value: "newest", label: "Newest First" },
  { value: "oldest", label: "Oldest First" },
  { value: "name", label: "Name A-Z" },
];

const durationToMinutes = (duration: Duration | undefined): number => {
  if (!duration) return 30;
  const ms = durationMs(duration);
  return Math.max(1, Math.round(ms / 60_000));
};

function browserCapabilityFromProfile(profile: AgentProfile): NonNullable<ProfileFormData["features"]>["browserCapability"] | undefined {
  const raw = profile.features?.browserCapabilityJson?.trim();
  if (!raw) return undefined;
  try {
    const value = JSON.parse(raw) as NonNullable<ProfileFormData["features"]>["browserCapability"];
    if (!value?.enabled) return undefined;
    if (!value.permissions) return undefined;
    if (value.permissions.profileId?.trim()) return value;
    return {
      ...value,
      permissions: { ...value.permissions, profileId: newBrowserPermissionReference() },
    };
  } catch {
    return undefined;
  }
}

function newBrowserPermissionReference(): string {
  return `am-browser-${crypto.randomUUID()}`;
}

function browserModeDescription(mode: NonNullable<NonNullable<ProfileFormData["features"]>["browserCapability"]>["mode"]): string {
  switch (mode) {
    case "managed": return "Managed fresh session (implemented; live BAS qualification required)";
    case "installed-binary": return "Installed isolated browser (implemented; live BAS qualification required)";
    case "user-attached": return "User-attached tab (implemented; user consent and live BAS qualification required)";
    case "remote": return "Remote session (unsupported by BAS)";
  }
}

type ProfileFormState = ProfileFormData;

interface ProfileListRowProps {
  profile: AgentProfile;
  selected: boolean;
  onSelect: (profileId: string) => void;
}

const ProfileListRow = memo(function ProfileListRow({
  profile,
  selected,
  onSelect,
}: ProfileListRowProps) {
  return (
    <ListItem
      selected={selected}
      onClick={() => onSelect(profile.id)}
      icon={<Settings2 className="h-5 w-5 text-primary flex-shrink-0" />}
      actions={<Badge variant="secondary">{profile.roleRef}</Badge>}
    >
      <ListItemTitle>{profile.name}</ListItemTitle>
      <ListItemSubtitle>
        {profile.description || "No description"} | {formatStandardDateTime(profile.createdAt)}
      </ListItemSubtitle>
    </ListItem>
  );
});

export function ProfilesPage({
  profiles,
  loading,
  error,
  onCreateProfile,
  onUpdateProfile,
  onDeleteProfile,
  onRefresh,
  rolePolicyCatalog,
}: ProfilesPageProps) {
  const profileFormRef = useRef<HTMLFormElement>(null);
  const isDesktop = useMediaQuery("(min-width: 1024px)");

  // Selection state
  const [selectedProfileId, setSelectedProfileId] = useState<string | null>(null);
  const [searchParams] = useSearchParams();
  const profileIdParam = searchParams.get("profileId");
  const profileKeyParam = searchParams.get("profileKey");

  // Modal state
  const [showForm, setShowForm] = useState(false);
  const [editingProfile, setEditingProfile] = useState<AgentProfile | null>(null);
  const [formData, setFormData] = useState<ProfileFormState>({
    name: "",
    profileKey: "",
    description: "",
    roleRef: rolePolicyCatalog?.defaultRole || "code.default",
    maxTurns: 100,
    sandboxMode: "protected" as const,
    networkAccess: "localhost" as const,
    timeoutMinutes: 30,
    effort: "",
    features: {},
    extraFlags: {},
  });
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  // Filter/sort/search state
  const [searchQuery, setSearchQuery] = useState("");
  const [roleFilter, setRoleFilter] = useState<string>("all");
  const [sortBy, setSortBy] = useState<string>("newest");

  const selectedProfile = useMemo(
    () => profiles.find((p) => p.id === selectedProfileId) || null,
    [profiles, selectedProfileId]
  );

  // Handle deep-linking via profileId or profileKey query params
  useEffect(() => {
    if (profileIdParam) {
      setSelectedProfileId(profileIdParam);
    } else if (profileKeyParam && profiles.length > 0) {
      // Find profile by key
      const profileByKey = profiles.find((p) => p.profileKey === profileKeyParam);
      if (profileByKey) {
        setSelectedProfileId(profileByKey.id);
      }
    }
  }, [profileIdParam, profileKeyParam, profiles]);

  const resetForm = () => {
    setFormData({
      name: "",
      profileKey: "",
      description: "",
      roleRef: rolePolicyCatalog?.defaultRole || "code.default",
      maxTurns: 100,
      sandboxMode: "protected",
      networkAccess: "localhost" as const,
      timeoutMinutes: 30,
      effort: "",
      features: {},
      extraFlags: {},
    });
    setEditingProfile(null);
    setShowForm(false);
    setFormError(null);
  };

  const handleEdit = (profile: AgentProfile) => {
    setEditingProfile(profile);
    setFormData({
      name: profile.name,
      profileKey: profile.profileKey || "",
      description: profile.description || "",
      roleRef: profile.roleRef,
      maxTurns: profile.maxTurns || 100,
      sandboxMode: profileSandboxModeFormValue(profile),
      networkAccess: profile.networkAccess === NetworkAccess.NONE ? "none"
        : profile.networkAccess === NetworkAccess.FULL ? "full"
        : "localhost",
      allowedTools: profile.allowedTools,
      deniedTools: profile.deniedTools,
      timeoutMinutes: durationToMinutes(profile.timeout),
      effort: profile.effort as ProfileFormData["effort"],
      features: {
        enableBrowser: profile.features?.enableBrowser ?? false,
        browserCapability: browserCapabilityFromProfile(profile),
      },
      extraFlags: Object.fromEntries(
        Object.entries(profile.extraFlags ?? {}).map(([rt, list]) => [rt, list.flags ?? []])
      ),
    });
    setShowForm(true);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setFormError(null);
    try {
      const normalizedProfile: ProfileFormData = {
        ...formData,
        roleRef: formData.roleRef.trim(),
        timeoutMinutes: formData.timeoutMinutes ?? 30,
      };
      if (editingProfile) {
        await onUpdateProfile(editingProfile.id, normalizedProfile);
      } else {
        await onCreateProfile(normalizedProfile);
      }
      resetForm();
    } catch (err) {
      setFormError((err as Error).message);
      console.error("Failed to save profile:", err);
    } finally {
      setSubmitting(false);
    }
  };

  const updateBrowserCapability = (update: (capability: NonNullable<NonNullable<ProfileFormData["features"]>["browserCapability"]>) => NonNullable<NonNullable<ProfileFormData["features"]>["browserCapability"]>) => {
    setFormData((current) => {
      const capability = current.features?.browserCapability;
      if (!capability) return current;
      return { ...current, features: { ...current.features, browserCapability: update(capability) } };
    });
  };

  const profileActions = useConfirmAction("profile-action");
  const handleDelete = (id: string) => profileActions.request({
    title: "Delete profile?",
    description: "Tasks and runs keep their history, but new runs can no longer use this profile.",
    confirmLabel: "Delete profile",
    busyLabel: "Deleting…",
    subject: profiles.find((profile) => profile.id === id)?.name,
    action: async () => {
      await onDeleteProfile(id);
      if (selectedProfileId === id) {
        setSelectedProfileId(null);
      }
    },
  });

  const filteredAndSortedProfiles = useMemo(() => {
    let result = [...profiles];

    if (roleFilter !== "all") {
      result = result.filter((p) => p.roleRef === roleFilter);
    }

    if (searchQuery.trim()) {
      const query = searchQuery.toLowerCase();
      result = result.filter(
        (p) =>
          p.name.toLowerCase().includes(query) ||
          p.description?.toLowerCase().includes(query)
      );
    }

    result.sort((a, b) => {
      if (sortBy === "name") {
        return a.name.localeCompare(b.name);
      }
      const aTime = a.createdAt ? new Date(a.createdAt.toString()).getTime() : 0;
      const bTime = b.createdAt ? new Date(b.createdAt.toString()).getTime() : 0;
      return sortBy === "newest" ? bTime - aTime : aTime - bTime;
    });

    return result;
  }, [profiles, roleFilter, searchQuery, sortBy]);

  useEffect(() => {
    if (!isDesktop) return;
    if (filteredAndSortedProfiles.length === 0) return;

    const hasSelection =
      selectedProfileId !== null &&
      filteredAndSortedProfiles.some((profile) => profile.id === selectedProfileId);

    if (!hasSelection) {
      const first = filteredAndSortedProfiles[0];
      if (first) setSelectedProfileId(first.id);
    }
  }, [filteredAndSortedProfiles, isDesktop, selectedProfileId]);

  const getProfileKey = useCallback((profile: AgentProfile) => profile.id, []);
  const handleSelectProfile = useCallback((profileId: string) => {
    setSelectedProfileId(profileId);
  }, []);
  const renderProfileRow = useCallback(
    (profile: AgentProfile) => (
      <ProfileListRow
        profile={profile}
        selected={selectedProfileId === profile.id}
        onSelect={handleSelectProfile}
      />
    ),
    [handleSelectProfile, selectedProfileId]
  );

  const filters: FilterConfig[] = [
    {
      id: "roleRef",
      label: "Filter by role",
      value: roleFilter,
      options: (rolePolicyCatalog?.roles ?? []).map((role) => ({ value: role.roleRef, label: role.description || role.roleRef })),
      onChange: setRoleFilter,
      allLabel: "All Roles",
    },
  ];

  const listPanel = (
    <ListPanel
      title="Agent Profiles"
      count={filteredAndSortedProfiles.length}
      loading={loading}
      error={error}
      onRetry={onRefresh}
      headerActions={
        <div className="flex gap-2">
          <Button variant="secondary" size="sm" onClick={onRefresh}>
            <RefreshCw className="h-4 w-4" />
          </Button>
          <Button size="sm" onClick={() => setShowForm(true)} className="gap-1">
            <Plus className="h-4 w-4" />
            <span className="hidden sm:inline">New</span>
          </Button>
        </div>
      }
      toolbar={
        <SearchToolbar
          searchValue={searchQuery}
          onSearchChange={setSearchQuery}
          searchPlaceholder="Search profiles..."
          filters={filters}
          sortOptions={SORT_OPTIONS}
          currentSort={sortBy}
          onSortChange={setSortBy}
        />
      }
      empty={
        <EmptyState
          density="compact"
          icon={<Bot aria-hidden="true" />}
          title={profiles.length === 0 ? "No Agent Profiles" : "No Matching Profiles"}
          description={profiles.length === 0 ? "Create your first profile to get started" : "Try adjusting your filters"}
          actionLabel={profiles.length === 0 ? "Create Profile" : undefined}
          onAction={() => setShowForm(true)}
        />
      }
    >
      <BoundedList
        items={filteredAndSortedProfiles}
        getKey={getProfileKey}
        renderItem={renderProfileRow}
      />
    </ListPanel>
  );

  const detailPanel = (
    <DetailPanel
      title="Profile Details"
      hasSelection={!!selectedProfile}
      empty={
        <div className="flex flex-col items-center justify-center py-12 text-muted-foreground">
          <Settings2 className="h-12 w-12 mb-3 opacity-50" />
          <p className="text-sm">Select a profile to view details</p>
        </div>
      }
    >
      {selectedProfile && (
        <ProfileDetail
          profile={selectedProfile}
          onEdit={handleEdit}
          onDelete={handleDelete}
        />
      )}
    </DetailPanel>
  );


  return (
    <>
      <MasterDetailLayout
        storageKey="profiles"
        listPanel={listPanel}
        detailPanel={detailPanel}
        selectedId={selectedProfileId}
        onDeselect={() => setSelectedProfileId(null)}
        detailTitle={selectedProfile?.name ?? "Profile Details"}
      />

      {/* Create/Edit Profile Modal */}
      <Dialog open={showForm} onOpenChange={(open) => !open && resetForm()} fullScreenMobile>
        <DialogContent fullScreenMobile>
          <DialogHeader onClose={resetForm}>
            <DialogTitle>
              {editingProfile ? "Edit Profile" : "Create New Profile"}
            </DialogTitle>
            <DialogDescription>
              {editingProfile
                ? "Update the agent profile configuration"
                : "Define how the agent should execute tasks"}
            </DialogDescription>
          </DialogHeader>
          <form ref={profileFormRef} onSubmit={handleSubmit} className="flex flex-col flex-1 min-h-0 overflow-hidden">
            <DialogBody className="space-y-4">
              {formError && (
                <Card className="border-destructive/50 bg-destructive/10">
                  <CardContent className="flex items-center gap-3 py-3">
                    <AlertCircle className="h-4 w-4 text-destructive" />
                    <p className="text-sm text-destructive">{formError}</p>
                  </CardContent>
                </Card>
              )}
              <div className="space-y-2">
                  <Label htmlFor="name">Name *</Label>
                  <Input
                    id="name"
                    value={formData.name}
                    onChange={(e) =>
                      setFormData({ ...formData, name: e.target.value })
                    }
                    placeholder="e.g., Claude Code Default"
                    required
                  />
              </div>

              <div className="space-y-2">
                <Label htmlFor="profileKey">Profile Key</Label>
                <Input
                  id="profileKey"
                  value={formData.profileKey ?? ""}
                  onChange={(e) =>
                    setFormData({ ...formData, profileKey: e.target.value })
                  }
                  placeholder="auto-generated from name if left blank"
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="description">Description</Label>
                <Textarea
                  id="description"
                  value={formData.description}
                  onChange={(e) =>
                    setFormData({ ...formData, description: e.target.value })
                  }
                  placeholder="Describe what this profile is for..."
                  rows={2}
                />
              </div>

              <RoleSelector
                catalog={rolePolicyCatalog}
                value={formData.roleRef}
                onChange={(roleRef) => setFormData({ ...formData, roleRef })}
                label="Execution Role"
              />

              <div className="grid gap-4 md:grid-cols-2">
                <div className="space-y-2">
                  <Label htmlFor="maxTurns">Max Turns</Label>
                  <Input
                    id="maxTurns"
                    type="number"
                    value={formData.maxTurns}
                    onChange={(e) =>
                      setFormData({ ...formData, maxTurns: parseInt(e.target.value) || 100 })
                    }
                    min={1}
                    max={1000}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="timeout">Timeout (minutes)</Label>
                  <Input
                    id="timeout"
                    type="number"
                    value={formData.timeoutMinutes ?? 30}
                    onChange={(e) =>
                      setFormData({
                        ...formData,
                        timeoutMinutes: parseInt(e.target.value) || 30,
                      })
                    }
                    min={1}
                    max={1440}
                  />
                </div>
              </div>

              <div className="space-y-2">
                <Label htmlFor="effort">Reasoning Effort</Label>
                <select
                  id="effort"
                  value={formData.effort ?? ""}
                  onChange={(e) =>
                    setFormData({ ...formData, effort: e.target.value as ProfileFormData["effort"] })
                  }
                  className="h-9 w-full rounded-md border border-input bg-background px-2 text-sm"
                >
                  <option value="">Runner default</option>
                  <option value="low">Low</option>
                  <option value="medium">Medium</option>
                  <option value="high">High</option>
                  <option value="xhigh">Extra high</option>
                  <option value="max">Max</option>
                </select>
              </div>

              <div className="flex gap-6">
                <label className="flex items-center gap-2">
                  <span className="text-sm">Sandbox Mode</span>
                  <select
                    value={formData.sandboxMode ?? "protected"}
                    onChange={(e) =>
                      setFormData({
                        ...formData,
                        sandboxMode: e.target.value as "off" | "tracking" | "protected",
                      })
                    }
                    className="h-9 rounded-md border border-input bg-background px-2 text-sm"
                  >
                    <option value="off">Off</option>
                    <option value="tracking">Tracking</option>
                    <option value="protected">Protected</option>
                  </select>
                </label>
                {/* The "Require Approval" toggle was removed in
                    agent-sandbox-audit-foundation Phase 3b — operator-gated
                    apply lives on SandboxConfig.manualReview now. The
                    "Require Sandbox" boolean was removed in agent-manager
                    Phase 1: SandboxConfig.mode is the single source of
                    truth (see DeriveRunMode in domain/decisions.go). */}
                <label className="flex items-center gap-2">
                  <span className="text-sm">Network Access</span>
                  <select
                    value={formData.networkAccess ?? "localhost"}
                    onChange={(e) =>
                      setFormData({ ...formData, networkAccess: e.target.value as "none" | "localhost" | "full" })
                    }
                    className="h-8 rounded border border-input bg-background px-2 text-sm"
                  >
                    <option value="none">None</option>
                    <option value="localhost">Localhost</option>
                    <option value="full">Full</option>
                  </select>
                </label>
              </div>

              <section className="space-y-3 rounded-md border border-border p-3">
                <div>
                  <h3 className="text-sm font-medium">BAS browser session access</h3>
                  <p className="mt-1 text-xs text-muted-foreground">
                    Agent Manager grants access per run. BAS applies its saved permission profile and enforces
                    these limits. This form configures the managed fresh-session path; BAS must report live
                    qualification before a run can open it. The selected role must expose an eligible browser
                    session candidate. The legacy runner browser flag does not grant a BAS session.
                  </p>
                </div>
                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    aria-label="Enable BAS browser session access"
                    type="checkbox"
                    checked={Boolean(formData.features?.browserCapability)}
                    onChange={(event) => setFormData({
                      ...formData,
                      features: {
                        ...formData.features,
                        browserCapability: event.target.checked ? {
                          enabled: true,
                          mode: "managed",
                          permissions: { profileId: newBrowserPermissionReference(), level: "observe", allowedOrigins: [], view: true, control: false },
                          budget: { sessionMinutes: 30, actions: 100, bytes: 4_194_304 },
                        } : undefined,
                      },
                    })}
                    className="h-4 w-4 rounded border-input"
                  />
                  <span className="text-sm">Request browser access for runs using this profile</span>
                </label>
                {formData.features?.browserCapability && (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="space-y-1">
                      <span className="text-xs font-medium">Agent Manager permission reference</span>
                      <code className="block break-all rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
                        {formData.features.browserCapability.permissions.profileId}
                      </code>
                      <span className="block text-xs text-muted-foreground">Generated here and bound to the run grant. No BAS profile ID needs to be copied.</span>
                    </div>
                    <div className="space-y-1">
                      <span className="text-xs font-medium">Browser mode</span>
                      <p className="rounded-md border border-border bg-muted/30 px-3 py-2 text-sm">{browserModeDescription(formData.features.browserCapability.mode)}</p>
                    </div>
                    <label className="space-y-1">
                      <span className="text-xs font-medium">Permission level</span>
                      <select
                        aria-label="Browser permission level"
                        value={formData.features.browserCapability.permissions.level}
                        onChange={(event) => updateBrowserCapability((capability) => ({
                          ...capability,
                          permissions: { ...capability.permissions, level: event.target.value as "observe" | "act" },
                        }))}
                        className="h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                      >
                        <option value="observe">Observe only</option>
                        <option value="act">Observe and act</option>
                      </select>
                    </label>
                    <label className="space-y-1">
                      <span className="text-xs font-medium">Allowed origins (one per line)</span>
                      <span className="block text-xs text-muted-foreground">Use exact origins by default. As an opt-in, <code>https://*</code> allows any HTTPS host (or <code>http://*</code> for any HTTP host); the run’s budgets still apply.</span>
                      <textarea
                        aria-label="Allowed browser origins"
                        required
                        value={formData.features.browserCapability.permissions.allowedOrigins.join("\n")}
                        onChange={(event) => updateBrowserCapability((capability) => ({
                          ...capability,
                          permissions: {
                            ...capability.permissions,
                            allowedOrigins: event.target.value.split(/\r?\n/).map((origin) => origin.trim()).filter(Boolean),
                          },
                        }))}
                        placeholder="https://example.com"
                        className="min-h-20 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                      />
                    </label>
                    <div className="grid grid-cols-3 gap-2 sm:col-span-2">
                      <label className="space-y-1">
                        <span className="text-xs font-medium">Session minutes</span>
                        <Input aria-label="Browser session minutes" type="number" min={1} max={1440} value={formData.features.browserCapability.budget.sessionMinutes} onChange={(event) => updateBrowserCapability((capability) => ({ ...capability, budget: { ...capability.budget, sessionMinutes: Number(event.target.value) } }))} />
                      </label>
                      <label className="space-y-1">
                        <span className="text-xs font-medium">Action limit</span>
                        <Input aria-label="Browser action limit" type="number" min={1} max={100_000} value={formData.features.browserCapability.budget.actions} onChange={(event) => updateBrowserCapability((capability) => ({ ...capability, budget: { ...capability.budget, actions: Number(event.target.value) } }))} />
                      </label>
                      <label className="space-y-1">
                        <span className="text-xs font-medium">Data limit (MiB)</span>
                        <Input aria-label="Browser data limit MiB" type="number" min={1 / 1_048_576} max={1024} step="any" value={formData.features.browserCapability.budget.bytes / 1_048_576} onChange={(event) => updateBrowserCapability((capability) => ({ ...capability, budget: { ...capability.budget, bytes: Math.round(Number(event.target.value) * 1_048_576) } }))} />
                        <span className="block text-xs text-muted-foreground">Stored as bytes; maximum 1,024 MiB (1 GiB).</span>
                      </label>
                    </div>
                    <label className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={formData.features.browserCapability.permissions.view}
                        onChange={(event) => updateBrowserCapability((capability) => ({
                          ...capability,
                          permissions: {
                            ...capability.permissions,
                            view: event.target.checked,
                            control: event.target.checked && capability.permissions.control,
                          },
                        }))}
                      />
                      Allow viewing
                    </label>
                    <label className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={formData.features.browserCapability.permissions.control}
                        disabled={!formData.features.browserCapability.permissions.view || formData.features.browserCapability.permissions.level !== "act"}
                        onChange={(event) => updateBrowserCapability((capability) => ({
                          ...capability,
                          permissions: {
                            ...capability.permissions,
                            control: event.target.checked,
                            requireApprovalFor: event.target.checked ? capability.permissions.requireApprovalFor : [],
                          },
                        }))}
                      />
                      Allow browser actions
                    </label>
                    <label className="flex items-start gap-2 text-sm sm:col-span-2">
                      <input
                        type="checkbox"
                        checked={formData.features.browserCapability.permissions.requireApprovalFor?.includes("control") ?? false}
                        disabled={!formData.features.browserCapability.permissions.control}
                        onChange={(event) => updateBrowserCapability((capability) => ({
                          ...capability,
                          permissions: {
                            ...capability.permissions,
                            requireApprovalFor: event.target.checked ? ["control"] : [],
                          },
                        }))}
                        className="mt-0.5"
                      />
                      <span>
                        Require approval for browser actions
                        <span className="block text-xs text-muted-foreground">Read-only viewing stays available. Each browser-changing action needs a verified approval when this is enabled.</span>
                      </span>
                    </label>
                  </div>
                )}
              </section>
            </DialogBody>
            <DialogFooter>
              <OverlayActionBar className="flex-row-reverse" actions={[
                { id: "save-profile", label: submitting ? "Saving..." : editingProfile ? "Update Profile" : "Create Profile", onSelect: () => profileFormRef.current?.requestSubmit(), disabled: submitting, primary: true },
                { id: "cancel", label: "Cancel", onSelect: resetForm },
              ]} />
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      {profileActions.dialog}
    </>
  );
}
