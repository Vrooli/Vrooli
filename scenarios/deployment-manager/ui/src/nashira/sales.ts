import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";
export interface Checkout {
  app: string;
  shop: "website";
  started: number;
  paid: number;
}
export type Sale = {
  app: string;
  shop: string;
  currency: string;
  orders: number;
  gross: number;
  fees?: number;
  matched: number;
  live: boolean;
};
type Offer = {
  name: string;
  apps: string[];
  amount: number;
  currency: string;
  interval: string;
};
type Activity = { app: string; downloads: number; updates: number };
type Report = {
  checkouts?: Checkout[];
  activity?: Activity[] | null;
  offers?: Offer[] | null;
  month: string;
  sales: Sale[];
  unassigned: number;
};
export function useSales(month: string) {
  return useQuery({
    queryKey: ["shop-sales", month],
    queryFn: () =>
      request<Report>("business/money?month=" + encodeURIComponent(month)),
    enabled: !!month,
    staleTime: 30000,
    refetchInterval: 45000,
    retry: false,
  });
}
