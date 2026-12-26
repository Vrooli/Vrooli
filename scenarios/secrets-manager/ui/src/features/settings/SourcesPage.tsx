import { ProjectCredentials } from "../../ProjectCredentials";
import { useCallback, useEffect, useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Check, KeyRound, ShieldCheck } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { PasswordInput as RclPasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { getSourceHealth, listSources, type Source } from "../../lib/passwordManagerApi";
import { ErrorBoundaryNotice } from "../../components/ui/ErrorBoundaryNotice";

export function SourcesPage({
  onCreate,
}: {
  onCreate: (input: { kind: string; label: string; endpoint?: string; bootstrap_ref?: string }) => void;
}) {
  const [sources, setSources] = useState<Source[]>([]);
  const [kind, setKind] = useState("native");
  const [label, setLabel] = useState("");
  const [endpoint, setEndpoint] = useState("");
  const [bootstrapRef, setBootstrapRef] = useState("");
  const [health, setHealth] = useState<Record<string, Source>>({});
  const [error, setError] = useState("");
  const refresh = useCallback(async () => {
    try {
      setSources((await listSources()).sources || []);
      setError("");
    } catch (caught) {
      setError(
        caught instanceof Error
          ? caught.message
          : "Sources could not be loaded. Retry when the authority is available.",
      );
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const checkHealth = async (source: Source) => {
    try {
      const observed = await getSourceHealth(source.id);
      setHealth((current) => ({ ...current, [source.id]: observed }));
      setError("");
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Source health could not be checked.");
    }
  };
  const submit = () => {
    onCreate({ kind, label, endpoint: endpoint || undefined, bootstrap_ref: bootstrapRef || undefined });
    setLabel("");
    setEndpoint("");
    setBootstrapRef("");
    void refresh();
  };
  return (
    <section
      className="single-column"
      data-experience-region="sources-workspace"
      data-experience-surface="sources-workspace"
      data-experience-state="ready"
    >
      <ProjectCredentials />
      <div className="section-intro">
        <div>
          <span className="eyebrow">EXPLICIT PROVIDERS</span>
          <h2>Sources</h2>
          <p className="muted">Connect a service and check what it can do.</p>
        </div>
      </div>
      {error && <ErrorBoundaryNotice message={error} />}
      <div className="access-layout">
        <RclForm
          className="panel-card"
          onSubmit={submit}
          footer={
            <RclButton type="submit" className="button button-primary">
              Register source
            </RclButton>
          }
        >
          <div className="panel-heading">
            <KeyRound size={18} />
            <div>
              <h3>Register a source</h3>
              <p>Bootstrap references stay out of ordinary responses.</p>
            </div>
          </div>
          <label>
            Source type
            <SelectControl value={kind} onChange={(event) => setKind(event.target.value)}>
              <option value="native">This computer</option>
              <option value="onepassword">1Password</option>
              <option value="bitwarden_secrets">Bitwarden for teams</option>
              <option value="bitwarden_vault">Bitwarden personal</option>
            </SelectControl>
          </label>
          <label>
            Label
            <RclInput
              required
              value={label}
              onChange={(event) => setLabel(event.target.value)}
              placeholder="Work account"
            />
          </label>
          {kind !== "native" && (
            <>
              <label>
                HTTPS endpoint
                <RclInput
                  required
                  value={endpoint}
                  onChange={(event) => setEndpoint(event.target.value)}
                  placeholder="https://vault.example"
                />
              </label>
              <RclPasswordInput
                label="Bootstrap reference"
                value={bootstrapRef}
                onValueChange={setBootstrapRef}
                placeholder="Owner-managed reference"
                autoComplete="new-password"
                revealable={false}
              />
            </>
          )}
        </RclForm>
        <div className="panel-card" data-testid="source-list">
          <div className="panel-heading">
            <ShieldCheck size={18} />
            <div>
              <h3>Registered authorities</h3>
              <p>Capabilities are declarations until an adapter supplies verification evidence.</p>
            </div>
          </div>
          {sources.length === 0 ? (
            <span className="empty-label">No sources registered</span>
          ) : (
            sources.map((source) => {
              const observed = health[source.id];
              return (
                <div className="request-row" key={source.id}>
                  <strong>{source.label}</strong>
                  <span>
                    {source.kind} · {source.status}
                    {source.endpoint ? " · " + source.endpoint : ""}
                  </span>
                  <small>
                    Supported operations:{" "}
                    {Object.entries(source.capabilities)
                      .filter(([, enabled]) => enabled)
                      .map(([name]) => name)
                      .join(" · ") || "none declared"}
                  </small>
                  <div className="inline-actions">
                    <RclButton className="button button-quiet" onClick={() => void checkHealth(source)}>
                      Check health and capabilities
                    </RclButton>
                    {observed && (
                      <span
                        className={
                          observed.status === "healthy" || observed.status === "configured"
                            ? "status-chip online"
                            : "status-chip"
                        }
                      >
                        {observed.status}
                        {observed.last_error ? " · " + observed.last_error : ""}
                      </span>
                    )}
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>
    </section>
  );
}
