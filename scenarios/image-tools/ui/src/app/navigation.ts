import { useCallback } from "react";
import { useLocation, useNavigate, type NavigateOptions, type To } from "react-router-dom";
import { useWorkspace } from "./workspace";
import type { Scale } from "../photos/layout";

export interface ReturnPoint {
  libraryId: string;
  guest: boolean;
  from: string;
  viewer?: boolean;
  at?: number;
  scale?: Scale;
  focusId?: string;
  filters?: Record<string, string>;
}

export function useReturnPoint() {
  const { libraryId, guest } = useWorkspace();
  const { state } = useLocation() as { state: { gallery?: ReturnPoint } | null };
  const point = state?.gallery;
  // History can outlive an owner change or a switch to guest view.
  return point?.libraryId === libraryId && point.guest === guest ? point : undefined;
}

export function useGo() {
  const navigate = useNavigate();
  return useCallback(
    (to: To, options?: NavigateOptions) => {
      void navigate(to, options);
    },
    [navigate],
  );
}
