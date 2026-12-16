import { useEffect, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  DialogBody,
  DialogContent,
  DialogHeader,
  DialogRoot,
  DialogTitle,
} from "@vrooli/react-component-library/Dialog/1";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import {
  AlertCircle,
  CheckCircle,
  Loader2,
  Wine,
  X,
  Clock,
  Info,
  ExternalLink,
} from "lucide-react";
import {
  checkWineStatus,
  fetchWineInstallStatus,
  startWineInstall,
  type WineCheckResponse,
  type WineInstallStatus,
} from "../../lib/api";

interface WineInstallDialogProps {
  onClose: () => void;
  onInstallComplete: () => void;
}

export function WineInstallDialog({
  onClose,
  onInstallComplete,
}: WineInstallDialogProps) {
  const queryClient = useQueryClient();
  const [selectedMethod, setSelectedMethod] = useState<string | null>(null);
  const [installId, setInstallId] = useState<string | null>(null);

  const renderDialog = (label: string, content: ReactNode) => (
    <DialogRoot open onOpenChange={() => {}} closeLabel="Wine installation status">
      <DialogContent className="!w-full !max-w-3xl !border-0 !bg-transparent !p-0 !shadow-none">
        <DialogHeader className="sr-only">
          <DialogTitle>{label}</DialogTitle>
        </DialogHeader>
        <DialogBody className="!p-0">{content}</DialogBody>
      </DialogContent>
    </DialogRoot>
  );

  // Check Wine status
  const { data: wineCheck, isLoading: checkingWine } =
    useQuery<WineCheckResponse>({
      queryKey: ["wine-check"],
      queryFn: checkWineStatus,
    });

  // Install Wine mutation
  const installMutation = useMutation({
    mutationFn: async (method: string) => {
      return startWineInstall(method);
    },
    onSuccess: (data) => {
      setInstallId(data.install_id);
    },
  });

  // Poll installation status
  const { data: installStatus } = useQuery<WineInstallStatus | null>({
    queryKey: ["wine-install-status", installId],
    queryFn: async () => (installId ? fetchWineInstallStatus(installId) : null),
    enabled: !!installId,
    refetchInterval: (query) => {
      // Stop polling if installation complete or failed
      const data = query.state.data;
      if (data?.status === "completed" || data?.status === "failed") {
        return false;
      }
      return 2000; // Poll every 2 seconds during installation
    },
  });

  // When installation completes successfully, invalidate Wine check and notify parent.
  useEffect(() => {
    if (
      !installStatus ||
      installStatus.status !== "completed" ||
      installStatus.method !== "flatpak"
    ) {
      return;
    }

    void queryClient.invalidateQueries({ queryKey: ["wine-check"] });
    const completionTimer = setTimeout(onInstallComplete, 1000);
    return () => {
      clearTimeout(completionTimer);
    };
  }, [installStatus, onInstallComplete, queryClient]);

  const handleInstall = (method: string) => {
    setSelectedMethod(method);
    installMutation.mutate(method);
  };

  if (checkingWine) {
    return renderDialog(
      "Checking Wine status",
      <>
        <Card className="w-full max-w-2xl border-app-border bg-app-surface">
          <CardContent className="p-8 flex items-center justify-center gap-3">
            <Loader2 className="h-6 w-6 animate-spin text-app-primary" />
            <span className="text-[color:var(--color-neutral-slate-300)]">Checking Wine status...</span>
          </CardContent>
        </Card>
      </>,
    );
  }

  // If Wine is already installed, show success and close
  if (wineCheck?.installed) {
    return renderDialog(
      "Wine is Installed",
      <>
        <Card className="w-full max-w-2xl border-[color:var(--color-success-green-700)] bg-app-surface">
          <CardHeader>
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-3">
                <CheckCircle className="h-8 w-8 text-[color:var(--color-success-green-400)]" />
                <div>
                  <CardTitle>Wine is Installed</CardTitle>
                  <CardDescription>{wineCheck.version}</CardDescription>
                </div>
              </div>
              <Button variant="outline" size="sm" onClick={onClose} shape="square">
                <X className="h-4 w-4" />
              </Button>
            </div>
          </CardHeader>
          <CardContent>
            <p className="text-[color:var(--color-neutral-slate-300)] mb-4">
              Wine is already installed and ready for Windows builds.
            </p>
            <Button onClick={onClose} className="w-full" shape="square">
              Continue
            </Button>
          </CardContent>
        </Card>
      </>,
    );
  }

  // Show installation progress
  if (installStatus) {
    const isInstalling = installStatus.status === "installing";
    const isCompleted = installStatus.status === "completed";
    const isFailed = installStatus.status === "failed";

    const dialogTitle = isInstalling
      ? "Installing Wine..."
      : isCompleted
        ? "Installation Complete"
        : "Installation Failed";

    return renderDialog(
      dialogTitle,
      <>
        <Card className="w-full max-w-3xl border-app-border bg-app-surface">
          <CardHeader>
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-3">
                {isInstalling && (
                  <Loader2 className="h-8 w-8 animate-spin text-app-primary" />
                )}
                {isCompleted && (
                  <CheckCircle className="h-8 w-8 text-[color:var(--color-success-green-400)]" />
                )}
                {isFailed && <AlertCircle className="h-8 w-8 text-app-danger" />}
                <div>
                  <CardTitle>
                    {isInstalling && "Installing Wine..."}
                    {isCompleted && "Installation Complete"}
                    {isFailed && "Installation Failed"}
                  </CardTitle>
                  <CardDescription>
                    {installStatus.method === "flatpak" &&
                      "Installing Wine via Flatpak (no sudo required)"}
                    {installStatus.method === "flatpak-auto" &&
                      "Auto-installing Flatpak + Wine (no sudo required)"}
                    {installStatus.method === "appimage" &&
                      "Installing Wine AppImage (no sudo required)"}
                    {installStatus.method === "skip" &&
                      "Skipping Windows build"}
                  </CardDescription>
                </div>
              </div>
              {!isInstalling && (
                <Button variant="outline" size="sm" onClick={onClose} shape="square">
                  <X className="h-4 w-4" />
                </Button>
              )}
            </div>
          </CardHeader>
          <CardContent className="space-y-4">
            {/* Installation Log */}
            <div className="max-h-64 overflow-y-auto rounded border border-app-border bg-[color:var(--color-neutral-slate-950)] p-4 font-mono text-sm">
              {installStatus.log.map((line, i) => (
                <div key={String(i)} className="text-[color:var(--color-neutral-slate-300)]">
                  {line}
                </div>
              ))}
              {installStatus.errorLog.map((line, i) => (
                <div key={`error-${String(i)}`} className="text-app-danger">
                  {line}
                </div>
              ))}
            </div>

            {/* Action Buttons */}
            {isCompleted && installStatus.method === "skip" && (
              <div className="flex gap-3">
                <Button onClick={onClose} className="flex-1" shape="square">
                  Continue (Skip Windows)
                </Button>
              </div>
            )}

            {isCompleted &&
              (installStatus.method === "flatpak" ||
                installStatus.method === "flatpak-auto" ||
                installStatus.method === "appimage") && (
                <div className="flex gap-3">
                  <Button onClick={onInstallComplete} className="flex-1" shape="square">
                    Continue with Windows Build
                  </Button>
                </div>
              )}

            {isFailed && (
              <div className="flex gap-3">
                <Button variant="outline" onClick={onClose} className="flex-1" shape="square">
                  Cancel
                </Button>
                <Button
                  onClick={() => {
                    handleInstall("skip");
                  }}
                  className="flex-1"
                 shape="square">
                  Skip Windows Build
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      </>,
    );
  }

  // Show installation method selection
  return renderDialog(
    "Wine Required for Windows Builds",
    <>
        <Card className="w-full max-w-3xl border-app-border bg-app-surface my-auto">
          <CardHeader>
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-3">
                <Wine className="h-8 w-8 text-app-primary" />
                <div>
                  <CardTitle>Wine Required for Windows Builds</CardTitle>
                  <CardDescription>
                    Building Windows executables on Linux requires Wine
                  </CardDescription>
                </div>
              </div>
              <Button variant="outline" size="sm" onClick={onClose} shape="square">
                <X className="h-4 w-4" />
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-4 max-h-[70vh] overflow-y-auto">
            {/* Info Box */}
            <div className="flex gap-3 rounded border border-[color:var(--color-primary-blue-700)] bg-[color:var(--color-primary-blue-950)]/20 p-4">
              <Info className="h-5 w-5 text-app-primary flex-shrink-0 mt-0.5" />
              <div className="text-sm text-[color:var(--color-neutral-slate-300)]">
                <p className="mb-2">
                  Wine is a compatibility layer that allows building Windows
                  applications on Linux.
                </p>
                <p>
                  We recommend the AppImage method - it's fastest and requires
                  no dependencies.
                </p>
              </div>
            </div>

            {/* Installation Methods */}
            <div className="space-y-3 pb-4">
              {wineCheck?.installMethods &&
              wineCheck.installMethods.length > 0 ? (
                wineCheck.installMethods.map((method) => (
                  <Card
                    key={method.id}
                    className={`cursor-pointer border-2 transition-colors ${
                      selectedMethod === method.id
                        ? "border-[color:var(--color-primary-blue-500)] bg-[color:var(--color-primary-blue-950)]/20"
                        : "border-app-border bg-app-surface-muted/50 hover:border-[color:var(--color-neutral-slate-600)]"
                    }`}
                    onClick={() => {
                      setSelectedMethod(method.id);
                    }}
                  >
                    <CardHeader>
                      <div className="flex items-start justify-between">
                        <div className="flex-1">
                          <CardTitle className="text-lg flex items-center gap-2">
                            {method.name}
                            {method.id === wineCheck.recommendedMethod && (
                              <span className="text-xs bg-app-success/20 text-[color:var(--color-success-green-400)] px-2 py-0.5 rounded">
                                Recommended
                              </span>
                            )}
                          </CardTitle>
                          <CardDescription className="mt-1">
                            {method.description}
                          </CardDescription>
                        </div>
                      </div>
                    </CardHeader>
                    <CardContent>
                      <div className="space-y-3">
                        {/* Metadata */}
                        <div className="flex gap-4 text-sm">
                          <div className="flex items-center gap-2">
                            <Clock className="h-4 w-4 text-app-muted-foreground" />
                            <span className="text-[color:var(--color-neutral-slate-300)]">
                              {method.estimated}
                            </span>
                          </div>
                          {method.requiresSudo && (
                            <div className="flex items-center gap-2">
                              <AlertCircle className="h-4 w-4 text-[color:var(--color-warning-yellow-400)]" />
                              <span className="text-[color:var(--color-warning-yellow-400)]">
                                Requires sudo
                              </span>
                            </div>
                          )}
                          {!method.requiresSudo && (
                            <div className="flex items-center gap-2">
                              <CheckCircle className="h-4 w-4 text-[color:var(--color-success-green-400)]" />
                              <span className="text-[color:var(--color-success-green-400)]">
                                No sudo required
                              </span>
                            </div>
                          )}
                        </div>

                        {/* Steps */}
                        <div>
                          <div className="text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-2">
                            Steps:
                          </div>
                          <ul className="space-y-1">
                            {method.steps.map((step, i) => {
                              // Check if step contains a URL
                              const urlMatch =
                                step.match(/(https?:\/\/[^\s]+)/);
                              if (urlMatch) {
                                const [beforeUrl, url] = step.split(
                                  urlMatch[0],
                                );
                                return (
                                  <li
                                    key={i}
                                    className="text-sm text-app-muted-foreground flex gap-2"
                                  >
                                    <span className="text-[color:var(--color-neutral-slate-600)]">
                                      {i + 1}.
                                    </span>
                                    <span>
                                      {beforeUrl}
                                      <a
                                        href={url}
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        className="text-app-primary hover:text-[color:var(--color-primary-blue-300)] inline-flex items-center gap-1"
                                      >
                                        {url}
                                        <ExternalLink className="h-3 w-3" />
                                      </a>
                                    </span>
                                  </li>
                                );
                              }
                              return (
                                <li
                                  key={i}
                                  className="text-sm text-app-muted-foreground flex gap-2"
                                >
                                  <span className="text-[color:var(--color-neutral-slate-600)]">
                                    {i + 1}.
                                  </span>
                                  <span>{step}</span>
                                </li>
                              );
                            })}
                          </ul>
                        </div>
                      </div>
                    </CardContent>
                  </Card>
                ))
              ) : (
                <div className="text-center py-8 text-app-muted-foreground">
                  <p>No installation methods available.</p>
                  <p className="text-sm mt-2">
                    Please check your system configuration.
                  </p>
                </div>
              )}
            </div>

            {/* Action Buttons */}
            <div className="flex gap-3 pt-4">
              <Button variant="outline" onClick={onClose} className="flex-1" shape="square">
                Cancel
              </Button>
              <Button
                onClick={() => {
                  if (selectedMethod) {
                    handleInstall(selectedMethod);
                  }
                }}
                disabled={!selectedMethod || installMutation.isPending}
                className="flex-1"
               shape="square">
                {installMutation.isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    Starting...
                  </>
                ) : (
                  "Continue"
                )}
              </Button>
            </div>

            {installMutation.isError && (
              <div className="flex items-center gap-2 text-app-danger text-sm">
                <AlertCircle className="h-4 w-4" />
                {installMutation.error.message}
              </div>
            )}
          </CardContent>
        </Card>
    </>,
  );
}
