import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../api/client";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { selectors } from "../consts/selectors";
import { SurfaceFrame } from "./VariationPage";

export function DeclarationsPage() {
  const { t } = useTranslation();

  const [state, setState] = useState<"idle" | "loading" | "ready" | "error">(
    "idle",
  );
  const [message, setMessage] = useState("");
  const validate = () => {
    setState("loading");
    fetch(
      buildApiUrl("/api/v1/prose/declarations/validate", { baseUrl: API_BASE }),
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ root: "." }),
      },
    )
      .then(async (response) => {
        if (!response.ok) throw new Error(await response.text());
        await response.json();
      })
      .then(() => setState("ready"))
      .catch((error: unknown) => {
        setMessage(
          error instanceof Error
            ? error.message
            : "Unable to validate declarations",
        );
        setState("error");
      });
  };
  useEffect(() => {
    validate();
  }, []);
  return (
    <SurfaceFrame
      eyebrow="Governance"
      title={t(strings.studioTools.declarationRegistry)}
      description="Inspect consumer-owned files. A registered file is authoritative and cannot be overwritten through the API."
      testId={selectors.pages.declarations}
      headingId="declarations-heading"
    >
      <Card>
        <CardHeader>
          <CardTitle>{t(strings.studioTools.fileAuthority)}</CardTitle>
          <CardDescription>
            {t(
              strings.studioTools
                .validationIsCallableDirectlyAndDoesNotInvokeTestG,
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {state === "idle" || state === "loading" ? (
            <p role="status">
              {t(strings.studioTools.checkingDeclarationFiles)}
            </p>
          ) : state === "error" ? (
            <div
              role="alert"
              className="rounded-control border border-app-danger p-4"
            >
              <p className="font-medium">
                {t(strings.studioTools.declarationValidationFailed)}
              </p>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {message}
              </p>
              <Button variant="secondary" onClick={validate}>
                {t(strings.studioTools.retryValidation)}
              </Button>
            </div>
          ) : (
            <div className="flex flex-col gap-3">
              <p role="status" className="font-medium">
                {t(strings.studioTools.declarationScanComplete)}
              </p>
              <p className="text-sm text-app-muted-foreground">
                {t(
                  strings.studioTools
                    .noFilesAreHiddenRegisteredInvalidCollisionAndUnre,
                )}
              </p>
              <Button variant="secondary" onClick={validate}>
                {t(strings.studioTools.reindexFiles)}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </SurfaceFrame>
  );
}
