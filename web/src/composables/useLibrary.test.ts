import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";
import * as api from "@/api/library";
import { useLibrary } from "./useLibrary";

vi.mock("@/api/library", () => ({
  sources: vi.fn(),
  media: vi.fn(),
  tvShows: vi.fn(),
  jobs: vi.fn(),
  activeScans: vi.fn(),
  job: vi.fn(),
  addSource: vi.fn(),
  deleteSource: vi.fn(),
  scanSource: vi.fn(),
}));

const movie = (id: number) => ({
  id,
  sourceId: 1,
  relativePath: `Movie${id}.mkv`,
  titleHint: `Movie ${id}`,
  yearHint: 2024,
  fileSize: 1,
  modifiedAt: "",
  sidecars: [],
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

type MediaPage = Awaited<ReturnType<typeof api.media>>;

describe("useLibrary", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(api.activeScans).mockResolvedValue({ items: [], nextCursor: 0 });
  });
  it("loads beyond 50 only on demand and stops at the true total", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({
        items: Array.from({ length: 50 }, (_, i) => movie(i + 1)),
        total: 73,
      })
      .mockResolvedValueOnce({
        items: Array.from({ length: 23 }, (_, i) => movie(i + 51)),
        total: 73,
      });
    const library = useLibrary(() => "");
    await library.refreshMedia("query");
    expect(library.mediaTotal.value).toBe(73);
    expect(library.mediaItems.value).toHaveLength(50);
    expect(api.media).toHaveBeenCalledTimes(1);
    await Promise.all([library.loadMoreMedia(), library.loadMoreMedia()]);
    expect(api.media).toHaveBeenCalledTimes(2);
    expect(library.mediaItems.value.at(-1)?.id).toBe(73);
    expect(library.mediaHasMore.value).toBe(false);
    await library.loadMoreMedia();
    expect(api.media).toHaveBeenCalledTimes(2);
  });

  it.each([2, 20, 100])(
    "reads only incoming IDs for deduplication across %i 50-row pages",
    async (pageCount) => {
      let idReads = 0;
      const library = useLibrary(() => "");
      for (let page = 1; page <= pageCount; page++) {
        vi.mocked(api.media).mockResolvedValueOnce({
          items: Array.from({ length: 50 }, (_, index) => {
            const id = (page - 1) * 50 + index + 1;
            return {
              ...movie(id),
              get id() {
                idReads++;
                return id;
              },
            };
          }),
          total: pageCount * 50,
        });
        if (page === 1) await library.refreshMedia();
        else await library.loadMoreMedia();
        // No timing threshold: rebuilding membership from loaded rows would
        // reread old IDs. Array append/copy work is deliberately not measured.
        expect(idReads).toBe(page * 50);
        expect(library.mediaItems.value).toHaveLength(page * 50);
        expect(vi.mocked(api.media).mock.calls[page - 1]?.[1]).toBe(page);
      }
      expect(library.mediaHasMore.value).toBe(false);
    },
  );

  it("keeps first occurrences in server order within and across page boundaries", async () => {
    const first = movie(1);
    vi.mocked(api.media)
      .mockResolvedValueOnce({
        items: [first, movie(2), { ...movie(1), titleHint: "duplicate" }],
        total: 4,
      })
      .mockResolvedValueOnce({
        items: [movie(2), movie(3), movie(3), movie(1), movie(4)],
        total: 4,
      });
    const library = useLibrary(() => "");
    await library.refreshMedia("query", { sort: "year", filter: "4k" });
    await library.loadMoreMedia();
    expect(library.mediaItems.value.map((item) => item.id)).toEqual([1, 2, 3, 4]);
    expect(library.mediaItems.value[0]).toBe(first);
    expect(
      vi.mocked(api.media).mock.calls.map((call) => call.slice(0, 3)),
    ).toEqual([
      ["query", 1, { sort: "year", filter: "4k" }],
      ["query", 2, { sort: "year", filter: "4k" }],
    ]);
  });

  it("reports duplicate-only pages without advancing and retries that page", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({ items: [movie(1)], total: 2 })
      .mockResolvedValueOnce({ items: [movie(1), movie(1)], total: 2 })
      .mockResolvedValueOnce({ items: [movie(1), movie(2), movie(2)], total: 2 });
    const library = useLibrary(() => "");
    await library.refreshMedia();
    await library.loadMoreMedia();
    expect(library.mediaError.value).toBe("Catalog changed; refresh the list");
    expect(library.mediaItems.value.map((item) => item.id)).toEqual([1]);
    expect(library.mediaTotal.value).toBe(2);
    expect(library.mediaHasMore.value).toBe(true);
    expect(library.mediaLoading.value).toBe(false);
    await library.loadMoreMedia();
    expect(library.mediaError.value).toBeNull();
    expect(library.mediaItems.value.map((item) => item.id)).toEqual([1, 2]);
    expect(vi.mocked(api.media).mock.calls.map((call) => call[1])).toEqual([1, 2, 2]);
  });

  it("accepts a duplicate-only page when the server total has shrunk to loaded rows", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({ items: [movie(1)], total: 2 })
      .mockResolvedValueOnce({ items: [movie(1)], total: 1 });
    const library = useLibrary(() => "");
    await library.refreshMedia();
    await library.loadMoreMedia();
    expect(library.mediaError.value).toBeNull();
    expect(library.mediaTotal.value).toBe(1);
    expect(library.mediaHasMore.value).toBe(false);
  });

  it("resets membership and pagination on refresh, including the same query", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({ items: [movie(1)], total: 2 })
      .mockResolvedValueOnce({ items: [movie(2)], total: 2 })
      .mockResolvedValueOnce({ items: [movie(2), movie(1)], total: 2 });
    const library = useLibrary(() => "");
    await library.refreshMedia("same");
    await library.loadMoreMedia();
    await library.refreshMedia("same");
    expect(library.mediaItems.value.map((item) => item.id)).toEqual([2, 1]);
    expect(library.mediaError.value).toBeNull();
    expect(vi.mocked(api.media).mock.calls.map((call) => call[1])).toEqual([1, 2, 1]);
  });

  it.each(["resolve", "reject"] as const)(
    "isolates a stale page that settles via %s while a refreshed page is pending",
    async (settlement) => {
      const stale = deferred<MediaPage>();
      const fresh = deferred<MediaPage>();
      vi.mocked(api.media)
        .mockResolvedValueOnce({ items: [movie(1)], total: 3 })
        .mockReturnValueOnce(stale.promise)
        .mockReturnValueOnce(fresh.promise)
        .mockResolvedValueOnce({ items: [movie(3)], total: 2 });
      const library = useLibrary(() => "");
      await library.refreshMedia("old");
      const oldPage = library.loadMoreMedia();
      const newPage = library.refreshMedia("new");
      expect(vi.mocked(api.media).mock.calls[1]?.[3]?.aborted).toBe(true);
      if (settlement === "resolve")
        stale.resolve({ items: [movie(3)], total: 99 });
      else stale.reject(new Error("obsolete error"));
      await oldPage;
      expect(library.mediaItems.value).toEqual([]);
      expect(library.mediaTotal.value).toBeNull();
      expect(library.mediaError.value).toBeNull();
      expect(library.mediaLoading.value).toBe(true);
      fresh.resolve({ items: [movie(2)], total: 2 });
      await newPage;
      await library.loadMoreMedia();
      expect(library.mediaItems.value.map((item) => item.id)).toEqual([2, 3]);
      expect(library.mediaError.value).toBeNull();
      expect(vi.mocked(api.media).mock.calls.map((call) => call[1])).toEqual([
        1, 2, 1, 2,
      ]);
    },
  );

  it("retries a failed first page without advancing or retaining old membership", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({ items: [movie(1)], total: 1 })
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ items: [movie(1), movie(1)], total: 1 });
    const library = useLibrary(() => "");
    await library.refreshMedia();
    await library.refreshMedia();
    expect(library.mediaItems.value).toEqual([]);
    expect(library.mediaError.value).toBe("offline");
    await library.loadMoreMedia();
    expect(library.mediaItems.value.map((item) => item.id)).toEqual([1]);
    expect(library.mediaError.value).toBeNull();
    expect(vi.mocked(api.media).mock.calls.map((call) => call[1])).toEqual([1, 1, 1]);
  });

  it("ignores late responses after disposal and starts no more catalog requests", async () => {
    const pending = deferred<MediaPage>();
    vi.mocked(api.media).mockResolvedValueOnce({ items: [movie(1)], total: 2 });
    const scope = effectScope();
    const library = scope.run(() => useLibrary(() => ""))!;
    await library.refreshMedia();
    scope.stop();
    await library.loadMoreMedia();
    await library.refreshMedia();
    expect(api.media).toHaveBeenCalledTimes(1);

    vi.mocked(api.media).mockReturnValueOnce(pending.promise);
    const pendingScope = effectScope();
    const pendingLibrary = pendingScope.run(() => useLibrary(() => ""))!;
    const request = pendingLibrary.refreshMedia();
    pendingScope.stop();
    expect(vi.mocked(api.media).mock.calls[1]?.[3]?.aborted).toBe(true);
    pending.resolve({ items: [movie(2)], total: 1 });
    await request;
    expect(pendingLibrary.mediaItems.value).toEqual([]);
    expect(pendingLibrary.mediaTotal.value).toBeNull();
    expect(pendingLibrary.mediaError.value).toBeNull();
  });

  it("ignores a stale search even if its transport ignores abort", async () => {
    let resolveOld!: (value: {
      items: ReturnType<typeof movie>[];
      total: number;
    }) => void;
    vi.mocked(api.media)
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveOld = resolve;
          }),
      )
      .mockResolvedValueOnce({ items: [movie(2)], total: 1 });
    const library = useLibrary(() => "");
    const old = library.refreshMedia("old");
    await library.refreshMedia("new", { sort: "year", filter: "4k" });
    resolveOld({ items: [movie(1)], total: 99 });
    await old;
    expect(library.mediaItems.value.map((m) => m.id)).toEqual([2]);
    expect(library.mediaTotal.value).toBe(1);
  });

  it("retains loaded rows on failure and retries the same batch", async () => {
    vi.mocked(api.media)
      .mockResolvedValueOnce({ items: [movie(1)], total: 2 })
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ items: [movie(1), movie(2)], total: 2 });
    const library = useLibrary(() => "");
    await library.refreshMedia();
    await library.loadMoreMedia();
    expect(library.mediaError.value).toBe("offline");
    expect(library.mediaItems.value).toHaveLength(1);
    await library.loadMoreMedia();
    expect(library.mediaItems.value.map((m) => m.id)).toEqual([1, 2]);
    expect(vi.mocked(api.media).mock.calls[1]?.[1]).toBe(2);
    expect(vi.mocked(api.media).mock.calls[2]?.[1]).toBe(2);
  });
  afterEach(() => {
    vi.resetAllMocks();
    vi.clearAllTimers();
    vi.useRealTimers();
  });

  it("loads sources, media, tvShows, and jobs on refresh", async () => {
    vi.mocked(api.sources).mockResolvedValueOnce({
      items: [
        {
          id: 1,
          name: "Movies",
          rootPath: "/media",
          sourceType: "mixed",
          enabled: true,
          itemCount: 10,
          writable: true,
          scanMode: "incremental",
          scheduleEnabled: false,
          scheduleIntervalMinutes: 1440,
        },
      ],
    });
    vi.mocked(api.media).mockResolvedValueOnce({
      items: [
        {
          id: 101,
          sourceId: 1,
          relativePath: "Movie.mkv",
          titleHint: "Movie",
          yearHint: 2024,
          fileSize: 1000,
          modifiedAt: "now",
          sidecars: [],
        },
      ],
      total: 1,
    });
    vi.mocked(api.tvShows).mockResolvedValueOnce({
      items: [
        {
          id: 201,
          sourceId: 1,
          relativePath: "Show",
          titleHint: "Show",
          yearHint: 2024,
          episodeCount: 1,
          seasonCount: 1,
        },
      ],
    });
    vi.mocked(api.jobs).mockResolvedValueOnce({ items: [] });

    const library = useLibrary(() => "test-csrf");
    expect(library.hasSources.value).toBe(false);

    await library.refresh();

    expect(library.isLoading.value).toBe(false);
    expect(library.error.value).toBeNull();
    expect(library.sourceItems.value).toHaveLength(1);
    expect(library.mediaItems.value).toHaveLength(1);
    expect(library.tvShowItems.value).toHaveLength(1);
    expect(library.hasSources.value).toBe(true);
  });

  it("handles error when api fails during refresh", async () => {
    vi.mocked(api.sources).mockRejectedValueOnce(new Error("Network error"));
    vi.mocked(api.media).mockResolvedValueOnce({ items: [], total: 0 });
    vi.mocked(api.tvShows).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.jobs).mockResolvedValueOnce({ items: [] });

    const library = useLibrary(() => "test-csrf");
    await library.refresh();

    expect(library.error.value).toBe("Network error");
    expect(library.isLoading.value).toBe(false);
  });

  it("keeps successful library sections available when one request fails", async () => {
    vi.mocked(api.sources).mockResolvedValueOnce({
      items: [
        {
          id: 1,
          name: "TV",
          rootPath: "/tv",
          sourceType: "tv",
          enabled: true,
          itemCount: 1,
          writable: true,
          scanMode: "incremental",
          scheduleEnabled: false,
          scheduleIntervalMinutes: 1440,
        },
      ],
    });
    vi.mocked(api.media).mockRejectedValueOnce(new Error("Movies unavailable"));
    vi.mocked(api.tvShows).mockResolvedValueOnce({
      items: [
        {
          id: 201,
          sourceId: 1,
          relativePath: "Show",
          titleHint: "Show",
          yearHint: 2024,
          episodeCount: 1,
          seasonCount: 1,
        },
      ],
    });
    vi.mocked(api.jobs).mockResolvedValueOnce({ items: [] });

    const library = useLibrary(() => "test-csrf");
    await library.refresh();

    expect(library.sourceItems.value).toHaveLength(1);
    expect(library.tvShowItems.value).toHaveLength(1);
    expect(library.error.value).toBe("Movies unavailable");
  });

  it("calls createSource and triggers refresh", async () => {
    vi.mocked(api.addSource).mockResolvedValueOnce({
      id: 2,
      name: "TV",
      rootPath: "/tv",
      sourceType: "tv",
      enabled: true,
      itemCount: 0,
      writable: true,
      scanMode: "incremental",
      scheduleEnabled: false,
      scheduleIntervalMinutes: 1440,
    });
    vi.mocked(api.sources).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.media).mockResolvedValueOnce({ items: [], total: 0 });
    vi.mocked(api.tvShows).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.jobs).mockResolvedValueOnce({ items: [] });

    const library = useLibrary(() => "test-csrf");
    await library.createSource("TV", "/tv");

    expect(api.addSource).toHaveBeenCalledWith("test-csrf", "TV", "/tv", "mixed", []);
    expect(api.sources).toHaveBeenCalled();
  });

  it("calls removeSource and triggers refresh", async () => {
    vi.mocked(api.deleteSource).mockResolvedValueOnce(undefined);
    vi.mocked(api.sources).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.media).mockResolvedValueOnce({ items: [], total: 0 });
    vi.mocked(api.tvShows).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.jobs).mockResolvedValueOnce({ items: [] });

    const library = useLibrary(() => "test-csrf");
    await library.removeSource(5);

    expect(api.deleteSource).toHaveBeenCalledWith("test-csrf", 5);
    expect(api.sources).toHaveBeenCalled();
  });

  it("updates sources as soon as they resolve while jobs remain pending", async () => {
    const pendingJobs = deferred<Awaited<ReturnType<typeof api.jobs>>>();
    vi.mocked(api.sources).mockResolvedValueOnce({
      items: [
        {
          id: 1,
          name: "Movies",
          rootPath: "/media",
          sourceType: "mixed",
          enabled: true,
          itemCount: 4,
          writable: true,
          scanMode: "incremental",
          scheduleEnabled: false,
          scheduleIntervalMinutes: 1440,
        },
      ],
    });
    vi.mocked(api.media).mockResolvedValueOnce({ items: [], total: 0 });
    vi.mocked(api.tvShows).mockResolvedValueOnce({ items: [] });
    vi.mocked(api.jobs).mockReturnValueOnce(pendingJobs.promise);

    const library = useLibrary(() => "test-csrf");
    const refresh = library.refresh();
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();

    expect(library.sourcesLoaded.value).toBe(true);
    expect(library.sourceItems.value).toHaveLength(1);
    expect(library.hasSources.value).toBe(true);
    expect(api.activeScans).not.toHaveBeenCalled();

    pendingJobs.resolve({ items: [] });
    await refresh;
    expect(library.error.value).toBeNull();
  });

  it("reports a timeout instead of the raw abort reason", async () => {
    vi.mocked(api.jobs).mockImplementationOnce(
      (_signal?: AbortSignal) =>
        new Promise((_, reject) => {
          _signal?.addEventListener("abort", () =>
            reject(new DOMException("signal is aborted without reason", "AbortError")),
          );
        }),
    );

    const library = useLibrary(() => "test-csrf");
    const request = library.refreshJobs();
    await vi.advanceTimersByTimeAsync(15_000);
    await request;

    expect(library.error.value).toBe("Loading jobs timed out. Retrying automatically.");
    expect(library.error.value).not.toContain("signal is aborted");
    expect(api.activeScans).not.toHaveBeenCalled();
  });

  it("ignores an intentional abort on disposal without surfacing an error", async () => {
    let rejectRequest!: (reason: Error) => void;
    vi.mocked(api.jobs).mockImplementationOnce(
      (signal?: AbortSignal) =>
        new Promise((_, reject) => {
          rejectRequest = reject;
          signal?.addEventListener("abort", () =>
            reject(new DOMException("signal is aborted without reason", "AbortError")),
          );
        }),
    );
    const scope = effectScope();
    const library = scope.run(() => useLibrary(() => "test-csrf"))!;
    const request = library.refreshJobs();
    scope.stop();
    rejectRequest(new Error("transport cancelled"));
    await request;
    expect(library.error.value).toBeNull();
  });
});
