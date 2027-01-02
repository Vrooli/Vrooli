import { create } from "zustand";
import { completeWebAuthCallback, getAccessToken, signOut as signOutAuth, startSignIn, type SignInPurpose } from "../lib/auth";
import { logActionFailure, type ErrorInfo } from "../lib/errors";
import { deleteSubscriptionSession } from "../api/monetization";

interface AuthState {
  accessToken: string | null;
  loading: boolean;
  error: ErrorInfo | null;
  initialize: () => Promise<void>;
  /** `purpose` tells the account site why the person is signing in. */
  signIn: (purpose?: SignInPurpose) => Promise<ErrorInfo | null>;
  signOut: () => Promise<ErrorInfo | null>;
}

export const useAuthStore = create<AuthState>((set) => ({
  accessToken: null,
  loading: true,
  error: null,
  initialize: async () => {
    try {
      await completeWebAuthCallback();
      const sync = async (event?: { event: string }) => {
        const accessToken = await getAccessToken();
        set({
          accessToken,
          loading: false,
          error: event?.event === "session-expired"
            ? { message: "Subscription session expired", code: "session_expired", category: "authorization", retry: false }
            : null,
        });
      };
      if (window.desktop?.auth?.onAuthChanged) {
        window.desktop.auth.onAuthChanged((event) => {
          void sync(event).catch((error: unknown) => {
            set({ loading: false, error: logActionFailure("auth.refresh", error) });
          });
        });
      }
      await sync();
    } catch (error) {
      set({ loading: false, error: logActionFailure("auth.initialize", error) });
    }
  },
  signIn: async (purpose?: SignInPurpose) => {
    set({ loading: true, error: null });
    try {
      await startSignIn(purpose ? { purpose } : {});
      set({ loading: false });
      return null;
    } catch (error) {
      const info = logActionFailure("auth.sign_in", error);
      set({ loading: false, error: info });
      return info;
    }
  },
  signOut: async () => {
    set({ loading: true, error: null });
    const desktopAuth = Boolean(window.desktop?.auth);
    try {
      await signOutAuth();
      set({ accessToken: null });
      if (desktopAuth) await deleteSubscriptionSession();
      set({ loading: false });
      return null;
    } catch (error) {
      const info = logActionFailure("auth.sign_out", error);
      set({ ...(desktopAuth ? {} : { accessToken: null }), loading: false, error: info });
      return info;
    }
  },
}));
