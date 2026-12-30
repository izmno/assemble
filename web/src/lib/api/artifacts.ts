import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, csrfHeader } from "./client";
import { ApiError, toApiError } from "./errors";
import { itemsQueryKey } from "./items";
import type {
  Artifact,
  ArtifactSummaryList,
  ArtifactTypeList,
  ArtifactVersion,
  Item,
} from "./types";

export function itemQueryKey(itemId: string) {
  return ["items", itemId] as const;
}

export function artifactsQueryKey(itemId: string) {
  return ["items", itemId, "artifacts"] as const;
}

export function artifactQueryKey(
  itemId: string,
  stationId: string,
  version: number,
) {
  return ["items", itemId, "artifacts", stationId, version] as const;
}

export async function getItem(itemId: string): Promise<Item> {
  const { data, error, response } = await api.GET("/api/items/{itemId}", {
    params: { path: { itemId } },
  });
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useItem(itemId: string) {
  return useQuery({
    queryKey: itemQueryKey(itemId),
    queryFn: () => getItem(itemId),
    retry: false,
    enabled: itemId !== "",
  });
}

// Reads the item already loaded for the page. It does not fetch again on
// mount, so a second subscriber cannot add another GET.
export function useCachedItem(itemId: string) {
  return useQuery({
    queryKey: itemQueryKey(itemId),
    queryFn: () => getItem(itemId),
    retry: false,
    refetchOnMount: false,
  });
}

// The path may be an item id or a number. GET accepts either. The id is
// stored under the item cache key. The number lookup is disabled once that
// id is known, so a later refetch or live update reads the item by id.
export function useResolvedItem(key: string) {
  const queryClient = useQueryClient();
  const cached = queryClient.getQueryData<Item>(itemQueryKey(key));
  const resolvedId =
    cached != null && cached.id !== key ? cached.id : undefined;
  const lookup = useQuery({
    queryKey: itemQueryKey(key),
    queryFn: async () => {
      const item = await getItem(key);
      if (item.id !== key)
        queryClient.setQueryData(itemQueryKey(item.id), item);
      return item;
    },
    enabled: resolvedId == null,
    retry: false,
  });
  const id = resolvedId ?? lookup.data?.id;
  const byNumber = typeof id === "string" && id !== key;
  const canonical = useQuery({
    queryKey: byNumber ? itemQueryKey(id) : ["item-route", key],
    queryFn: () => getItem(id ?? key),
    enabled: byNumber,
    retry: false,
    initialData: () =>
      byNumber ? queryClient.getQueryData<Item>(itemQueryKey(id)) : undefined,
    initialDataUpdatedAt: () => {
      if (!byNumber) return undefined;
      return (
        queryClient.getQueryState(itemQueryKey(id))?.dataUpdatedAt ?? Date.now()
      );
    },
  });
  if (byNumber && (canonical.data || canonical.isError)) return canonical;
  return lookup;
}

export async function listArtifacts(
  itemId: string,
): Promise<ArtifactSummaryList> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/artifacts",
    { params: { path: { itemId } } },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useArtifacts(itemId: string) {
  return useQuery({
    queryKey: artifactsQueryKey(itemId),
    queryFn: () => listArtifacts(itemId),
    retry: false,
  });
}

export async function getArtifact(
  itemId: string,
  stationId: string,
  version: number,
): Promise<Artifact> {
  const { data, error, response } = await api.GET(
    "/api/items/{itemId}/artifacts/{version}",
    {
      params: {
        path: { itemId, version },
        query: { stationId },
      },
    },
  );
  if (!response.ok || !data) throw toApiError(response.status, error);
  return data;
}

export function useArtifact(
  itemId: string,
  stationId: string | null,
  version: number | null,
) {
  return useQuery({
    queryKey: artifactQueryKey(itemId, stationId ?? "", version ?? 0),
    queryFn: () => getArtifact(itemId, stationId ?? "", version ?? 0),
    retry: false,
    enabled: Boolean(stationId) && version != null && version > 0,
  });
}

export type SubmitArtifactInput =
  | {
      content: string;
      note: string | null;
    }
  | {
      artifactId: string;
      artifactVersion: number;
      note: string | null;
    };

export async function listArtifactTypes(): Promise<ArtifactTypeList> {
  try {
    const { data, error, response } = await api.GET("/api/artifact-types");
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not submit the artifact. Check your connection and try again.",
    );
  }
}

export async function createStoredArtifact(input: {
  content: string;
  typeId: string;
}): Promise<ArtifactVersion> {
  try {
    const { data, error, response } = await api.POST("/api/artifacts", {
      params: { header: csrfHeader },
      body: { content: input.content, typeId: input.typeId },
    });
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not submit the artifact. Check your connection and try again.",
    );
  }
}

export async function htmlArtifactTypeId(): Promise<string> {
  const listed = await listArtifactTypes();
  const html =
    listed.types.find((row) => row.kind === "html" && row.createdBy == null) ??
    listed.types.find((row) => row.kind === "html");
  if (!html) {
    throw new ApiError(
      404,
      "not_found",
      "The HTML artifact type is not available.",
    );
  }
  return html.id;
}

export function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException && error.name === "AbortError") ||
    (error instanceof Error && error.name === "AbortError")
  );
}

export async function createPdfArtifact(
  file: Blob,
  signal?: AbortSignal,
): Promise<ArtifactVersion> {
  try {
    const response = await fetch("/api/artifacts", {
      method: "POST",
      credentials: "include",
      headers: {
        ...csrfHeader,
        "Content-Type": "application/pdf",
      },
      body: file,
      signal,
    });
    let payload: unknown;
    try {
      payload = await response.json();
    } catch {
      payload = undefined;
    }
    if (!response.ok) throw toApiError(response.status, payload);
    return payload as ArtifactVersion;
  } catch (err) {
    if (err instanceof ApiError || isAbortError(err) || signal?.aborted) {
      throw err;
    }
    throw new ApiError(
      0,
      "network",
      "Could not submit the artifact. Check your connection and try again.",
    );
  }
}

export async function submitArtifact(
  itemId: string,
  input: SubmitArtifactInput,
): Promise<Artifact> {
  try {
    const { data, error, response } = await api.POST(
      "/api/items/{itemId}/artifacts",
      {
        params: { path: { itemId }, header: csrfHeader },
        body:
          "content" in input
            ? { content: input.content, note: input.note }
            : {
                artifactId: input.artifactId,
                artifactVersion: input.artifactVersion,
                note: input.note,
              },
      },
    );
    if (!response.ok || !data) throw toApiError(response.status, error);
    return data;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    throw new ApiError(
      0,
      "network",
      "Could not submit the artifact. Check your connection and try again.",
    );
  }
}

export function useSubmitArtifact(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: SubmitArtifactInput) => submitArtifact(itemId, input),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: itemQueryKey(itemId) }),
        queryClient.invalidateQueries({ queryKey: artifactsQueryKey(itemId) }),
        queryClient.invalidateQueries({ queryKey: itemsQueryKey }),
      ]);
    },
  });
}
