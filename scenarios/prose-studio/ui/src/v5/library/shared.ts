import { strings } from "../../consts/strings";
import { useQuery } from "@tanstack/react-query";
import { desk, deskKeys, retryDeskRead, type Project, type Status } from "../desk";

export const statuses: Record<Status, string> = {
  unreviewed: "Draft",
  changed: "Changed",
  open: "Open notes",
  pending: "Pending",
  reviewed: "Reviewed",
};
export function useProject(id: string) {
  return useQuery({
    retry: retryDeskRead,
    queryKey: deskKeys.project(id),
    queryFn: () => desk<Project>("/projects/" + encodeURIComponent(id)),
    enabled: !!id,
  });
}
export const piecePath = (id: string, view = "write") =>
  "/pieces/" + encodeURIComponent(id) + "/" + view;
export const managePath = (id: string) => "/projects/" + encodeURIComponent(id);

export const statusLabels = {
  unreviewed: strings.studioShelf.draft,
  changed: strings.studioShelf.changed,
  open: strings.studioShelf.opennotes,
  pending: strings.studioShelf.pending,
  reviewed: strings.studioShelf.reviewed,
};
