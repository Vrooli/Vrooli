import { useQuery } from "@tanstack/react-query";
import { getConfigState } from "../api/config";

export const useConnection = () =>
  useQuery({ queryKey: ["config-state"], queryFn: getConfigState });
