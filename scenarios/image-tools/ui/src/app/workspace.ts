import { createContext, useContext } from "react";

export interface SendSource {
  ref: string;
  url: string;
  width: number;
  height: number;
  name: string;
}

export interface Workspace {
  libraryId: string;
  selectLibrary?: (id: string) => void;
  phone: boolean;
  expert: boolean;
  setExpert: (enabled: boolean) => void;
  guest: boolean;
  quickActions?: () => void;
  changeGuest: () => void;
  notify: (message: string, undo?: () => unknown) => void;
  bringIn: () => void;
  sendOut: (source: SendSource) => void;
}

export const WorkspaceContext = createContext<Workspace | null>(null);
export function useWorkspace() {
  const workspace = useContext(WorkspaceContext);
  if (!workspace) throw new Error("A library must be open to use this view");
  return workspace;
}
