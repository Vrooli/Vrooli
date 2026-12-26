import { useCallback } from "react";
import { useLocation, useNavigate, type NavigateOptions, type To } from "react-router-dom";
import type { Scale } from "../photos/layout";

interface ReturnPoint {
  from?: string;
  at?: number;
  scale?: Scale;
  focusId?: string;
  filters?: Record<string, string>;
}

export function useReturnPoint() {
  const { state } = useLocation() as { state: ReturnPoint | null };
  return state;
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
