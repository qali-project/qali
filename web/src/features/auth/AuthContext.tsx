import { QueryClient, QueryClientProvider, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";

import type { ApiClient, Session } from "../../api/client";

type Auth = {
  client: ApiClient;
  loading: boolean;
  failed: boolean;
  setupRequired: boolean;
  session: Session | null;
  /** Store a session returned by the server (login, MFA, setup). */
  signedIn: (session: Session) => void;
  signedOut: () => void;
};

const AuthContext = createContext<Auth | null>(null);

export function AuthProvider({ client, children }: { client: ApiClient; children: ReactNode }) {
  const queries = useQueryClient();
  const setup = useQuery({
    queryKey: ["setup"],
    queryFn: async () => {
      const { data, error } = await client.GET("/api/v1/setup");
      if (error !== undefined || data === undefined) throw new Error("setup status unavailable");
      return data.bootstrapRequired;
    },
  });
  const session = useQuery({
    queryKey: ["session"],
    enabled: setup.data === false,
    queryFn: async ({ signal }) => {
      const { data, response } = await client.GET("/api/v1/auth/session", { signal });
      signal.throwIfAborted();
      if (response.status === 401) {
        client.setCsrfToken(undefined);
        return null;
      }
      if (data === undefined) throw new Error("session unavailable");
      client.setCsrfToken(data.csrfToken);
      return data;
    },
  });

  const signedIn = useCallback(
    (s: Session) => {
      void queries.cancelQueries({ queryKey: ["session"] });
      client.setCsrfToken(s.csrfToken);
      queries.setQueryData(["setup"], false);
      queries.setQueryData(["session"], s);
    },
    [client, queries],
  );
  const signedOut = useCallback(() => {
    void queries.cancelQueries({ queryKey: ["session"] });
    client.setCsrfToken(undefined);
    queries.setQueryData(["session"], null);
  }, [client, queries]);

  const value = useMemo<Auth>(
    () => ({
      client,
      loading: setup.isPending || (setup.data === false && session.isPending),
      failed: setup.isError || session.isError,
      setupRequired: setup.data === true,
      session: session.data ?? null,
      signedIn,
      signedOut,
    }),
    [
      client,
      setup.isPending,
      setup.isError,
      setup.data,
      session.isPending,
      session.isError,
      session.data,
      signedIn,
      signedOut,
    ],
  );
  return (
    <AuthContext.Provider value={value}>
      <PrivateQueries key={value.session?.user.id ?? "anonymous"}>{children}</PrivateQueries>
    </AuthContext.Provider>
  );
}

// Keep setup and session queries outside the account-specific cache.
function PrivateQueries({ children }: { children: ReactNode }) {
  const [cache] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  );
  useEffect(() => () => cache.clear(), [cache]);
  return <QueryClientProvider client={cache}>{children}</QueryClientProvider>;
}

export function useAuth(): Auth {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error("useAuth outside AuthProvider");
  return auth;
}
