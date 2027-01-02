import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useState } from "react";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { proseApi, type StudioDocument } from "../api/prose";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { selectors } from "../consts/selectors";
import { SurfaceFrame } from "./VariationPage";

export function DocumentPage() {
  const { t } = useTranslation();

  const [title, setTitle] = useState("");
  const [profile, setProfile] = useState("prose-studio/human-voice");
  const [document, setDocument] = useState<StudioDocument>();
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const createDocument = async () => {
    setLoading(true);
    setError(undefined);
    try {
      const result = await proseApi.createDocument(title, profile);
      setDocument(result.document);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Document creation failed");
    } finally {
      setLoading(false);
    }
  };
  const assemble = async () => {
    if (!document?.id) return;
    setLoading(true);
    try {
      const result = await proseApi.assemble(document.id);
      setDocument(result.document);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Assembly failed");
    } finally {
      setLoading(false);
    }
  };
  const createReason = loading
    ? t(strings.studioTools.documentCreationOrAssemblyRunning)
    : !title.trim()
      ? t(strings.studioTools.enterTitleBeforeCreatingDocument)
      : undefined;
  const outline = document?.outline ?? [];
  return (
    <SurfaceFrame
      eyebrow="Composition"
      title={t(strings.studioTools.documentWorkspace)}
      description="Converge an outline and each section independently, with bounded feed-forward context."
      testId={selectors.pages.document}
      headingId="document-heading"
    >
      <div className="grid gap-4 rounded-control border border-app-border p-4 md:grid-cols-[1fr_1fr_auto]">
        <label className="text-sm">
          {t(strings.studioTools.title)}
          <Input
            data-testid={selectors.studio.documentTitle}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder={t(strings.studioTools.aShippedSubject)}
          />
        </label>
        <label className="text-sm">
          {t(strings.studioTools.profile)}
          <Input
            value={profile}
            onChange={(event) => setProfile(event.target.value)}
          />
        </label>
        <Button
          disabled={loading || !title.trim()}
          onClick={() => void createDocument()}
          title={createReason}
        >
          {t(strings.studioTools.createDocument)}
        </Button>
      </div>
      {createReason && (
        <p className="text-sm text-app-muted-foreground">{createReason}</p>
      )}
      {error && (
        <p
          role="alert"
          className="rounded-control border border-app-danger p-4"
        >
          {error}
        </p>
      )}
      <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
        <Card>
          <CardHeader>
            <CardTitle>{t(strings.studioTools.outlineRail)}</CardTitle>
            <CardDescription>
              {t(strings.studioTools.generatedSectionsAndTargetLengths)}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {outline.length === 0 ? (
              <p className="text-sm text-app-muted-foreground">
                {t(strings.studioTools.createADocumentToGenerateATypedOutline)}
              </p>
            ) : (
              <ol className="flex flex-col gap-3 text-sm">
                {outline.map((section, index) => (
                  <li
                    key={`${section.intent}-${index}`}
                    className="rounded-control border border-app-border p-3"
                  >
                    <span className="font-medium">
                      {index + 1}. {section.intent}
                    </span>
                    <span className="block text-xs text-app-muted-foreground">
                      {section.target_words} {t(strings.studioTools.words)}{" "}
                      {section.summary}
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{t(strings.studioTools.documentOutput)}</CardTitle>
            <CardDescription>
              {t(
                strings.studioTools
                  .committedSectionsRemainDurableContextIsBoundedAnd,
              )}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {!document ? (
              <EmptyState
                title={t(strings.studioTools.noDocumentSelected)}
                description="Create a document to start the outline and section sessions."
                action={
                  <a
                    className="inline-flex min-h-11 items-center justify-center rounded-control bg-app-primary px-3 py-2 text-sm font-medium text-app-primary-foreground"
                    href="/variation"
                  >
                    {t(strings.studioTools.openVariationBoard)}
                  </a>
                }
              />
            ) : document.assembled_text ? (
              <>
                <p className="whitespace-pre-wrap">{document.assembled_text}</p>
                <Button
                  className="mt-4"
                  onClick={() => void assemble()}
                  disabled={loading}
                  title={
                    loading
                      ? t(strings.studioTools.assemblyIsRunning)
                      : undefined
                  }
                >
                  {t(strings.studioTools.reAssemble)}
                </Button>
                {loading && (
                  <p role="status">
                    {t(strings.studioTools.assemblyIsRunning)}
                  </p>
                )}
              </>
            ) : (
              <EmptyState
                title={t(strings.studioTools.noAssembledDocumentYet)}
                description="The outline is being composed; assemble after sections commit."
                action={
                  <>
                    <Button
                      onClick={() => void assemble()}
                      disabled={loading}
                      title={
                        loading
                          ? t(strings.studioTools.assemblyIsRunning)
                          : undefined
                      }
                    >
                      {t(strings.studioTools.assemble)}
                    </Button>
                    {loading && (
                      <p role="status">
                        {t(strings.studioTools.assemblyIsRunning)}
                      </p>
                    )}
                  </>
                }
              />
            )}
          </CardContent>
        </Card>
      </div>
    </SurfaceFrame>
  );
}
