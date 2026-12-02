import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, shallowMount } from "@vue/test-utils";
import * as api from "@/api/library";
import { RequestError } from "@/api/client";
import type { MovieDraft } from "./inspector/MovieOverviewTab.vue";
import MovieInspector from "./MovieInspector.vue";

vi.mock("@/api/library", () => ({
  mediaDetail: vi.fn(),
  saveMetadata: vi.fn(),
  previewNfo: vi.fn(),
  applyNfo: vi.fn(),
  selectCandidate: vi.fn(),
  mediaInspection: vi.fn().mockResolvedValue(null),
}));
const labels = {
  invalidNfoFallback: "NFO unavailable; showing indexed data",
  errorLoadMedia: "Failed",
  loading: "Loading",
};
function detail(
  id: number,
  warning = "",
): Awaited<ReturnType<typeof api.mediaDetail>> {
  return {
    item: {
      id,
      sourceId: 1,
      relativePath: `Movie${id}.mkv`,
      titleHint: `Movie ${id}`,
      yearHint: 2022,
      fileSize: 1,
      modifiedAt: "",
      sidecars: [],
      posterUrl: `/poster/${id}`,
    },
    metadata: {
      mediaItemId: id,
      provider: "",
      providerId: "",
      title: "",
      originalTitle: "",
      year: null,
      overview: "",
      runtimeMinutes: null,
      genres: [],
      posterUrl: "",
      backdropUrl: "",
      directors: [],
      writers: [],
      studios: [],
      cast: [],
      lockedFields: [],
      rating: null,
      votes: null,
      contentRating: "",
    },
    metadataOrigin: "empty",
    metadataWarning: warning,
    writable: true,
  };
}
function mount() {
  return shallowMount(MovieInspector, {
    props: { itemId: 1, csrfToken: "", labels },
  });
}
afterEach(() => vi.clearAllMocks());

describe("movie identity and degraded NFO detail", () => {
  it("clears the prior movie immediately and does not revive it on failure", async () => {
    vi.mocked(api.mediaDetail)
      .mockResolvedValueOnce(detail(1))
      .mockRejectedValueOnce(new Error("offline"));
    const wrapper = mount();
    await flushPromises();
    expect(
      wrapper.findComponent({ name: "MovieOverviewTab" }).props("item").id,
    ).toBe(1);
    await wrapper.setProps({ itemId: 2 });
    await flushPromises();
    expect(wrapper.findComponent({ name: "MovieOverviewTab" }).exists()).toBe(
      false,
    );
    expect(
      wrapper.findComponent({ name: "InspectorToolbar" }).props("hasDetail"),
    ).toBe(false);
    expect(wrapper.text()).toContain("offline");
    wrapper.unmount();
  });

  it("renders the selected movie hints and poster with a non-blocking NFO warning", async () => {
    vi.mocked(api.mediaDetail)
      .mockResolvedValueOnce(detail(1))
      .mockResolvedValueOnce(detail(2, "invalid_nfo"));
    const wrapper = mount();
    await flushPromises();
    await wrapper.setProps({ itemId: 2 });
    await flushPromises();
    const overview = wrapper.findComponent({ name: "MovieOverviewTab" });
    expect(overview.props("item").id).toBe(2);
    expect(overview.props("draft")).toMatchObject({
      title: "Movie 2",
      year: 2022,
      posterUrl: "/poster/2",
      overview: "",
      cast: [],
    });
    expect(wrapper.get('[role="status"]').text()).toBe(
      labels.invalidNfoFallback,
    );
    expect(wrapper.find(".inspector-error").exists()).toBe(false);
    wrapper.unmount();
  });

  it("aborts old requests and ignores late responses, including after deselection", async () => {
    let resolve!: (value: ReturnType<typeof detail>) => void;
    vi.mocked(api.mediaDetail)
      .mockImplementationOnce(
        () =>
          new Promise((r) => {
            resolve = r;
          }),
      )
      .mockResolvedValueOnce(detail(2));
    const wrapper = mount();
    const signal = vi.mocked(api.mediaDetail).mock.calls[0]?.[1];
    await wrapper.setProps({ itemId: 2 });
    await flushPromises();
    expect(signal?.aborted).toBe(true);
    resolve(detail(1));
    await flushPromises();
    expect(
      wrapper.findComponent({ name: "MovieOverviewTab" }).props("item").id,
    ).toBe(2);
    await wrapper.setProps({ itemId: null });
    await flushPromises();
    expect(wrapper.findComponent({ name: "MovieOverviewTab" }).exists()).toBe(
      false,
    );
    wrapper.unmount();
  });
});

function savedDetail(id = 1) {
  const result = detail(id);
  result.metadataOrigin = "draft";
  result.metadata = {
    ...result.metadata,
    title: `Saved ${id}`,
    originalTitle: "",
    year: null,
    rating: 0,
    votes: 0,
    lockedFields: ["originalTitle", "year", "genres", "posterUrl", "rating", "cast"],
  };
  return result;
}
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}

// Mocked network boundary; all records are synthetic and no filesystem is touched.
describe("MovieInspector persisted field locks", () => {
  async function setup() {
    const persisted = savedDetail();
    vi.mocked(api.mediaDetail).mockImplementation(async id => id === 1 ? structuredClone(persisted) : savedDetail(id));
    vi.mocked(api.saveMetadata).mockImplementation(async (_csrf, _id, payload) => {
      persisted.metadata = JSON.parse(JSON.stringify(payload));
      return persisted.metadata;
    });
    vi.mocked(api.previewNfo).mockResolvedValue({ id: "plan" } as api.WritePlan);
    vi.mocked(api.applyNfo).mockResolvedValue(undefined as never);
    const wrapper = mount();
    await flushPromises();
    const toolbar = () => wrapper.findComponent({ name: "InspectorToolbar" });
    const overview = () => wrapper.findComponent({ name: "MovieOverviewTab" });
    const draft = () => overview().props("draft") as MovieDraft;
    const edit = async () => { toolbar().vm.$emit("toggleEdit"); await flushPromises(); };
    const toggle = async (field: string) => { overview().vm.$emit("toggleLock", field); await flushPromises(); };
    return { wrapper, persisted, toolbar, overview, draft, edit, toggle };
  }

  it("round-trips empty locked values and preserves fields without controls across save, unlock and reload", async () => {
    const { wrapper, toolbar, draft, edit, toggle, persisted } = await setup();
    expect(draft()).toMatchObject({ originalTitle: "", year: null, genres: [], posterUrl: "", rating: 0, votes: 0 });
    expect(toolbar().props("hideLock")).toBe(true);
    await edit();
    // Locks do not make their values read-only.
    draft().originalTitle = "Manual replacement";
    await toggle("title");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    expect(api.saveMetadata).toHaveBeenCalledWith("", 1, expect.objectContaining({
      originalTitle: "Manual replacement", year: null, genres: [], posterUrl: "", rating: 0, votes: 0,
      lockedFields: ["originalTitle", "year", "genres", "posterUrl", "rating", "cast", "title"],
    }));
    expect(api.previewNfo).toHaveBeenCalledWith("", 1, persisted.metadata);
    expect(api.applyNfo).toHaveBeenCalledWith("", "plan");
    expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
    await edit();
    await toggle("originalTitle");
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    expect(persisted.metadata.lockedFields).not.toContain("originalTitle");
    expect(persisted.metadata.lockedFields).toContain("cast");
    wrapper.unmount();
    const reloaded = mount();
    await flushPromises();
    expect(reloaded.findComponent({ name: "MovieOverviewTab" }).props("draft").lockedFields).toEqual(persisted.metadata.lockedFields);
    reloaded.unmount();
  });

  it("refreshes local poster display without changing the saved provider URL or its lock in save payloads", async () => {
    const persisted = savedDetail();
    const providerPoster = "https://example.invalid/provider-poster.jpg";
    persisted.metadata.posterUrl = providerPoster;
    vi.mocked(api.mediaDetail).mockImplementation(async () => structuredClone(persisted));
    vi.mocked(api.saveMetadata).mockResolvedValue(persisted.metadata);
    vi.mocked(api.previewNfo).mockResolvedValue({ id: "poster-plan" } as api.WritePlan);
    vi.mocked(api.applyNfo).mockResolvedValue(undefined as never);
    const wrapper = shallowMount(MovieInspector, {
      props: { itemId: 1, csrfToken: "", labels },
      global: { stubs: { MovieOverviewTab: false } },
    });
    try {
      await flushPromises();
      const posterSources = () => wrapper.findAll("img.poster-img").map(image => image.attributes("src"));
      const draft = () => wrapper.findComponent({ name: "MovieOverviewTab" }).props("draft") as MovieDraft;
      expect(posterSources()).toEqual(["/poster/1", "/poster/1"]);
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toContain("posterUrl");

      persisted.item.posterUrl = "/poster/1-updated";
      await wrapper.setProps({ scanRevision: 1 });
      await flushPromises();
      expect(posterSources()).toEqual(["/poster/1-updated", "/poster/1-updated"]);
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
      expect(api.saveMetadata).not.toHaveBeenCalled();

      const toolbar = wrapper.findComponent({ name: "InspectorToolbar" });
      toolbar.vm.$emit("toggleEdit");
      await flushPromises();
      toolbar.vm.$emit("saveEdit");
      await flushPromises();
      const savedArtwork = expect.objectContaining({
        posterUrl: providerPoster,
        lockedFields: persisted.metadata.lockedFields,
      });
      expect(api.saveMetadata).toHaveBeenCalledExactlyOnceWith("", 1, savedArtwork);
      expect(api.previewNfo).toHaveBeenCalledExactlyOnceWith("", 1, savedArtwork);
      expect(posterSources()).toEqual(["/poster/1-updated", "/poster/1-updated"]);
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toContain("posterUrl");
    } finally {
      wrapper.unmount();
    }
  });

  it("retains unsaved locks on a failed save without reporting protection as persisted", async () => {
    const { wrapper, toolbar, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("title");
    vi.mocked(api.saveMetadata).mockRejectedValueOnce(new Error("Save failed"));
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    expect(draft().lockedFields).toContain("title");
    expect(persisted.metadata.lockedFields).not.toContain("title");
    expect(toolbar().props("isEditing")).toBe(true);
    expect(toolbar().props("isSaving")).toBe(false);
    expect(wrapper.text()).toContain("Save failed");
    expect(api.previewNfo).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("cancels draft locks and values without saving", async () => {
    const { wrapper, toolbar, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("year");
    draft().originalTitle = "Unsaved";
    toolbar().vm.$emit("cancelEdit");
    await flushPromises();
    expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
    expect(draft().originalTitle).toBe("");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("defers clean scan replacement for lock-only edits until explicitly cancelled", async () => {
    const { wrapper, toolbar, draft, edit, toggle } = await setup();
    await edit();
    await toggle("title");
    toolbar().vm.$emit("toggleEdit");
    await flushPromises();
    const updated = savedDetail();
    updated.metadata.title = "Server changed";
    vi.mocked(api.mediaDetail).mockResolvedValue(updated);
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(draft().title).toBe("Saved 1");
    expect(draft().lockedFields).toContain("title");
    toolbar().vm.$emit("cancelEdit");
    await flushPromises();
    expect(draft().title).toBe("Server changed");
    expect(draft().lockedFields).not.toContain("title");
    wrapper.unmount();
  });

  it("sends only the candidate identity, never unsaved values or lock choices", async () => {
    const { wrapper, toolbar, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("title");
    await toggle("year");
    draft().title = "Unsaved title";
    draft().year = 1999;
    vi.mocked(api.selectCandidate).mockResolvedValue(persisted.metadata);
    toolbar().vm.$emit("scrape");
    await flushPromises();
    const modal = wrapper.findComponent({ name: "ScraperModal" });
    expect(modal.props("labels").matchingItems).toContain("saved locks");
    expect(modal.props("labels").matchingItems).toContain("immediately writes NFO");
    modal.vm.$emit("select", { id: "candidate-2" });
    await flushPromises();
    expect(api.selectCandidate).toHaveBeenCalledExactlyOnceWith("", 1, "candidate-2");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(api.previewNfo).not.toHaveBeenCalled();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(draft().title).toBe("Saved 1");
    expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
    wrapper.unmount();
  });

  it("sends an explicit empty array when all locks are unlocked", async () => {
    const { wrapper, toolbar, draft, edit, toggle } = await setup();
    // Hydrate a server record with only a supported control locked.
    vi.mocked(api.mediaDetail).mockResolvedValue({ ...savedDetail(), metadata: { ...savedDetail().metadata, lockedFields: ["title"] } });
    await wrapper.setProps({ itemId: null });
    await wrapper.setProps({ itemId: 1 });
    await flushPromises();
    await edit();
    await toggle("title");
    expect(draft().lockedFields).toEqual([]);
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    expect(api.saveMetadata).toHaveBeenCalledWith("", 1, expect.objectContaining({ lockedFields: [] }));
    wrapper.unmount();
  });

  it.each([404, 500])("retains dirty locks and blocks save/candidate/NFO while availability is %s", async status => {
    const { wrapper, toolbar, overview, draft, edit, toggle } = await setup();
    await edit();
    await toggle("title");
    // A lock-only edit must remain dirty even outside edit mode.
    toolbar().vm.$emit("toggleEdit");
    await flushPromises();
    toolbar().vm.$emit("scrape");
    await flushPromises();
    vi.mocked(api.mediaDetail).mockRejectedValueOnce(new RequestError("unavailable", status));
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(draft().lockedFields).toContain("title");
    expect(toolbar().props("mutationsBlocked")).toBe(true);
    toolbar().vm.$emit("saveEdit");
    wrapper.findComponent({ name: "ScraperModal" }).vm.$emit("select", { id: "candidate" });
    await wrapper.setProps({ activeTab: "nfo" });
    wrapper.findComponent({ name: "MovieNfoTab" }).vm.$emit("saveToNfo");
    await flushPromises();
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(api.selectCandidate).not.toHaveBeenCalled();
    expect(api.previewNfo).not.toHaveBeenCalled();
    await wrapper.get('[role="alert"] button').trigger("click");
    await wrapper.setProps({ activeTab: "overview" });
    await flushPromises();
    expect(toolbar().props("mutationsBlocked")).toBe(false);
    expect(overview().props("draft").lockedFields).toContain("title");
    wrapper.unmount();
  });

  it.each(["save", "candidate", "preview", "apply"] as const)("settles an obsolete %s without changing new locks, publishing a stale plan or leaving busy state", async operation => {
    for (const fails of [false, true]) {
      const { wrapper, toolbar, draft, edit, toggle } = await setup();
      await edit();
      await toggle("title");
      const pending = deferred<never>();
      const mutation = vi.mocked(operation === "save" ? api.saveMetadata : operation === "candidate" ? api.selectCandidate : operation === "preview" ? api.previewNfo : api.applyNfo);
      mutation.mockReturnValueOnce(pending.promise);
      if (operation === "save") toolbar().vm.$emit("saveEdit");
      if (operation === "candidate") {
        toolbar().vm.$emit("scrape");
        await flushPromises();
        wrapper.findComponent({ name: "ScraperModal" }).vm.$emit("select", { id: "candidate" });
      }
      if (operation === "preview" || operation === "apply") {
        await wrapper.setProps({ activeTab: "nfo" });
        wrapper.findComponent({ name: "MovieNfoTab" }).vm.$emit("saveToNfo");
        await flushPromises();
        if (operation === "apply") wrapper.findComponent({ name: "NfoPreview" }).vm.$emit("apply");
      }
      await flushPromises();
      expect(toolbar().props("isSaving")).toBe(true);
      await wrapper.setProps({ itemId: 2, activeTab: "overview" });
      await flushPromises();
      toolbar().vm.$emit("saveEdit");
      await flushPromises();
      expect(api.saveMetadata).toHaveBeenCalledTimes(operation === "save" ? 1 : 0);
      if (fails) pending.reject(new Error("obsolete failure"));
      else pending.resolve({ ...savedDetail().metadata, id: "obsolete-plan", lockedFields: ["title"] } as never);
      await flushPromises();
      expect(draft().title).toBe("Saved 2");
      expect(draft().lockedFields).not.toContain("title");
      expect(toolbar().props("isSaving")).toBe(false);
      expect(wrapper.findComponent({ name: "NfoPreview" }).exists()).toBe(false);
      expect(wrapper.emitted("metadataSaved")).toBeUndefined();
      expect(wrapper.text()).not.toContain("obsolete failure");
      if (operation !== "apply") expect(api.applyNfo).not.toHaveBeenCalled();
      wrapper.unmount();
      vi.clearAllMocks();
    }
  });

  it.each([404, 500])("retains saved locks and skips publication when a target becomes unavailable during preview (%s)", async status => {
    const { wrapper, toolbar, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("title");
    const preview = deferred<api.WritePlan>();
    vi.mocked(api.previewNfo).mockReturnValueOnce(preview.promise);
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    vi.mocked(api.mediaDetail).mockRejectedValueOnce(new RequestError("unavailable", status));
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    preview.resolve({ id: "plan" } as api.WritePlan);
    await flushPromises();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(persisted.metadata.lockedFields).toContain("title");
    expect(draft().lockedFields).toContain("title");
    expect(toolbar().props("isSaving")).toBe(false);
    expect(toolbar().props("isEditing")).toBe(true);
    expect(wrapper.text()).toContain("Metadata saved, but NFO was not written");
    wrapper.unmount();
  });

  it("does not apply a save plan after navigation while the preview is pending", async () => {
    const { wrapper, toolbar, edit } = await setup();
    await edit();
    const preview = deferred<api.WritePlan>();
    vi.mocked(api.previewNfo).mockReturnValueOnce(preview.promise);
    toolbar().vm.$emit("saveEdit");
    await flushPromises();
    await wrapper.setProps({ itemId: 2 });
    await flushPromises();
    preview.resolve({ id: "old-plan" } as api.WritePlan);
    await flushPromises();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(toolbar().props("isSaving")).toBe(false);
    wrapper.unmount();
  });
});
