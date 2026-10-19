import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useMemo,
} from "react";
import { useLocation, useNavigate } from "react-router-dom";
import {
  apiClient,
  type CurrentPersonResponse,
  type Role,
  toApiRequestError,
} from "../api/client";
import { canManagePeople } from "./roles";

export const AUTH_ME_QUERY_KEY = ["auth", "me"] as const;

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
  const location = useLocation();

  const { data: person = null, isPending } = useQuery({
    queryKey: AUTH_ME_QUERY_KEY,
    queryFn: async (): Promise<CurrentPersonResponse | null> => {
      const res = await apiClient.GET("/api/v1/persons/me");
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
      return res.data;
    },
    retry: false,
  });

  const applyAuthenticatedPerson = useCallback(
    async (
      nextPerson: CurrentPersonResponse,
    ): Promise<CurrentPersonResponse> => {
      queryClient.setQueryData(AUTH_ME_QUERY_KEY, nextPerson);
      await queryClient.invalidateQueries({
        predicate: (query) => query.queryKey[0] !== AUTH_ME_QUERY_KEY[0],
      });
      return nextPerson;
    },
    [queryClient],
  );

  const loginWithGoogle = useCallback(
    async (
      credential: string,
      gCsrfToken: string,
      force = false,
    ): Promise<CurrentPersonResponse> => {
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
      return applyAuthenticatedPerson(res.data);
    },
    [applyAuthenticatedPerson],
  );

  const loginWithPassword = useCallback(
    async (
      email: string,
      password: string,
      force = false,
    ): Promise<CurrentPersonResponse> => {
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
      return applyAuthenticatedPerson(res.data);
    },
    [applyAuthenticatedPerson],
  );

  const switchRole = useCallback(
    async (role: Role): Promise<CurrentPersonResponse> => {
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
      queryClient.setQueryData(AUTH_ME_QUERY_KEY, res.data);
      await queryClient.invalidateQueries();
      if (
        location.pathname.startsWith("/manage/people") &&
        !canManagePeople(res.data.active_role)
      ) {
        navigate("/", { replace: true });
      }
      return res.data;
    },
    [location.pathname, navigate, queryClient],
  );

  const logout = useCallback(async (): Promise<void> => {
    try {
      await apiClient.POST("/api/v1/auth/logout");
    } finally {
      queryClient.clear();
      queryClient.setQueryData(AUTH_ME_QUERY_KEY, null);
      navigate("/login", { replace: true });
    }
  }, [navigate, queryClient]);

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
