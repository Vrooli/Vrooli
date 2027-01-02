import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { BrowserRouter, Routes, Route, useNavigate } from "react-router-dom";
import { getProxyInfo } from "@vrooli/api-base";
import { AppShell } from "./components/layout/AppShell";
import Dashboard from "./pages/Dashboard";
import ScenarioDetail from "./pages/ScenarioDetail";
import FileDetail from "./pages/FileDetail";
import IssuesView from "./pages/IssuesView";
import CampaignsView from "./pages/CampaignsView";
import SettingsView from "./pages/SettingsView";
import { KeyboardShortcuts } from "./components/ui/keyboard-shortcuts";

function getRouterBasename(): string {
  const proxyInfo = getProxyInfo();
  const proxyPath = proxyInfo?.primary?.path ?? proxyInfo?.basePath;
  if (!proxyPath) {
    return "";
  }
  return proxyPath.replace(/\/+$/, "");
}

function AppContent() {
  const navigate = useNavigate();

  return (
    <>
      <BaseStyles />
      <AppShell>
        <div aria-label="Tidiness Manager Application">
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/dashboard" element={<Dashboard />} />
            <Route path="/scenario/:scenarioName" element={<ScenarioDetail />} />
            <Route path="/scenario/:scenarioName/file/*" element={<FileDetail />} />
            <Route path="/scenario/:scenarioName/issues" element={<IssuesView />} />
            <Route path="/campaigns" element={<CampaignsView />} />
            <Route path="/settings" element={<SettingsView />} />
          </Routes>
        </div>
      </AppShell>
      <KeyboardShortcuts onNavigate={navigate} />
    </>
  );
}

export default function App() {
  const routerBasename = getRouterBasename();

  return (
    <BrowserRouter basename={routerBasename}>
      <AppContent />
    </BrowserRouter>
  );
}
