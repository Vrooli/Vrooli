import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useQuery } from "@tanstack/react-query";
import { Cloud, RefreshCw, CheckCircle2, XCircle, Home, Server, BookOpen } from "lucide-react";
import { fetchHealth } from "../../lib/api";
import { cn } from "../../lib/utils";
import type { View } from "../../hooks/useHashRouter";

interface LayoutProps {
  children: React.ReactNode;
  currentView?: View;
  onNavigate?: (view: View) => void;
}

export function Layout({ children, currentView, onNavigate }: LayoutProps) {
  const { data: health, isLoading, error, refetch } = useQuery({
    queryKey: ["health"],
    queryFn: fetchHealth,
    refetchInterval: 30000, // Refresh every 30s
  });

  const showTabs = currentView && onNavigate && currentView !== "wizard";

  return (
    <div className="min-h-full bg-[color:var(--color-neutral-slate-950)] text-[color:var(--color-neutral-slate-50)]">
      {/* Header */}
      <header className="border-b border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 backdrop-blur-lg sticky top-0 z-50">
        <div className="max-w-6xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="flex items-center justify-between h-16">
            {/* Logo & Title */}
            <div className="flex items-center gap-3">
              <div className="p-2 rounded-lg bg-gradient-to-br from-[color:var(--color-primary-blue-500)] to-[color:var(--color-accent-purple-600)]">
                <Cloud className="h-5 w-5 text-[color:var(--color-contrast-light)]" />
              </div>
              <div>
                <h1 className="text-lg font-semibold text-[color:var(--color-contrast-light)]">Scenario To Cloud</h1>
                <p className="text-xs text-[color:var(--color-neutral-slate-400)] hidden sm:block">Deploy scenarios to VPS</p>
              </div>
            </div>

            {/* Tab Navigation (only shown on dashboard/deployments, not wizard) */}
            {showTabs && (
              <nav className="flex items-center gap-1">
                <RclButton
                  onClick={() => onNavigate("dashboard")}
                  aria-label="Dashboard"
                  className={cn(
                    "flex items-center gap-2 px-3 py-2 rounded-lg text-sm font-medium transition-colors",
                    currentView === "dashboard"
                      ? "bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]"
                      : "text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-contrast-light)]/5"
                  )}
                >
                  <Home className="h-4 w-4" />
                  <span className="hidden sm:inline">Dashboard</span>
                </RclButton>
                <RclButton
                  onClick={() => onNavigate("deployments")}
                  aria-label="Deployments"
                  className={cn(
                    "flex items-center gap-2 px-3 py-2 rounded-lg text-sm font-medium transition-colors",
                    currentView === "deployments"
                      ? "bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]"
                      : "text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-contrast-light)]/5"
                  )}
                >
                  <Server className="h-4 w-4" />
                  <span className="hidden sm:inline">Deployments</span>
                </RclButton>
                <RclButton
                  onClick={() => onNavigate("docs")}
                  aria-label="Documentation"
                  className={cn(
                    "flex items-center gap-2 px-3 py-2 rounded-lg text-sm font-medium transition-colors",
                    currentView === "docs"
                      ? "bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]"
                      : "text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-contrast-light)]/5"
                  )}
                >
                  <BookOpen className="h-4 w-4" />
                  <span className="hidden sm:inline">Docs</span>
                </RclButton>
              </nav>
            )}

            {/* API Status */}
            <div className="flex items-center gap-3">
              <div className="flex items-center gap-2">
                {isLoading && (
                  <div className="flex items-center gap-2 text-sm text-[color:var(--color-neutral-slate-400)]">
                    <RefreshCw className="h-4 w-4 animate-spin" />
                    <span className="hidden sm:inline">Checking...</span>
                  </div>
                )}
                {!isLoading && error && (
                  <div className="flex items-center gap-2 text-sm text-[color:var(--color-danger-red-400)]">
                    <XCircle className="h-4 w-4" />
                    <span className="hidden sm:inline">API Offline</span>
                  </div>
                )}
                {!isLoading && health && (
                  <div className="flex items-center gap-2 text-sm text-[color:var(--color-success-emerald-400)]">
                    <CheckCircle2 className="h-4 w-4" />
                    <span className="hidden sm:inline">API Online</span>
                  </div>
                )}
              </div>
              <RclButton
                onClick={() => refetch()}
                disabled={isLoading}
                className={cn(
                  "p-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5 transition-colors",
                  isLoading && "opacity-50 cursor-not-allowed"
                )}
                aria-label="Refresh API status"
              >
                <RefreshCw className={cn("h-4 w-4", isLoading && "animate-spin")} />
              </RclButton>
            </div>
          </div>
        </div>
      </header>

      {/* Main content */}
      <main className="max-w-6xl mx-auto px-4 sm:px-6 lg:px-8 py-6 sm:py-8">
        {children}
      </main>
    </div>
  );
}
