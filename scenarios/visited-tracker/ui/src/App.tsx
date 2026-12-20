import { usePageShortcuts } from "./hooks/usePageShortcuts";
import { getProxyInfo } from "@vrooli/api-base";
import { useState } from "react";
import { BrowserRouter, Routes, Route, useNavigate, useParams } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ToastManagerProvider, useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { CampaignList } from "./components/CampaignList";
import { CampaignDetail } from "./components/CampaignDetail";
import { CreateCampaignDialog } from "./components/CreateCampaignDialog";
import { KeyboardShortcutsDialog } from "./components/KeyboardShortcutsDialog";
import { createCampaign } from "./lib/api";
import type { CreateCampaignRequest } from "./lib/api";

function CampaignListPage() {
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [helpDialogOpen, setHelpDialogOpen] = useState(false);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { push } = useToastActions();

  const createMutation = useMutation({
    mutationFn: createCampaign,
    onSuccess: (campaign) => {
      queryClient.invalidateQueries({ queryKey: ["campaigns"] });
      setCreateDialogOpen(false);
      navigate(`/campaign/${campaign.id}`);
      push({ title: `Campaign "${campaign.name}" created successfully`, tone: "success" });
    },
    onError: (error) => {
      push({ title: `Failed to create campaign: ${(error as Error).message}`, tone: "error" });
    }
  });

  usePageShortcuts({ '?': () => setHelpDialogOpen(true) });

  const handleViewCampaign = (id: string) => {
    navigate(`/campaign/${id}`);
  };

  const handleCreateCampaign = (data: CreateCampaignRequest) => {
    createMutation.mutate(data);
  };

  return (
    <>
      <CampaignList
        onViewCampaign={handleViewCampaign}
        onCreateClick={() => setCreateDialogOpen(true)}
        onHelpClick={() => setHelpDialogOpen(true)}
      />

      <CreateCampaignDialog
        open={createDialogOpen}
        onOpenChange={setCreateDialogOpen}
        onSubmit={handleCreateCampaign}
        isLoading={createMutation.isPending}
      />

      <KeyboardShortcutsDialog
        open={helpDialogOpen}
        onOpenChange={setHelpDialogOpen}
      />
    </>
  );
}

function CampaignDetailPage() {
  const { campaignId } = useParams<{ campaignId: string }>();
  const navigate = useNavigate();

  const handleBackToList = () => {
    navigate('/');
  };

  if (!campaignId) {
    return null;
  }

  return <CampaignDetail campaignId={campaignId} onBack={handleBackToList} />;
}

function AppContent() {
  return (
    <Routes>
      <Route path="/" element={<CampaignListPage />} />
      <Route path="/campaign/:campaignId" element={<CampaignDetailPage />} />
    </Routes>
  );
}

export default function App() {
  return (
    <ToastManagerProvider>
      <BrowserRouter basename={getProxyInfo()?.basePath || '/'}>
        <AppContent />
      </BrowserRouter>
      <Toast />
    </ToastManagerProvider>
  );
}
