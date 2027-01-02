import { useState, useCallback, useEffect } from "react";
import {
  Play,
  Square,
  Camera,
  Circle,
  WifiOff,
  Snail,
  Move,
  Settings,
  ClipboardCopy,
  ClipboardPaste,
  Moon,
  Globe,
  Loader2,
  AlertCircle,
  X,
} from "lucide-react";
import { Popover, PopoverTrigger, PopoverContent } from "@vrooli/react-component-library/Popover/1";
import { useLiveDesktopStore } from "../../store/liveDesktopStore";
import {
  executeDesktopControl,
  controlResultString,
  type ControlResult,
} from "../../lib/api/livedesktop";
import { DesktopNetworkMode } from "@vrooli/proto-types/scenario-to-desktop/v1/domain/evidence_pb";

interface MenuItemProps {
  icon: React.ReactNode;
  label: string;
  onClick: () => void;
  disabled?: boolean;
  dimmed?: boolean;
  toggle?: boolean;
  toggleActive?: boolean;
  loading?: boolean;
}

function MenuItem({
  icon,
  label,
  onClick,
  disabled,
  dimmed,
  toggle,
  toggleActive,
  loading,
}: MenuItemProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled || loading}
      className={`flex items-center gap-2 w-full px-3 py-1.5 text-xs text-left rounded transition
        ${dimmed ? "text-[color:var(--color-neutral-slate-500)] cursor-not-allowed" : "text-[color:var(--color-neutral-slate-300)] hover:bg-app-surface-muted hover:text-[color:var(--color-neutral-slate-100)]"}
        ${disabled ? "opacity-50 cursor-not-allowed" : ""}
      `}
    >
      <span className="w-4 h-4 shrink-0 flex items-center justify-center">
        {loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : icon}
      </span>
      <span className="flex-1">{label}</span>
      {toggle && (
        <span
          className={`w-3 h-3 rounded-full border ${
            toggleActive
              ? "bg-[color:var(--color-success-emerald-400)] border-[color:var(--color-success-emerald-500)]"
              : "bg-transparent border-[color:var(--color-neutral-slate-600)]"
          }`}
        />
      )}
    </button>
  );
}

interface InlineFormProps {
  children: React.ReactNode;
  onClose: () => void;
}

function InlineForm({ children, onClose }: InlineFormProps) {
  return (
    <div className="px-3 py-2 border-t border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/50">
      <div className="flex items-center justify-between mb-2">
        <span className="text-[10px] text-[color:var(--color-neutral-slate-500)] uppercase tracking-wider">
          Settings
        </span>
        <button
          type="button"
          onClick={onClose}
          className="text-[color:var(--color-neutral-slate-500)] hover:text-[color:var(--color-neutral-slate-300)]"
        >
          <X className="h-3 w-3" />
        </button>
      </div>
      {children}
    </div>
  );
}

export function DesktopControlsMenu() {
  const activeSession = useLiveDesktopStore((s) => s.activeSession);
  const connectionStatus = useLiveDesktopStore((s) => s.connectionStatus);
  const [activeAction, setActiveAction] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [subForm, setSubForm] = useState<string | null>(null);

  // Form state
  const [resizeWidth, setResizeWidth] = useState(1280);
  const [resizeHeight, setResizeHeight] = useState(720);
  const [envInput, setEnvInput] = useState("");
  const [clipboardContent, setClipboardContent] = useState("");
  const [localeInput, setLocaleInput] = useState("");
  const [bandwidthInput, setBandwidthInput] = useState(256);

  const connected = connectionStatus === "connected";
  const sessionId = activeSession?.sessionId;

  const execute = useCallback(
    async (action: string, params?: Record<string, unknown>) => {
      if (!sessionId) return;
      setActiveAction(action);
      setError(null);
      try {
        const result: ControlResult = await executeDesktopControl(sessionId, {
          action,
          params,
        });
        if (controlResultString(result, "status") === "error") {
          setError(controlResultString(result, "message") ?? "Action failed");
        }
        // Refresh session state
        await useLiveDesktopStore.getState().refreshSession();
      } catch (err) {
        setError(err instanceof Error ? err.message : "Action failed");
      } finally {
        setActiveAction(null);
      }
    },
    [sessionId],
  );

  // Auto-dismiss errors after 5s without scheduling work during render.
  useEffect(() => {
    if (!error) return;
    const timeout = window.setTimeout(() => {
      setError(null);
    }, 5000);
    return () => {
      window.clearTimeout(timeout);
    };
  }, [error]);

  const isRecording = activeSession?.recording ?? false;
  const networkMode = activeSession?.networkMode ?? DesktopNetworkMode.NORMAL;
  const darkMode = activeSession?.darkMode ?? false;
  const appRunning = activeSession?.appRunning ?? false;

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex items-center gap-1.5 rounded px-2 py-1 text-xs font-medium text-[color:var(--color-primary-blue-300)] border border-[color:var(--color-primary-blue-800)]/50 hover:bg-[color:var(--color-primary-blue-950)]/30 hover:text-[color:var(--color-primary-blue-200)] transition"
        >
          <Settings className="h-3.5 w-3.5" />
          Controls
        </button>
      </PopoverTrigger>
      <PopoverContent
        placement="bottom-end"
        className="max-h-[70vh] overflow-y-auto"
      >
        {/* Error banner */}
        {error && (
          <div className="flex items-center gap-2 px-3 py-1.5 bg-[color:var(--color-danger-red-950)]/40 border-b border-[color:var(--color-danger-red-800)]/40">
            <AlertCircle className="h-3 w-3 text-app-danger shrink-0" />
            <span className="text-[11px] text-[color:var(--color-danger-red-300)] truncate flex-1">
              {error}
            </span>
            <button
              type="button"
              onClick={() => {
                setError(null);
              }}
              className="text-app-danger hover:text-[color:var(--color-danger-red-200)] p-0.5"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
        )}

        {/* App section */}
        <div className="py-1.5">
          <div className="px-3 py-1 text-[10px] text-[color:var(--color-neutral-slate-500)] uppercase tracking-wider font-medium">
            App
          </div>
          <MenuItem
            icon={<Play className="h-3.5 w-3.5" />}
            label="Launch App"
            onClick={() => void execute("launch_app")}
            disabled={!connected}
            loading={activeAction === "launch_app"}
          />
          <MenuItem
            icon={<Square className="h-3.5 w-3.5" />}
            label="Quit App"
            onClick={() => void execute("quit_app")}
            disabled={!connected}
            dimmed={!appRunning}
            loading={activeAction === "quit_app"}
          />
          <MenuItem
            icon={<Camera className="h-3.5 w-3.5" />}
            label="Screenshot"
            onClick={() => void execute("screenshot")}
            disabled={!connected}
            loading={activeAction === "screenshot"}
          />
          <MenuItem
            icon={
              <Circle
                className={`h-3.5 w-3.5 ${isRecording ? "text-app-danger fill-app-danger" : ""}`}
              />
            }
            label={isRecording ? "Stop Recording" : "Record"}
            onClick={() =>
              void execute(isRecording ? "stop_recording" : "start_recording")
            }
            disabled={!connected}
            loading={
              activeAction === "start_recording" ||
              activeAction === "stop_recording"
            }
          />
        </div>

        {/* Environment section */}
        <div className="border-t border-[color:var(--color-neutral-slate-800)] py-1.5">
          <div className="px-3 py-1 text-[10px] text-[color:var(--color-neutral-slate-500)] uppercase tracking-wider font-medium">
            Environment
          </div>
          <MenuItem
            icon={<WifiOff className="h-3.5 w-3.5" />}
            label="Offline Mode"
            onClick={() =>
              void execute("offline_mode", {
                enabled: networkMode !== DesktopNetworkMode.OFFLINE,
              })
            }
            disabled={!connected}
            toggle
            toggleActive={networkMode === DesktopNetworkMode.OFFLINE}
            loading={activeAction === "offline_mode"}
          />
          <MenuItem
            icon={<Snail className="h-3.5 w-3.5" />}
            label="Slow Connection"
            onClick={() => {
              if (networkMode === DesktopNetworkMode.SLOW) {
                void execute("slow_connection", { enabled: false });
              } else {
                setSubForm("slow");
              }
            }}
            disabled={!connected}
            toggle
            toggleActive={networkMode === DesktopNetworkMode.SLOW}
            loading={activeAction === "slow_connection"}
          />
          {subForm === "slow" && (
            <InlineForm
              onClose={() => {
                setSubForm(null);
              }}
            >
              <div className="flex items-center gap-2">
                <input
                  type="number"
                  aria-label="Bandwidth limit"
                  min={1}
                  value={bandwidthInput}
                  onChange={(e) => {
                    setBandwidthInput(Number(e.target.value));
                  }}
                  className="w-20 rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)]"
                  placeholder="kbps"
                />
                <span className="text-[10px] text-[color:var(--color-neutral-slate-500)]">kbps</span>
                <button
                  type="button"
                  onClick={() => {
                    void execute("slow_connection", {
                      enabled: true,
                      bandwidth_kbps: bandwidthInput,
                    });
                    setSubForm(null);
                  }}
                  className="rounded bg-[color:var(--color-primary-blue-600)] px-2 py-1 text-xs text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-primary-blue-500)]"
                >
                  Apply
                </button>
              </div>
            </InlineForm>
          )}
          <MenuItem
            icon={<Move className="h-3.5 w-3.5" />}
            label="Resize Display..."
            onClick={() => {
              setSubForm(subForm === "resize" ? null : "resize");
            }}
            disabled={!connected}
          />
          {subForm === "resize" && (
            <InlineForm
              onClose={() => {
                setSubForm(null);
              }}
            >
              <div className="flex items-center gap-2">
                <input
                  type="number"
                  aria-label="Desktop width"
                  min={640}
                  max={3840}
                  value={resizeWidth}
                  onChange={(e) => {
                    setResizeWidth(Number(e.target.value));
                  }}
                  className="w-16 rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)]"
                />
                <span className="text-[color:var(--color-neutral-slate-500)]">&times;</span>
                <input
                  type="number"
                  aria-label="Desktop height"
                  min={480}
                  max={2160}
                  value={resizeHeight}
                  onChange={(e) => {
                    setResizeHeight(Number(e.target.value));
                  }}
                  className="w-16 rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)]"
                />
                <button
                  type="button"
                  onClick={() => {
                    void execute("resize_display", {
                      width: resizeWidth,
                      height: resizeHeight,
                    });
                    setSubForm(null);
                  }}
                  className="rounded bg-[color:var(--color-primary-blue-600)] px-2 py-1 text-xs text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-primary-blue-500)]"
                >
                  Apply
                </button>
              </div>
            </InlineForm>
          )}
          <MenuItem
            icon={<Settings className="h-3.5 w-3.5" />}
            label="Env Variables..."
            onClick={() => {
              setSubForm(subForm === "env" ? null : "env");
            }}
            disabled={!connected}
          />
          {subForm === "env" && (
            <InlineForm
              onClose={() => {
                setSubForm(null);
              }}
            >
              <textarea
                aria-label="Environment variables"
                value={envInput}
                onChange={(e) => {
                  setEnvInput(e.target.value);
                }}
                placeholder={"KEY=VALUE\nANOTHER=VALUE"}
                rows={3}
                className="w-full rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)] mb-2 font-mono"
              />
              <button
                type="button"
                onClick={() => {
                  const vars: Record<string, string> = {};
                  for (const line of envInput.split("\n")) {
                    const idx = line.indexOf("=");
                    if (idx > 0) {
                      vars[line.slice(0, idx).trim()] = line
                        .slice(idx + 1)
                        .trim();
                    }
                  }
                  void execute("inject_env", { vars });
                  setSubForm(null);
                }}
                className="rounded bg-[color:var(--color-primary-blue-600)] px-2 py-1 text-xs text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-primary-blue-500)]"
              >
                Inject
              </button>
            </InlineForm>
          )}
        </div>

        {/* Advanced section */}
        <div className="border-t border-[color:var(--color-neutral-slate-800)] py-1.5">
          <div className="px-3 py-1 text-[10px] text-[color:var(--color-neutral-slate-500)] uppercase tracking-wider font-medium">
            Advanced
          </div>
          <MenuItem
            icon={<ClipboardCopy className="h-3.5 w-3.5" />}
            label="Read Clipboard"
            onClick={() => void execute("clipboard_read")}
            disabled={!connected}
            loading={activeAction === "clipboard_read"}
          />
          <MenuItem
            icon={<ClipboardPaste className="h-3.5 w-3.5" />}
            label="Write Clipboard..."
            onClick={() => {
              setSubForm(subForm === "clipboard" ? null : "clipboard");
            }}
            disabled={!connected}
          />
          {subForm === "clipboard" && (
            <InlineForm
              onClose={() => {
                setSubForm(null);
              }}
            >
              <textarea
                aria-label="Clipboard content"
                value={clipboardContent}
                onChange={(e) => {
                  setClipboardContent(e.target.value);
                }}
                placeholder="Clipboard content..."
                rows={2}
                className="w-full rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)] mb-2"
              />
              <button
                type="button"
                onClick={() => {
                  void execute("clipboard_write", {
                    content: clipboardContent,
                  });
                  setSubForm(null);
                }}
                className="rounded bg-[color:var(--color-primary-blue-600)] px-2 py-1 text-xs text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-primary-blue-500)]"
              >
                Write
              </button>
            </InlineForm>
          )}
          <MenuItem
            icon={<Moon className="h-3.5 w-3.5" />}
            label="Dark Mode"
            onClick={() => void execute("dark_mode", { enabled: !darkMode })}
            disabled={!connected}
            toggle
            toggleActive={darkMode}
            loading={activeAction === "dark_mode"}
          />
          <MenuItem
            icon={<Globe className="h-3.5 w-3.5" />}
            label="Locale..."
            onClick={() => {
              setSubForm(subForm === "locale" ? null : "locale");
            }}
            disabled={!connected}
          />
          {subForm === "locale" && (
            <InlineForm
              onClose={() => {
                setSubForm(null);
              }}
            >
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  aria-label="Locale"
                  value={localeInput}
                  onChange={(e) => {
                    setLocaleInput(e.target.value);
                  }}
                  placeholder="e.g., fr_FR.UTF-8"
                  className="flex-1 rounded border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-2 py-1 text-xs text-[color:var(--color-neutral-slate-200)]"
                />
                <button
                  type="button"
                  onClick={() => {
                    void execute("locale", { locale: localeInput });
                    setSubForm(null);
                  }}
                  className="rounded bg-[color:var(--color-primary-blue-600)] px-2 py-1 text-xs text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-primary-blue-500)]"
                >
                  Apply
                </button>
              </div>
            </InlineForm>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
