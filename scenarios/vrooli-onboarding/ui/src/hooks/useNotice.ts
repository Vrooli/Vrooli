import { createContext, useContext } from "react";

export interface Notice {
  text: string;
  undo?: () => void;
  /** A place here, or a whole address elsewhere. */
  link?: { label: string; path?: string; href?: string; /** It is one of our own pages, so this window goes there. */ ours?: boolean };
}

export const NoticeContext = createContext<((notice: Notice) => void) | undefined>(undefined);

export function useNotice(): (notice: Notice) => void {
  const say = useContext(NoticeContext);
  if (!say) throw new Error("useNotice needs a NoticeProvider above it");
  return say;
}
