import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { stubServer, stubSession } from "../../test/stubServer";
import { AuthProvider, useAuth } from "./AuthContext";

function AccountSwitch() {
  const { session, signedOut, signedIn, loading } = useAuth();
  const cache = useQueryClient();
  if (loading) return null;
  const next = stubSession("active", "new-token");
  next.user.id = "0199f0c2-1111-7000-8000-000000000002";
  return (
    <>
      <button
        onClick={() => {
          cache.setQueryData(["projects", "shared"], "private data");
          signedOut();
        }}
      >
        Leave
      </button>
      <button onClick={() => signedIn(next)}>Enter</button>
      <span>{session?.user.id ?? "anonymous"}</span>
      <span>{cache.getQueryData<string>(["projects", "shared"])}</span>
    </>
  );
}

it("isolates private data across sessions in one tab", async () => {
  const { client } = stubServer({
    "GET /api/v1/setup": () => ({ status: 200, body: { bootstrapRequired: false } }),
    "GET /api/v1/auth/session": () => ({ status: 200, body: stubSession("active") }),
  });
  const user = userEvent.setup();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AuthProvider client={client}>
        <AccountSwitch />
      </AuthProvider>
    </QueryClientProvider>,
  );
  await user.click(await screen.findByText("Leave"));
  await screen.findByText("anonymous");
  await user.click(screen.getByText("Enter"));
  await screen.findByText("0199f0c2-1111-7000-8000-000000000002");
  expect(screen.queryByText("private data")).toBeNull();
});

it("discards pending private queries when the server expires the session", async () => {
  let expired = false;
  const { client } = stubServer({
    "GET /api/v1/setup": () => ({ status: 200, body: { bootstrapRequired: false } }),
    "GET /api/v1/auth/session": () =>
      expired ? { status: 401 } : { status: 200, body: stubSession("active") },
  });
  const authQueries = new QueryClient();
  const cancelled = vi.fn();
  function PendingQuery() {
    const { session } = useAuth();
    const cache = useQueryClient();
    if (!session) return <span>Signed out</span>;
    return (
      <button
        onClick={() =>
          void cache.prefetchQuery({
            queryKey: ["projects", "shared"],
            queryFn: ({ signal }) =>
              new Promise<string>((resolve) => {
                signal.addEventListener("abort", () => {
                  cancelled();
                  resolve("late response");
                });
              }),
          })
        }
      >
        Load
      </button>
    );
  }
  render(
    <QueryClientProvider client={authQueries}>
      <AuthProvider client={client}>
        <PendingQuery />
      </AuthProvider>
    </QueryClientProvider>,
  );
  await userEvent.setup().click(await screen.findByText("Load"));
  expired = true;
  await act(() => authQueries.invalidateQueries({ queryKey: ["session"] }));
  await screen.findByText("Signed out");
  expect(cancelled).toHaveBeenCalledOnce();
});
