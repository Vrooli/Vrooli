import { lazy, Suspense, useEffect } from "react";
import { BrowserRouter, Navigate, Route, Routes, useNavigate } from "react-router-dom";
import { getProxyInfo } from "@vrooli/api-base";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions, type ToastInput } from "@vrooli/react-component-library/ToastManager/1";
import { AppShell } from "./components/AppShell";
import { PreferencesProvider } from "./hooks/usePreferences";
import { useTranslation } from "./i18n";
import { strings } from "./consts/strings";
import { StudioShell } from "./features/studio/StudioShell";
import { StudioHome } from "./features/studio/StudioHome";
import { StudioSetup } from "./features/studio/StudioSetup";
import { StudioJobPage } from "./features/studio/StudioJobPage";
import { StudioDocumentPage } from "./features/studio/StudioDocumentPage";

const DiagnosticsPage = lazy(() => import("./features/diagnostics/DiagnosticsPage").then((m) => ({ default: m.DiagnosticsPage })));
const DeviceCapturePage = lazy(() => import("./features/device-capture/DeviceCapturePage").then((m) => ({ default: m.DeviceCapturePage })));
const StatusPage = lazy(() => import("./features/status/StatusPage").then((m) => ({ default: m.StatusPage })));
const ConfigurationPage = lazy(() => import("./features/configuration/ConfigurationPage").then((m) => ({ default: m.ConfigurationPage })));
const VoicesPage = lazy(() => import("./features/voices/VoicesPage").then((m) => ({ default: m.VoicesPage })));
const ModelsPage = lazy(() => import("./features/models/ModelsPage").then((m) => ({ default: m.ModelsPage })));
const UsagePage = lazy(() => import("./features/usage/UsagePage").then((m) => ({ default: m.UsagePage })));
const DocsPage = lazy(() => import("./features/docs/DocsPage").then((m) => ({ default: m.DocsPage })));
const DocViewerPage = lazy(() => import("./features/docs/DocViewerPage").then((m) => ({ default: m.DocViewerPage })));
const SpeakerVerificationPage = lazy(() => import("./features/admin/SpeakerVerificationPage").then((m) => ({ default: m.SpeakerVerificationPage })));
const WakeWordPage = lazy(() => import("./features/admin/WakeWordPage").then((m) => ({ default: m.WakeWordPage })));
const StreamConfigPage = lazy(() => import("./features/admin/StreamConfigPage").then((m) => ({ default: m.StreamConfigPage })));
const DictationStudioPage = lazy(() => import("./features/dictation-studio/DictationStudioPage").then((m) => ({ default: m.DictationStudioPage })));
const ConversationPage = lazy(() => import("./features/conversation/ConversationPage").then((m) => ({ default: m.ConversationPage })));
const NotFoundPage = lazy(() => import("./features/not-found/NotFoundPage").then((m) => ({ default: m.NotFoundPage })));
const AudioIntegrationRoute = lazy(() => import("./routes/AudioIntegrationRoute").then((m) => ({ default: m.AudioIntegrationRoute })));

function getRouterBasename(): string {
  const info = getProxyInfo();
  const path = info?.primary.path ?? info?.basePath;
  if (!path) return "";
  return path.replace(/\/+$/, "");
}

export default function App() {
  const basename = getRouterBasename();
  return (
    <ToastManagerProvider>
      <PreferencesProvider>
        <BrowserRouter basename={basename} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
          <Suspense fallback={<RouteFallback />}>
            <Routes>
              {/* First-principles redesign: one place for every audio job. */}
              <Route path="setup" element={<StudioSetup />} />
              <Route element={<StudioShell />}>
                <Route index element={<StudioHome />} />
                <Route path="studio/document/:id" element={<StudioDocumentPage />} />
                <Route path="studio/:job" element={<StudioJobPage />} />
              </Route>
              {/* Advanced operational workspace retained behind More. */}
              <Route element={<AppShell />}>
                <Route path="diagnostics" element={<AudioIntegrationRoute><DiagnosticsPage /></AudioIntegrationRoute>} />
                <Route path="device-capture" element={<AudioIntegrationRoute><DeviceCapturePage /></AudioIntegrationRoute>} />
                <Route path="dictation-studio" element={<AudioIntegrationRoute><DictationStudioPage /></AudioIntegrationRoute>} />
                <Route path="conversation" element={<ConversationPage />} />
                <Route path="status" element={<StatusPage />} />
                <Route path="configuration" element={<ConfigurationPage />} />
                <Route path="voices" element={<VoicesPage />} />
                <Route path="models" element={<ModelsPage />} />
                <Route path="usage" element={<UsagePage />} />
                <Route path="docs" element={<DocsPage />} />
                <Route path="docs/*" element={<DocViewerPage />} />
                <Route path="admin/speaker-verification" element={<SpeakerVerificationPage />} />
                <Route path="admin/wake-word" element={<WakeWordPage />} />
                <Route path="admin/stream-config" element={<AudioIntegrationRoute><StreamConfigPage /></AudioIntegrationRoute>} />
                <Route path="overview" element={<Navigate to="/" replace />} />
                <Route path="*" element={<NotFoundPage />} />
              </Route>
            </Routes>
          </Suspense>
          <FallbackToastBridge />
        </BrowserRouter>
        <Toast />
      </PreferencesProvider>
    </ToastManagerProvider>
  );
}

function FallbackToastBridge() {
  const { push } = useToastActions();
  const navigate = useNavigate();

  useEffect(() => {
    const handleNotice = (event: Event) => push((event as CustomEvent<ToastInput>).detail);
    const handleNavigate = (event: Event) => navigate((event as CustomEvent<string>).detail);
    window.addEventListener("audio-tools:fallback-notice", handleNotice);
    window.addEventListener("audio-tools:navigate", handleNavigate);
    return () => {
      window.removeEventListener("audio-tools:fallback-notice", handleNotice);
      window.removeEventListener("audio-tools:navigate", handleNavigate);
    };
  }, [navigate, push]);

  return null;
}

function RouteFallback() {
  const { t } = useTranslation();
  return (
    <div
      role="status"
      aria-label={t(strings.common.loading)}
      className="flex h-full items-center justify-center text-sm text-app-muted-foreground"
    >
      <span
        aria-hidden="true"
        className="h-6 w-6 animate-spin rounded-full border-2 border-app-border border-t-app-primary"
      />
    </div>
  );
}
