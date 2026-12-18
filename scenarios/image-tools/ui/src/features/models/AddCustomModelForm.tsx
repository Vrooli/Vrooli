import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Form } from "@vrooli/react-component-library/Form/1";
import { FormActions } from "@vrooli/react-component-library/FormActions/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { modelsClient } from "../../api/models";
import { errorMessage } from "../../lib/errorMessage";

/** Split a comma-separated operations field into a trimmed, non-empty list. */
const parseOperations = (raw: string): string[] =>
  raw
    .split(",")
    .map((s) => s.trim())
    .filter((s) => s.length > 0);

type CustomModelValues = {
  id: string;
  operations: string;
  backend: string;
  localPath: string;
  downloadUrl: string;
};

/**
 * AddCustomModelForm registers an operator-provided local/custom model via
 * AddCustomModel. The id, operations, and backend land on the embedded Model
 * message; local path / download URL are top-level request fields. On success
 * it invalidates the models list so the new [custom] entry appears.
 */
export function AddCustomModelForm() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const [formStore] = useState(() => createFormStore<CustomModelValues>({
    initialValues: { id: "", operations: "", backend: "", localPath: "", downloadUrl: "" },
  }));
  const id = useFormStore(formStore, "id");
  const operations = useFormStore(formStore, "operations");
  const backend = useFormStore(formStore, "backend");
  const localPath = useFormStore(formStore, "localPath");
  const downloadUrl = useFormStore(formStore, "downloadUrl");

  const addMutation = useMutation({
    mutationFn: (values: CustomModelValues) =>
      modelsClient.addCustomModel({
        model: { id: values.id.trim(), operations: parseOperations(values.operations), backend: values.backend.trim() },
        localPath: values.localPath.trim(),
        downloadUrl: values.downloadUrl.trim(),
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["models"] });
      formStore.reset();
    },
  });

  const onSubmit = (values: CustomModelValues) => {
    if (values.id.trim()) addMutation.mutate(values);
  };

  const fieldId = (key: string) => `add-custom-${key}`;

  return (
    <section
      aria-label={t(strings.models.addCustom.title)}
      className="mt-4 rounded-xl border border-app-border bg-app-surface p-4"
    >
      <h2 className="text-sm font-medium text-app-muted-foreground">{t(strings.models.addCustom.title)}</h2>
      <Form
        store={formStore}
        data-testid={selectors.models.addCustom.form}
        onSubmit={onSubmit}
        className="mt-3 flex flex-col gap-3"
      >
        <div className="flex flex-col gap-1">
          <label htmlFor={fieldId("id")} className="text-xs text-app-muted-foreground">
            {t(strings.models.addCustom.idLabel)}
          </label>
          <Input
            id={fieldId("id")}
            data-testid={selectors.models.addCustom.id}
            value={id.value}
            onChange={(e) => id.setValue(e.target.value)}
            required
          />
        </div>
        <div className="flex flex-col gap-1">
          <label htmlFor={fieldId("operations")} className="text-xs text-app-muted-foreground">
            {t(strings.models.addCustom.operationsLabel)}
          </label>
          <Input
            id={fieldId("operations")}
            data-testid={selectors.models.addCustom.operations}
            value={operations.value}
            onChange={(e) => operations.setValue(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1">
          <label htmlFor={fieldId("backend")} className="text-xs text-app-muted-foreground">
            {t(strings.models.addCustom.backendLabel)}
          </label>
          <Input
            id={fieldId("backend")}
            data-testid={selectors.models.addCustom.backend}
            value={backend.value}
            onChange={(e) => backend.setValue(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1">
          <label htmlFor={fieldId("local-path")} className="text-xs text-app-muted-foreground">
            {t(strings.models.addCustom.localPathLabel)}
          </label>
          <Input
            id={fieldId("local-path")}
            data-testid={selectors.models.addCustom.localPath}
            value={localPath.value}
            onChange={(e) => localPath.setValue(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1">
          <label htmlFor={fieldId("download-url")} className="text-xs text-app-muted-foreground">
            {t(strings.models.addCustom.downloadUrlLabel)}
          </label>
          <Input
            id={fieldId("download-url")}
            data-testid={selectors.models.addCustom.downloadUrl}
            value={downloadUrl.value}
            onChange={(e) => downloadUrl.setValue(e.target.value)}
          />
        </div>
        <FormActions align="start">
          <Button
            data-testid={selectors.models.addCustom.submit}
            type="submit"
            disabled={!id.value.trim() || addMutation.isPending}
            shape="square"
          >
            {addMutation.isPending
              ? t(strings.models.addCustom.submitting)
              : t(strings.models.addCustom.submit)}
          </Button>
        </FormActions>
      </Form>
      {addMutation.isSuccess && (
        <p data-testid={selectors.models.addCustom.success} className="mt-2 text-xs text-app-success">
          {t(strings.models.addCustom.success)}
        </p>
      )}
      {addMutation.error && (
        <p data-testid={selectors.models.addCustom.error} className="mt-2 text-xs text-app-danger">
          {errorMessage(addMutation.error, t)}
        </p>
      )}
    </section>
  );
}
