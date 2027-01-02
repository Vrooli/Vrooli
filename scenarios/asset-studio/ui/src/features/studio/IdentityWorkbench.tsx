import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import type { Identity } from "@vrooli/proto-types/asset-studio/v1/studio/studio_pb";
import { createProductIdentity, createRender, listIdentities, resolveProductSpec } from "../../api/studio";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export function IdentityWorkbench() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [identities, setIdentities] = useState<Identity[]>([]);
  const [name, setName] = useState("Vrooli Operational Console");
  const [form, setForm] = useState("web application interface");
  const [finish, setFinish] = useState("slate neutral with cyan emphasis");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [activeIdentity, setActiveIdentity] = useState<Identity | null>(null);
  const [payload, setPayload] = useState("");
  useEffect(() => {
    void listIdentities()
      .then(setIdentities)
      .catch(() => setError(t(strings.studio.loadError)));
  }, [t]);
  async function submit() {
    setSaving(true);
    setError("");
    try {
      const identity = await createProductIdentity({ name, form, finish });
      setIdentities((current) => [...current, identity]);
      setActiveIdentity(identity);
    } catch {
      setError(t(strings.studio.createError));
    } finally {
      setSaving(false);
    }
  }
  async function render() {
    if (!activeIdentity || saving) return;
    setSaving(true);
    setError("");
    try {
      const spec = await resolveProductSpec(activeIdentity.id, activeIdentity.name);
      setPayload(spec.payload);
      const id = await createRender(spec.specId, 0.02);
      navigate("/inspect?" + new URLSearchParams({ render: id }));
    } catch {
      setError(t(strings.studio.renderError));
    } finally {
      setSaving(false);
    }
  }
  return (
    <>
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.35fr)]">
        <Card>
          <CardHeader>
            <CardTitle>{t(strings.studio.libraryTitle)}</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="mb-3 text-sm text-app-muted-foreground">{t(strings.studio.libraryDescription)}</p>
            <ul className="space-y-2" aria-live="polite">
              {identities.length === 0 ? (
                <li className="rounded-control border border-dashed border-app-border p-3 text-sm text-app-muted-foreground">
                  {t(strings.studio.libraryEmpty)}
                </li>
              ) : (
                identities.map((identity) => (
                  <li className="rounded-control border border-app-border p-3" key={identity.id}>
                    <Button
                      type="submit"
                      className="w-full text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-primary/50"
                      disabled={saving}
                      onClick={() => {
                        setActiveIdentity(identity);
                        setPayload("");
                      }}
                    >
                      <p className="font-medium">{identity.name}</p>
                      <p className="text-sm text-app-muted-foreground">
                        {t(strings.studio.version, { kind: identity.kind, version: identity.version })}
                      </p>
                    </Button>
                  </li>
                ))
              )}
            </ul>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{t(strings.studio.authorTitle)}</CardTitle>
          </CardHeader>
          <CardContent>
            <div className="space-y-3">
              <label className="block text-sm font-medium" htmlFor="identity-name">
                {t(strings.studio.name)}
              </label>
              <Input id="identity-name" value={name} onChange={(event) => setName(event.target.value)} />
              <label className="block text-sm font-medium" htmlFor="identity-form">
                {t(strings.studio.form)}
              </label>
              <Input id="identity-form" value={form} onChange={(event) => setForm(event.target.value)} />
              <label className="block text-sm font-medium" htmlFor="identity-finish">
                {t(strings.studio.finish)}
              </label>
              <Input
                id="identity-finish"
                value={finish}
                onChange={(event) => setFinish(event.target.value)}
              />
              {error && (
                <p
                  className="rounded-control border border-app-danger/40 p-3 text-sm text-app-danger"
                  role="alert"
                >
                  {error}
                </p>
              )}
              <Button
                disabled={saving || !name.trim() || !form.trim() || !finish.trim()}
                onClick={() => void submit()}
              >
                {saving ? t(strings.studio.saving) : t(strings.studio.create)}
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
      <Card className="mt-4">
        <CardHeader>
          <CardTitle>{t(strings.studio.renderTitle)}</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="space-y-3">
            <p className="text-sm text-app-muted-foreground">
              {activeIdentity
                ? t(strings.studio.selected, { name: activeIdentity.name, version: activeIdentity.version })
                : t(strings.studio.choose)}
            </p>
            {payload && (
              <pre className="overflow-x-auto rounded-control border border-app-border bg-app-surface-muted p-3 text-xs">
                {payload}
              </pre>
            )}
            <Button disabled={!activeIdentity || saving} onClick={() => void render()}>
              {saving ? t(strings.studio.submitting) : t(strings.studio.render)}
            </Button>
          </div>
        </CardContent>
      </Card>
    </>
  );
}
