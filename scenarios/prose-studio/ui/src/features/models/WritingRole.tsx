import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
export type Role = {
  id: string;
  label: string;
  description: string;
  local?: {
    provider: string;
    model: string;
    status: string;
    resourceRole: string;
  }[];
};

export function WritingRole({
  model,
  onChange,
  roles,
  inventoryComplete,
}: {
  model: string;
  onChange: (model: string) => void;
  roles: Role[];
  inventoryComplete?: boolean;
}) {
  const { t } = useTranslation();
  const selectedRole = roles.find((role) => role.id === model);
  return (
    <section
      className="rounded-2xl border border-app-border bg-app-card p-5"
      aria-labelledby="selection-heading"
    >
      <h2 id="selection-heading" className="text-lg font-semibold">
        {t(strings.workspace.writingModel)}{" "}
      </h2>
      <p className="mt-1 text-sm text-app-muted-foreground">
        {t(strings.workspace.proseStudioSelectsAGatewayRoleProvider)}{" "}
      </p>
      <label className="mt-5 block text-sm font-medium" htmlFor="writing-role">
        {t(strings.workspace.gatewayRole)}{" "}
      </label>
      <select
        id="writing-role"
        className="mt-2 w-full rounded-lg border border-app-border bg-app-background px-3 py-2"
        value={model}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{t(strings.workspace.chooseARole)}</option>
        {model && !selectedRole && (
          <option value={model} disabled>
            {model}
          </option>
        )}
        {roles.map((role) => (
          <option key={role.id} value={role.id}>
            {role.label} · {role.id}
          </option>
        ))}
      </select>
      {selectedRole && (
        <p className="mt-2 text-sm text-app-muted-foreground">
          {selectedRole.description}
        </p>
      )}
      {roles.length > 0 && model && !selectedRole && (
        <p role="alert">{t(strings.workspace.unsupportedRole)}</p>
      )}
      {selectedRole?.local?.map((item) => (
        <div
          key={item.provider + item.resourceRole}
          className="mt-4 grid gap-1 rounded-lg border border-app-border p-3 text-sm break-words"
        >
          <span>{t(strings.workspace.localCandidate)}</span>
          <strong>{item.model}</strong>
          <span>
            {item.provider} · {item.resourceRole} · {item.status}
          </span>
          <p className="text-xs">{t(strings.workspace.candidateHint)}</p>
        </div>
      ))}
      {inventoryComplete === false && (
        <p className="mt-2 text-sm" role="status">
          {t(strings.workspace.inventoryUnavailable)}
        </p>
      )}
      {inventoryComplete && selectedRole && !selectedRole.local?.length && (
        <p>{t(strings.workspace.noLocalCandidate)}</p>
      )}
    </section>
  );
}
