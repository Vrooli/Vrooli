import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { VoiceManager } from "../features/voices";
import { useEffect, useState } from "react";
import { proseApi } from "../api/prose";

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";

import { selectors } from "../consts/selectors";
import { SurfaceFrame } from "./VariationPage";

export function StylesPage() {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [registry, setRegistry] = useState<Record<string, unknown>>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    proseApi
      .registry()
      .then(setRegistry)
      .catch((err: unknown) =>
        setError(err instanceof Error ? err.message : "Registry unavailable"),
      );
  }, []);
  const transforms = Array.isArray(registry?.transforms)
    ? registry.transforms
    : [];
  return (
    <SurfaceFrame
      eyebrow={t(w.voiceTitle)}
      title={t(w.styleLibrary)}
      description={t(w.voiceIntro)}
      testId={selectors.pages.styles}
      headingId="styles-heading"
      headingTestId={selectors.studio.stylesHeading}
    >
      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>{t(w.selectedVoice)}</CardTitle>
            <CardDescription>{t(w.voiceLibraryHint)}</CardDescription>
          </CardHeader>
          <CardContent>
            {error ? (
              <p role="alert">{error}</p>
            ) : registry ? (
              <VoiceManager />
            ) : (
              <progress />
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{t(w.transformTitle)}</CardTitle>
          </CardHeader>
          <CardContent>
            {transforms.length === 0 ? (
              <p>{t(w.transformEmpty)}</p>
            ) : (
              <ul className="flex flex-col gap-2 text-sm">
                {transforms.map((transform, index) => (
                  <li
                    key={index}
                    className="rounded-control border border-app-border p-3"
                  >
                    {JSON.stringify(transform)}
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>
    </SurfaceFrame>
  );
}
