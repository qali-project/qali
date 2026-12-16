import { useInfiniteQuery } from "@tanstack/react-query";
import type { RepositoryPath } from "./repository";

export function usePages<T>(
  path: RepositoryPath,
  key: string,
  load: (cursor?: string) => Promise<{ data?: { items: T[]; nextCursor: string | null } }>,
  enabled = true,
) {
  const query = useInfiniteQuery({
    queryKey: ["planning", path, key],
    enabled,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: { items: T[]; nextCursor: string | null }) =>
      last.nextCursor ?? undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await load(pageParam);
      if (!data) throw new Error("List unavailable");
      return data;
    },
  });
  return {
    items: query.data?.pages.flatMap((p) => p.items) ?? [],
    status: !enabled ? null : query.isPending ? (
      <p role="status">Loading {key}…</p>
    ) : query.isError ? (
      <p role="alert">
        Could not load {key}. <button onClick={() => void query.refetch()}>Retry</button>
      </p>
    ) : query.hasNextPage ? (
      <button
        className="secondary"
        disabled={query.isFetchingNextPage}
        onClick={() => void query.fetchNextPage()}
      >
        More {key}
      </button>
    ) : null,
  };
}
