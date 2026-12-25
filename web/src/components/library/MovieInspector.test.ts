import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, shallowMount } from "@vue/test-utils";
import * as api from "@/api/library";
import { RequestError } from "@/api/client";
import type { MovieDraft } from "./inspector/MovieOverviewTab.vue";
import { heroButton, inspectorStubs, previewPlan, labels as inspectorLabels } from "./test/inspectorControls";
import MovieInspector from "./MovieInspector.vue";

vi.mock("@/api/library", () => ({
  mediaDetail: vi.fn(),
  movieNfoRaw: vi.fn(async () => ({ exists: true, targetPath: "Movie1.nfo", content: "<movie/>" })),
  saveMetadata: vi.fn(),
  previewNfo: vi.fn(),
  applyNfo: vi.fn(),
  selectCandidate: vi.fn(),
  mediaInspection: vi.fn().mockResolvedValue(null),
}));
const labels = {
  ...inspectorLabels,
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
    global: { stubs: inspectorStubs },
    props: { itemId: 1, csrfToken: "", labels },
  });
}
afterEach(() => vi.clearAllMocks());

describe("movie identity and degraded NFO detail", () => {
  it("keeps the same hero and toolbar when switching workshop tabs", async () => {
    vi.mocked(api.mediaDetail).mockResolvedValue(detail(1));
    const wrapper = mount();
    await flushPromises();
    const hero = wrapper.getComponent({ name: "MovieInspectorHero" }).element;
    const toolbar = wrapper.getComponent({ name: "InspectorToolbar" }).element;
    await wrapper.get(".hero-mobile-back").trigger("click");
    expect(wrapper.emitted("close")).toHaveLength(1);
    for (const activeTab of ["artwork", "cast", "nfo", "files", "overview"] as const) {
      await wrapper.setProps({ activeTab });
      expect(wrapper.getComponent({ name: "MovieInspectorHero" }).element).toBe(hero);
      expect(wrapper.getComponent({ name: "InspectorToolbar" }).element).toBe(toolbar);
      expect(wrapper.get(".workshop-tabs").findAll("button")).toHaveLength(5);
    }
    wrapper.unmount();
  });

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
    await wrapper.get(".inspector-back").trigger("click");
    expect(wrapper.emitted("close")).toHaveLength(1);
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
    vi.mocked(api.previewNfo).mockResolvedValue(previewPlan);
    vi.mocked(api.applyNfo).mockImplementation(async () => {
      persisted.metadata = structuredClone(vi.mocked(api.previewNfo).mock.calls.at(-1)![2]);
      return { ...previewPlan, state: "applied", metadataSaved: true, nfoWritten: true };
    });
    const wrapper = mount();
    await flushPromises();
    const overview = () => wrapper.findComponent({ name: "MovieOverviewTab" });
    const draft = () => overview().props("draft") as MovieDraft;
    const edit = () => heroButton(wrapper, labels.edit).trigger("click");
    const toggle = (field: string) => wrapper.get(`[data-lock-field="${field}"]`).trigger("click");
    return { wrapper, persisted, overview, draft, edit, toggle };
  }

  it("keeps disk XML separate from the draft and cancels without saving or applying", async () => {
    const { wrapper, draft, edit } = await setup();
    const original = "<movie><plot>Original</plot></movie>";
    const targetPath = "Shore.2019.4K.nfo";
    const content = "<movie><plot>Rock &amp; roll</plot></movie>";
    vi.mocked(api.movieNfoRaw).mockResolvedValueOnce({ targetPath, content: original, exists: true });
    vi.mocked(api.previewNfo).mockResolvedValueOnce({ ...previewPlan, targetPath, original, content, willReplace: true });
    await edit();
    await wrapper.get(".plot-textarea").setValue("Rock & roll");
    await wrapper.setProps({ activeTab: "nfo" });
    await flushPromises();
    expect(wrapper.get(".file-tag").text()).toBe(targetPath);
    expect(wrapper.get(".xml-code").text()).toBe(original);
    await wrapper.get(".workshop-actions .btn-primary").trigger("click");
    await flushPromises();
    expect(api.previewNfo).toHaveBeenCalledExactlyOnceWith("", 1, expect.objectContaining({ overview: "Rock & roll" }));
    expect(wrapper.get("[role=dialog] code").text()).toBe(content);
    await wrapper.get("[role=dialog] .close-btn").trigger("click");
    await wrapper.setProps({ activeTab: "overview" });
    expect(draft().overview).toBe("Rock & roll");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(wrapper.emitted("metadataSaved")).toBeUndefined();
    wrapper.unmount();
  });

  it("ignores a previous movie's late NFO and distinguishes unreadable, missing and empty files", async () => {
    const { wrapper } = await setup();
    const previous = deferred<api.NfoRaw>();
    vi.mocked(api.movieNfoRaw)
      .mockReturnValueOnce(previous.promise)
      .mockRejectedValueOnce(new Error("unreadable"))
      .mockResolvedValueOnce({ targetPath: "Third.nfo", content: "", exists: false })
      .mockResolvedValueOnce({ targetPath: "Fourth.nfo", content: "", exists: true });
    await wrapper.setProps({ activeTab: "nfo" });
    await wrapper.setProps({ itemId: 2 });
    previous.resolve({ targetPath: "Old.nfo", content: "old", exists: true });
    await flushPromises();
    expect(wrapper.get("[role=alert]").text()).toBe(labels.nfo_read_failed);
    expect(wrapper.text()).not.toContain("Old.nfo");
    await wrapper.setProps({ itemId: 3 });
    await flushPromises();
    expect(wrapper.get(".xml-code").text()).toBe(labels.nfoMissing);
    await wrapper.setProps({ itemId: 4 });
    await flushPromises();
    expect(wrapper.get(".xml-code").text()).toBe(labels.nfoEmpty);
    wrapper.unmount();
  });

  it("refreshes a committed library edit and retries only its failed file until the baseline expires", async () => {
    const { wrapper, edit, persisted } = await setup();
    const item = { planId: "plan", targetPath: "Movie1.nfo", state: "failed", retryable: true, nfoWritten: false };
    vi.mocked(api.applyNfo)
      .mockRejectedValueOnce(new RequestError("Write failed", 409, "nfo_write_failed", {
        metadataSaved: true, nfoWritten: false, results: [item],
      }))
      .mockRejectedValueOnce(new RequestError("Expired", 409, "nfo_stale", {
        metadataSaved: true, nfoWritten: false, results: [{ ...item, state: "conflicted", retryable: false }],
      }));
    await edit();
    await wrapper.get(".edit-title-input").setValue("Saved draft");
    await heroButton(wrapper, labels.previewTvNfo).trigger("click");
    await flushPromises();
    persisted.metadata.title = "Saved draft";
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
    await flushPromises();
    expect(wrapper.get("h1").text()).toBe("Saved draft");
    expect(wrapper.get(".write-status").text()).toContain(labels.nfoLibrarySaved);
    expect(wrapper.get(".write-status").text()).toContain(labels.nfoNotWritten);
    expect(wrapper.emitted("metadataSaved")).toHaveLength(1);
    const retry = wrapper.get(".write-status .btn-outline");
    vi.mocked(api.mediaDetail).mockRejectedValueOnce(new RequestError("offline", 500));
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(retry.attributes("disabled")).toBeDefined();
    await wrapper.get(".read-only-banner button").trigger("click");
    await flushPromises();
    await retry.trigger("click");
    await flushPromises();
    expect(api.applyNfo).toHaveBeenNthCalledWith(2, "", "plan");
    expect(api.previewNfo).toHaveBeenCalledTimes(1);
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(wrapper.get(".write-status").text()).toContain(labels.nfo_stale);
    expect(wrapper.text()).not.toContain(labels.nfoRetryWrite);
    wrapper.unmount();
  });

  it("round-trips empty locked values and preserves fields without controls across save, unlock and reload", async () => {
    const { wrapper, draft, edit, toggle, persisted } = await setup();
    expect(draft()).toMatchObject({ originalTitle: "", year: null, genres: [], posterUrl: "", rating: 0, votes: 0 });
    expect(wrapper.get(".hero-actions").find("[aria-pressed]").exists()).toBe(false);
    await edit();
    expect(heroButton(wrapper, labels.previewTvNfo).exists()).toBe(true);
    // Locks do not make their values read-only.
    draft().originalTitle = "Manual replacement";
    await toggle("title");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(api.previewNfo).toHaveBeenCalledWith("", 1, expect.objectContaining({
      originalTitle: "Manual replacement", year: null, genres: [], posterUrl: "", rating: 0, votes: 0,
      lockedFields: ["originalTitle", "year", "genres", "posterUrl", "rating", "cast", "title"],
    }));
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
    await flushPromises();
    expect(api.previewNfo).toHaveBeenCalledWith("", 1, persisted.metadata);
    expect(api.applyNfo).toHaveBeenCalledWith("", "plan");
    expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
    await edit();
    await toggle("originalTitle");
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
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
    vi.mocked(api.previewNfo).mockResolvedValue({ ...previewPlan, id: "poster-plan" });
    const wrapper = shallowMount(MovieInspector, {
      props: { itemId: 1, csrfToken: "", labels },
      global: { stubs: { MovieInspectorHero: false, InspectorHero: false } },
    });
    try {
      await flushPromises();
      const posterSources = () => wrapper.get("picture source").attributes("srcset");
      const draft = () => wrapper.findComponent({ name: "MovieOverviewTab" }).props("draft") as MovieDraft;
      expect(posterSources()).toBe("/poster/1");
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toContain("posterUrl");

      persisted.item.posterUrl = "/poster/1-updated";
      await wrapper.setProps({ scanRevision: 1 });
      await flushPromises();
      expect(posterSources()).toBe("/poster/1-updated");
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
      expect(api.saveMetadata).not.toHaveBeenCalled();

      await heroButton(wrapper, labels.edit).trigger("click");
      await flushPromises();
      await heroButton(wrapper, labels.previewTvNfo).trigger("click");
      await flushPromises();
      const savedArtwork = expect.objectContaining({
        posterUrl: providerPoster,
        lockedFields: persisted.metadata.lockedFields,
      });
      expect(api.saveMetadata).not.toHaveBeenCalled();
      expect(api.previewNfo).toHaveBeenCalledExactlyOnceWith("", 1, savedArtwork);
      expect(posterSources()).toBe("/poster/1-updated");
      expect(draft().posterUrl).toBe(providerPoster);
      expect(draft().lockedFields).toContain("posterUrl");
    } finally {
      wrapper.unmount();
    }
  });

  it("retains unsaved locks on a failed save without reporting protection as persisted", async () => {
    const { wrapper, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("title");
    vi.mocked(api.applyNfo).mockRejectedValueOnce(new Error("Save failed"));
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
    await flushPromises();
    expect(draft().lockedFields).toContain("title");
    expect(persisted.metadata.lockedFields).not.toContain("title");
    expect(wrapper.find(".edit-title-input").exists()).toBe(true);
    expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(false);
    expect(wrapper.text()).toContain("Save failed");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("cancels draft locks and values without saving", async () => {
    const { wrapper, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("year");
    draft().originalTitle = "Unsaved";
    await wrapper.get(".mobile-save-bar .btn-outline").trigger("click");
    await flushPromises();
    expect(draft().lockedFields).toEqual(persisted.metadata.lockedFields);
    expect(draft().originalTitle).toBe("");
    expect(api.saveMetadata).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("defers clean scan replacement for lock-only edits until explicitly cancelled", async () => {
    const { wrapper, draft, edit } = await setup();
    draft().lockedFields.push("title");
    const updated = savedDetail();
    updated.metadata.title = "Server changed";
    vi.mocked(api.mediaDetail).mockResolvedValue(updated);
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(draft().title).toBe("Saved 1");
    expect(draft().lockedFields).toContain("title");
    await edit();
    await wrapper.get(".mobile-save-bar .btn-outline").trigger("click");
    await flushPromises();
    expect(draft().title).toBe("Server changed");
    expect(draft().lockedFields).not.toContain("title");
    wrapper.unmount();
  });

  it("sends only the candidate identity, never unsaved values or lock choices", async () => {
    const { wrapper, draft, persisted } = await setup();
    draft().lockedFields = [...draft().lockedFields.filter(field => field !== "year"), "title"];
    draft().title = "Unsaved title";
    draft().year = 1999;
    vi.mocked(api.selectCandidate).mockResolvedValue({ ...persisted.metadata, metadataSaved: true, nfoWritten: true });
    await heroButton(wrapper, labels.scrape).trigger("click");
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
    const { wrapper, draft, edit, toggle } = await setup();
    // Hydrate a server record with only a supported control locked.
    vi.mocked(api.mediaDetail).mockResolvedValue({ ...savedDetail(), metadata: { ...savedDetail().metadata, lockedFields: ["title"] } });
    await wrapper.setProps({ itemId: null });
    await wrapper.setProps({ itemId: 1 });
    await flushPromises();
    await edit();
    await toggle("title");
    expect(draft().lockedFields).toEqual([]);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    expect(api.previewNfo).toHaveBeenCalledWith("", 1, expect.objectContaining({ lockedFields: [] }));
    wrapper.unmount();
  });

  it.each([404, 500])("retains dirty locks and blocks save/candidate/NFO while availability is %s", async status => {
    const { wrapper, overview, draft } = await setup();
    // A retained lock-only draft must remain dirty outside edit mode.
    draft().lockedFields.push("title");
    await heroButton(wrapper, labels.scrape).trigger("click");
    await flushPromises();
    vi.mocked(api.mediaDetail).mockRejectedValueOnce(new RequestError("unavailable", status));
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(draft().lockedFields).toContain("title");
    expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true);
    wrapper.getComponent({ name: "MovieInspectorHero" }).vm.$emit("saveEdit");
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
    expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(false);
    expect(overview().props("draft").lockedFields).toContain("title");
    wrapper.unmount();
  });

  it.each(["candidate", "preview", "apply"] as const)("settles an obsolete %s without changing new locks, publishing a stale plan or leaving busy state", async operation => {
    for (const fails of [false, true]) {
      const { wrapper, draft, edit, toggle } = await setup();
      if (operation === "candidate") draft().lockedFields.push("title");
      else {
        await edit();
        await toggle("title");
      }
      const pending = deferred<never>();
      const mutation = vi.mocked(operation === "candidate" ? api.selectCandidate : operation === "preview" ? api.previewNfo : api.applyNfo);
      mutation.mockReturnValueOnce(pending.promise);
      if (operation === "candidate") {
        await heroButton(wrapper, labels.scrape).trigger("click");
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
      expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(true);
      await wrapper.setProps({ itemId: 2, activeTab: "overview" });
      await flushPromises();
      expect(heroButton(wrapper, labels.edit).element.disabled).toBe(true);
      wrapper.getComponent({ name: "MovieInspectorHero" }).vm.$emit("saveEdit");
      await flushPromises();
      expect(api.saveMetadata).not.toHaveBeenCalled();
      if (fails) pending.reject(new Error("obsolete failure"));
      else pending.resolve({ ...savedDetail().metadata, id: "obsolete-plan", lockedFields: ["title"] } as never);
      await flushPromises();
      expect(draft().title).toBe("Saved 2");
      expect(draft().lockedFields).not.toContain("title");
      expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(false);
      expect(wrapper.findComponent({ name: "NfoPreview" }).exists()).toBe(false);
      expect(wrapper.emitted("metadataSaved")).toBeUndefined();
      expect(wrapper.text()).not.toContain("obsolete failure");
      if (operation !== "apply") expect(api.applyNfo).not.toHaveBeenCalled();
      wrapper.unmount();
      vi.clearAllMocks();
    }
  });

  it.each([404, 500])("retains draft locks and skips publication when a target becomes unavailable during preview (%s)", async status => {
    const { wrapper, draft, edit, toggle, persisted } = await setup();
    await edit();
    await toggle("title");
    const preview = deferred<api.WritePlan>();
    vi.mocked(api.previewNfo).mockReturnValueOnce(preview.promise);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    vi.mocked(api.mediaDetail).mockRejectedValueOnce(new RequestError("unavailable", status));
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    preview.resolve(previewPlan);
    await flushPromises();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(persisted.metadata.lockedFields).not.toContain("title");
    expect(draft().lockedFields).toContain("title");
    expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(false);
    expect(wrapper.find(".edit-title-input").exists()).toBe(true);
    expect(wrapper.text()).toContain(status === 404 ? labels.scanTargetMissing : labels.scanTargetUncertain);
    expect(wrapper.find("[role=dialog]").exists()).toBe(false);
    wrapper.unmount();
  });

  it("does not apply a save plan after navigation while the preview is pending", async () => {
    const { wrapper, edit } = await setup();
    await edit();
    const preview = deferred<api.WritePlan>();
    vi.mocked(api.previewNfo).mockReturnValueOnce(preview.promise);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    await wrapper.setProps({ itemId: 2 });
    await flushPromises();
    preview.resolve({ id: "old-plan" } as api.WritePlan);
    await flushPromises();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(false);
    wrapper.unmount();
  });
});
