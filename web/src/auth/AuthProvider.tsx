import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
} from "react";
import { useNavigate } from "react-router-dom";
import { useSelectionBasketStore } from "@/stores/useSelectionBasketStore";
import {
  apiClient,
  type CurrentPersonResponse,
  type Role,
  resetSessionExpiredLatch,
  SESSION_EXPIRED_EVENT,
  toApiRequestError,
} from "../api/client";
import { clearElearnSessionStorage } from "../lib/sessionStorage";
import { disableGoogleAutoSelect } from "./googleIdentity";
import { canManageAcademic } from "./roles";

const AUTH_ME_QUERY_KEY = ["auth", "me"] as const;

interface AuthContextValue {
  person: CurrentPersonResponse | null;
  isLoading: boolean;
  isAuthenticated: boolean;
  loginWithGoogle: (
    credential: string,
    gCsrfToken: string,
    force?: boolean,
  ) => Promise<CurrentPersonResponse>;
  loginWithPassword: (
    email: string,
    password: string,
    force?: boolean,
  ) => Promise<CurrentPersonResponse>;
  switchRole: (role: Role) => Promise<CurrentPersonResponse>;
  logout: () => Promise<void>;
  refreshPerson: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

/** Root session provider backed by GET /api/v1/persons/me via React Query. */
export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const prevPersonIdRef = useRef<string | null>(null);

  const { data: person = null, isPending } = useQuery({
    queryKey: AUTH_ME_QUERY_KEY,
    queryFn: async ({ signal }): Promise<CurrentPersonResponse | null> => {
      const res = await apiClient.GET("/api/v1/persons/me", { signal });
      if (res.response.status === 401) {
        return null;
      }
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load current session",
        );
      }
      if (
        prevPersonIdRef.current !== null &&
        prevPersonIdRef.current !== res.data.id
      ) {
        clearElearnSessionStorage();
      }
      prevPersonIdRef.current = res.data.id;
      return res.data;
    },
    retry: false,
  });

  const applyAuthenticatedPerson = useCallback(
    (nextPerson: CurrentPersonResponse): CurrentPersonResponse => {
      if (
        prevPersonIdRef.current !== null &&
        prevPersonIdRef.current !== nextPerson.id
      ) {
        clearElearnSessionStorage();
      }
      prevPersonIdRef.current = nextPerson.id;
      queryClient.setQueryData(AUTH_ME_QUERY_KEY, nextPerson);
      queryClient.removeQueries({
        predicate: (query) => query.queryKey[0] !== AUTH_ME_QUERY_KEY[0],
      });
      return nextPerson;
    },
    [queryClient],
  );

  const clearLocalSession = useCallback(() => {
    prevPersonIdRef.current = null;
    useSelectionBasketStore.getState().clear();
    useSelectionBasketStore.getState().setOwner(null);
    clearElearnSessionStorage();
    disableGoogleAutoSelect();
    queryClient.clear();
    queryClient.setQueryData(AUTH_ME_QUERY_KEY, null);
  }, [queryClient]);

  useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }
    const handleSessionExpired = () => {
      resetSessionExpiredLatch();
      clearLocalSession();
      if (window.location.pathname !== "/login") {
        void navigate("/login?reason=session_expired", { replace: true });
      }
    };
    window.addEventListener(SESSION_EXPIRED_EVENT, handleSessionExpired);
    return () => {
      window.removeEventListener(SESSION_EXPIRED_EVENT, handleSessionExpired);
    };
  }, [clearLocalSession, navigate]);

  const googleLoginMutation = useMutation({
    mutationFn: async ({
      credential,
      gCsrfToken,
      force,
    }: {
      credential: string;
      gCsrfToken: string;
      force: boolean;
    }): Promise<CurrentPersonResponse> => {
      const res = await apiClient.POST("/api/v1/auth/google", {
        body: {
          credential,
          g_csrf_token: gCsrfToken,
          force,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to sign in with Google",
        );
      }
      resetSessionExpiredLatch();
      return applyAuthenticatedPerson(res.data);
    },
  });

  const passwordLoginMutation = useMutation({
    mutationFn: async ({
      email,
      password,
      force,
    }: {
      email: string;
      password: string;
      force: boolean;
    }): Promise<CurrentPersonResponse> => {
      const res = await apiClient.POST("/api/v1/auth/login", {
        body: {
          email,
          password,
          force,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to sign in",
        );
      }
      resetSessionExpiredLatch();
      return applyAuthenticatedPerson(res.data);
    },
  });

  const switchRoleMutation = useMutation({
    mutationFn: async (role: Role): Promise<CurrentPersonResponse> => {
      const res = await apiClient.POST("/api/v1/auth/switch-context", {
        body: { role },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to switch role",
        );
      }
      if (!canManageAcademic(res.data.active_role)) {
        useSelectionBasketStore.getState().clear();
      }
      return applyAuthenticatedPerson(res.data);
    },
  });

  const logoutMutation = useMutation({
    mutationFn: async (): Promise<void> => {
      await apiClient.POST("/api/v1/auth/logout");
    },
    onSettled: () => {
      clearLocalSession();
      void navigate("/login", { replace: true });
    },
  });

  const { mutateAsync: mutateGoogleLogin } = googleLoginMutation;
  const { mutateAsync: mutatePasswordLogin } = passwordLoginMutation;
  const { mutateAsync: mutateSwitchRole } = switchRoleMutation;
  const { mutateAsync: mutateLogout } = logoutMutation;

  const loginWithGoogle = useCallback(
    async (
      credential: string,
      gCsrfToken: string,
      force = false,
    ): Promise<CurrentPersonResponse> =>
      mutateGoogleLogin({ credential, gCsrfToken, force }),
    [mutateGoogleLogin],
  );

  const loginWithPassword = useCallback(
    async (
      email: string,
      password: string,
      force = false,
    ): Promise<CurrentPersonResponse> =>
      mutatePasswordLogin({ email, password, force }),
    [mutatePasswordLogin],
  );

  const switchRole = useCallback(
    async (role: Role): Promise<CurrentPersonResponse> =>
      mutateSwitchRole(role),
    [mutateSwitchRole],
  );

  const logout = useCallback(async (): Promise<void> => {
    try {
      await mutateLogout();
    } catch {
      // onSettled clears local session and navigates to /login even if logout POST fails.
    }
  }, [mutateLogout]);

  const refreshPerson = useCallback(async (): Promise<void> => {
    await queryClient.invalidateQueries({ queryKey: AUTH_ME_QUERY_KEY });
  }, [queryClient]);

  const value = useMemo<AuthContextValue>(
    () => ({
      person,
      isLoading: isPending,
      isAuthenticated: person !== null,
      loginWithGoogle,
      loginWithPassword,
      switchRole,
      logout,
      refreshPerson,
    }),
    [
      person,
      isPending,
      loginWithGoogle,
      loginWithPassword,
      switchRole,
      logout,
      refreshPerson,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/** Accesses the single root AuthProvider state and session actions. */
export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used inside AuthProvider");
  }
  return ctx;
}

/** Reads authenticated person ID if inside AuthProvider, or null for standalone unit renders. */
export function useOptionalPersonId(): string | null {
  return useContext(AuthContext)?.person?.id ?? null;
}
