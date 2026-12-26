import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { ExperienceSurface } from "@vrooli/react-component-library/ExperienceSurface/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { projectConflict, projectsClient } from "../../api/projects";
import { SourceMediaPanel } from "./SourceMediaPanel";
import { ShotWorkspace } from "./ShotWorkspace";
import { GeometryCreationPanel } from "./GeometryCreationPanel";
import { PhotographicScenePanel } from "./PhotographicScenePanel";

export function ProjectDetailPage() {
  const { projectId = "" } = useParams();
  return <ProjectDetailEditor key={projectId} projectId={projectId} />;
}

function ProjectDetailEditor({ projectId }: { projectId: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const nameStore = useMemo(() => createFormStore({ initialValues: { name: "" } }), []);
  const nameField = useFormStore(nameStore, "name");
  const [baseRevision, setBaseRevision] = useState<bigint>();
  const query = useQuery({ queryKey: ["project", projectId], queryFn: () => projectsClient.getProject({ id: projectId }), enabled: Boolean(projectId) });
  const project = query.data?.project;
  useEffect(() => {
    if (!project) return;
    if (baseRevision === undefined) setBaseRevision(project.revision);
    if (!nameField.dirty) nameStore.reset({ name: project.name });
  }, [project, baseRevision, nameField.dirty, nameStore]);
  const rename = useMutation({
    mutationFn: (name: string) => projectsClient.renameProject({ id: projectId, name, expectedRevision: baseRevision ?? 0n }),
    onSuccess: async (response) => {
      if (response.project) nameStore.reset({ name: response.project.name });
      if (response.project) {
        setBaseRevision(response.project.revision);
        queryClient.setQueryData(["project", projectId], response);
      }
      await queryClient.invalidateQueries({ queryKey: ["project", projectId] });
      await queryClient.invalidateQueries({ queryKey: ["projects"] });
    },
  });
  const conflict = projectConflict(rename.error);
  async function reloadProject(rebaseRevision = false) {
    const result = await query.refetch();
    if (rebaseRevision && result.data?.project) setBaseRevision(result.data.project.revision);
  }
  const status = query.isLoading ? t(strings.project.loading) : query.error ? errorMessage(query.error, t) : undefined;
  return <section data-testid={selectors.pages.project} className="flex flex-col gap-space-md">
    <ExperienceSurface surfaceId="project-detail" state={query.isLoading ? "loading" : query.error ? "error" : "ready"} statusMessage={status}>
      {query.isLoading && <p data-testid={selectors.projects.loading} role="status">{t(strings.project.loading)}</p>}
      {query.error && <>
        <p data-testid={selectors.projects.error} role="alert">{errorMessage(query.error, t)}</p>
        {!(rename.error && conflict) && <Button data-testid={selectors.projects.reloadButton} variant="outline" disabled={query.isFetching} onClick={() => void reloadProject()}>{t(strings.project.reload)}</Button>}
      </>}
      {project && <header className="project-detail__breadcrumb">
        <Link to="/">{t(strings.project.back)}</Link><span aria-hidden="true">/</span><h1>{project.name}</h1>
      </header>}
      {project && <ShotWorkspace projectId={projectId} />}
      {project && <GeometryCreationPanel projectId={projectId} />}
      {project && <PhotographicScenePanel projectId={projectId} />}
      {project && <details className="project-detail__management">
          <summary>{t(strings.project.editName)} · {t(strings.project.revision, { revision: project.revision.toString() })}</summary>
          <div className="pb-space-sm">
          <RclForm
            store={nameStore}
            onSubmit={async ({ name }: { name: string }) => { await rename.mutateAsync(name.trim()); }}
            footer={<Button className="min-h-11" data-testid={selectors.projects.renameButton} type="submit" disabled={rename.isPending || baseRevision === undefined || !nameField.value.trim()}>{t(strings.project.rename)}</Button>}
          >
            <label className="flex min-w-56 flex-1 flex-col gap-1 text-sm font-medium">{t(strings.project.nameLabel)}<RclInput data-testid={selectors.projects.renameInput} className="min-h-11 rounded-control border border-app-border bg-app-surface px-3 py-2 text-base text-app-foreground" value={nameField.value} onChange={(event) => nameField.setValue(event.target.value)} disabled={rename.isPending} required /></label>
          </RclForm>
          {rename.error && (conflict ? <div data-testid={selectors.projects.conflict} role="alert" className="rounded-panel border border-app-warning/40 bg-app-warning/10 p-space-sm text-sm"><p>{t(strings.project.conflict)}</p><Button data-testid={selectors.projects.reloadButton} variant="outline" className="mt-2 min-h-11" onClick={() => { void reloadProject(true); }}>{t(strings.project.reload)}</Button></div> : <p data-testid={selectors.projects.error} role="alert">{errorMessage(rename.error, t) || t(strings.project.renameError)}</p>)}
          </div>
        </details>}
      {project && <details className="shot-source-intake"><summary>{t(strings.media.title)}</summary><SourceMediaPanel projectId={projectId} /></details>}
    </ExperienceSurface>
  </section>;
}
