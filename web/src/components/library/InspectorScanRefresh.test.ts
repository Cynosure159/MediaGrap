import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, shallowMount } from "@vue/test-utils";
import * as api from "@/api/library";
import { RequestError } from "@/api/client";
import { heroButton, inspectorStubs, labels, previewPlan } from "./test/inspectorControls";
import MovieInspector from "./MovieInspector.vue";
import TVShowInspector from "./TVShowInspector.vue";

vi.mock("@/api/library", () => ({
  mediaDetail: vi.fn(),
  tvShowDetail: vi.fn(),
  tvSeasonJobs: vi.fn(async () => ({ items: [] })),
  mediaInspection: vi.fn().mockResolvedValue(null),
  tvNfoRaw: vi.fn(async () => ({ content: "", targetPath: "", exists: false })),
  saveMetadata: vi.fn(),
  previewNfo: vi.fn(),
  applyNfo: vi.fn(),
  saveTVMetadata: vi.fn(),
  previewTVNfoPlans: vi.fn(),
  scrapeTVEpisode: vi.fn(),
  scrapeTVSeason: vi.fn(),
  selectTVShowCandidate: vi.fn(),
}));

function record(title = "Original") {
  return {
    item: { id: 1, titleHint: title, yearHint: 2020, sidecars: [] },
    show: { id: 1, titleHint: title, yearHint: 2020 },
    metadata: { title, episodes: [] },
    episodes: [],
    artwork: [],
    writable: true,
  };
}
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}
afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

describe.each(["movie", "TV"] as const)("%s scan refresh", (kind) => {
  function setup() {
    const fetchDetail = vi.mocked(
      kind === "movie" ? api.mediaDetail : api.tvShowDetail,
    );
    fetchDetail.mockResolvedValue(record() as never);
    vi.mocked(api.tvNfoRaw).mockResolvedValue({
      content: "",
      exists: false,
      targetPath: "",
    });
    vi.mocked(api.saveTVMetadata).mockResolvedValue(record().metadata as never);
    const wrapper = shallowMount(
      kind === "movie" ? MovieInspector : TVShowInspector,
      {
        global: { stubs: inspectorStubs },
        props: {
          itemId: 1,
          selection: { kind: "show", showId: 1 },
          scanRevision: 0,
          csrfToken: "",
          labels,
        },
      },
    );

    const overview = () =>
      wrapper.findComponent({
        name: kind === "movie" ? "MovieOverviewTab" : "TVOverviewTab",
      });
    return { wrapper, fetchDetail, overview };
  }

  it("preserves edits across multiple terminal notifications and refreshes once after discard", async () => {
    const { wrapper, fetchDetail, overview } = setup();
    await flushPromises();
    await heroButton(wrapper, labels.edit).trigger("click");
    await flushPromises();
    overview().props("draft").title = "Unsaved title";
    await wrapper.setProps({ scanRevision: 1 });
    await wrapper.setProps({ scanRevision: 2 });
    expect(fetchDetail).toHaveBeenCalledTimes(3);
    expect(overview().props("draft").title).toBe("Unsaved title");
    await wrapper.setProps({ activeTab: "cast" });
    await wrapper.setProps({ activeTab: "overview" });
    expect(overview().props("draft").title).toBe("Unsaved title");
    expect(fetchDetail).toHaveBeenCalledTimes(3);
    fetchDetail.mockResolvedValue(record("Scanned") as never);
    await wrapper.get(".mobile-save-bar button:last-child").trigger("click");
    await flushPromises();
    expect(fetchDetail).toHaveBeenCalledTimes(4);
    expect(overview().props("draft").title).toBe("Scanned");
    wrapper.unmount();
  });

  it("retains a dirty draft in reading mode until explicit discard", async () => {
    const { wrapper, fetchDetail, overview } = setup();
    await flushPromises();
    const draft = overview().props("draft");
    draft.title = "Retained draft";
    fetchDetail.mockResolvedValue(record("Scanned") as never);
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(wrapper.find(".edit-title-input").exists()).toBe(false);
    expect(draft.title).toBe("Retained draft");
    await heroButton(wrapper, labels.edit).trigger("click");
    await heroButton(wrapper, labels.cancel).trigger("click");
    await flushPromises();
    expect(overview().props("draft").title).toBe("Scanned");
    wrapper.unmount();
  });

  it("does not overwrite edits started during an in-flight refresh", async () => {
    const { wrapper, fetchDetail, overview } = setup();
    await flushPromises();
    const pending = deferred<never>();
    fetchDetail.mockReturnValueOnce(pending.promise);
    const enteringEdit = heroButton(wrapper, labels.edit).trigger("click");
    await wrapper.setProps({ scanRevision: 1 });
    await enteringEdit;
    await wrapper.get(".edit-title-input").setValue("Keep me");
    pending.resolve(record("Stale response") as never);
    await flushPromises();
    expect(overview().props("draft").title).toBe("Keep me");
    await wrapper.get(".mobile-save-bar button:last-child").trigger("click");
    await flushPromises();
    expect(fetchDetail).toHaveBeenCalledTimes(3);
    wrapper.unmount();
  });

  it.each([false, true])(
    "keeps pending save alive (failure=%s)",
    async (fails) => {
      const { wrapper, fetchDetail, overview } = setup();
      await flushPromises();
      await heroButton(wrapper, labels.edit).trigger("click");
      await flushPromises();
      overview().props("draft").title = "Save draft";
      const save = deferred<never>();
      vi.mocked(api.previewNfo).mockResolvedValue(previewPlan);
      vi.mocked(
        kind === "movie" ? api.applyNfo : api.saveTVMetadata,
      ).mockReturnValueOnce(save.promise);
      await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
      await flushPromises();
      if (kind === "movie") {
        await wrapper.get("[role=dialog] .btn-primary").trigger("click");
        await flushPromises();
      }
      await wrapper.setProps({ scanRevision: 1 });
      await flushPromises();
      expect(fetchDetail).toHaveBeenCalledTimes(2);
      expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
      expect(overview().props("draft").title).toBe("Save draft");
      const retainedDraft = overview().props("draft");
      if (fails) save.reject(new Error("Save failed"));
      else save.resolve({} as never);
      await flushPromises();
      expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
      if (fails) {
        expect(fetchDetail).toHaveBeenCalledTimes(2);
        expect(retainedDraft.title).toBe("Save draft");
        expect(wrapper.find(".edit-title-input").exists()).toBe(true);
        expect(wrapper.text()).toContain("Save failed");
      } else {
        expect(wrapper.emitted("metadataSaved")).toHaveLength(1);
        expect(fetchDetail).toHaveBeenCalledTimes(4);
      }
      wrapper.unmount();
    },
  );

  it("refreshes clean details without unmounting workshops and clears deleted items", async () => {
    const { wrapper, fetchDetail, overview } = setup();
    await flushPromises();
    const original = overview().element;
    fetchDetail.mockResolvedValueOnce(record("Updated") as never);
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(overview().element).toBe(original);
    expect(overview().props("draft").title).toBe("Updated");
    fetchDetail.mockRejectedValueOnce(new RequestError("not found", 404));
    await wrapper.setProps({ scanRevision: 2 });
    await flushPromises();
    expect(overview().exists()).toBe(false);
    expect(wrapper.getComponent({ name: "InspectorToolbar" }).props("hasDetail")).toBe(false);
    expect(wrapper.text()).toContain("not found");
    wrapper.unmount();
  });

  it.each(["artwork", "files"] as const)(
    "defers refresh while %s owns previews/mutations",
    async (activeTab) => {
      const { wrapper, fetchDetail } = setup();
      await flushPromises();
      await wrapper.setProps({ activeTab, scanRevision: 1 });
      await flushPromises();
      expect(fetchDetail).toHaveBeenCalledTimes(2);
      await wrapper.setProps({ activeTab: "overview" });
      await flushPromises();
      expect(fetchDetail).toHaveBeenCalledTimes(3);
      wrapper.unmount();
    },
  );
  it.each([404, 500])(
    "retains dirty input and blocks writes on availability status %s, then revalidates",
    async (status) => {
      const { wrapper, fetchDetail, overview } = setup();
      await flushPromises();
      await heroButton(wrapper, labels.edit).trigger("click");
      await flushPromises();
      overview().props("draft").title = "Recoverable input";
      fetchDetail.mockRejectedValueOnce(
        new RequestError("request failed", status),
      );
      await wrapper.setProps({ scanRevision: 1 });
      await flushPromises();
      expect(overview().props("draft").title).toBe("Recoverable input");
      expect(wrapper.get(".mobile-save-bar .btn-primary").attributes("disabled")).toBeDefined();
      expect(wrapper.getComponent({ name: "MobileEditActions" }).props("writable")).toBe(false);
      expect(wrapper.get("[role=alert]").text()).toContain(
        status === 404 ? labels.scanTargetMissing : labels.scanTargetUncertain,
      );
      await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
      wrapper.getComponent({ name: "MobileEditActions" }).vm.$emit("save");
      if (kind === "movie") wrapper.getComponent({ name: "MovieInspectorHero" }).vm.$emit("scrape");
      else await heroButton(wrapper, labels.scrape).trigger("click");
      await flushPromises();
      expect(wrapper.findComponent({ name: "ScraperModal" }).exists()).toBe(false);
      expect(api.saveMetadata).not.toHaveBeenCalled();
      expect(api.saveTVMetadata).not.toHaveBeenCalled();
      expect(api.previewTVNfoPlans).not.toHaveBeenCalled();
      await wrapper.get("[role=alert] button").trigger("click");
      await flushPromises();
      expect(wrapper.get(".mobile-save-bar .btn-primary").attributes("disabled")).toBeUndefined();
      expect(overview().props("draft").title).toBe("Recoverable input");
      wrapper.unmount();
    },
  );

  it("ignores pending availability responses after unmount", async () => {
    const { wrapper, fetchDetail } = setup();
    await flushPromises();
    const pending = deferred<never>();
    fetchDetail.mockReturnValueOnce(pending.promise);
    await wrapper.setProps({ scanRevision: 1 });
    const signal = fetchDetail.mock.calls.at(-1)?.[1];
    wrapper.unmount();
    expect(signal?.aborted).toBe(true);
    pending.resolve(record("late") as never);
    await flushPromises();
    expect(fetchDetail).toHaveBeenCalledTimes(2);
  });
});

it("retains a dirty TV episode draft but blocks actions when only that episode disappears", async () => {
  const initial = {
    ...record(),
    episodes: [
      {
        id: 7,
        seasonNumber: 1,
        episodeStart: 1,
        fileSize: 1,
        relativePath: "Show.S01E01.mkv",
      },
    ],
  };
  vi.mocked(api.tvShowDetail)
    .mockResolvedValueOnce(initial as never)
    .mockResolvedValue(record() as never);
  vi.mocked(api.tvNfoRaw).mockResolvedValue({
    exists: false,
    content: "",
    targetPath: "",
  });
  const wrapper = shallowMount(TVShowInspector, {
    global: { stubs: inspectorStubs },
    props: {
      selection: { kind: "episode", showId: 1, episodeId: 7, seasonNumber: 1 },
      scanRevision: 0,
      csrfToken: "",
      labels,
    },
  });
  await flushPromises();

  await heroButton(wrapper, labels.edit).trigger("click");
  await flushPromises();
  const draft = wrapper.findComponent({ name: "TVOverviewTab" }).props("draft");
  draft.title = "Episode draft";
  await wrapper.setProps({ scanRevision: 1 });
  await flushPromises();
  expect(draft.title).toBe("Episode draft");
  expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true);
  expect(wrapper.get("[role=alert]").text()).toContain(
    "no longer in the library",
  );
  wrapper.unmount();
});

describe("TVShowInspector first-load selection ownership", () => {
  const episode = (episodeId = 7): api.TVSelection => ({
    kind: "episode",
    showId: 1,
    episodeId,
    seasonNumber: 1,
  });
  const showRecord = (title = "Current show") => ({
    ...record(title),
    episodes: [7, 8, 9].map((id) => ({
      id,
      seasonNumber: id === 9 ? 2 : 1,
      episodeStart: id - 6,
      relativePath: `Show.${id}.mkv`,
      fileSize: 1,
      sidecars: [],
    })),
  });
  function setup() {
    vi.mocked(api.tvNfoRaw).mockResolvedValue({
      content: "",
      exists: false,
      targetPath: "",
    });
    vi.mocked(api.mediaInspection).mockResolvedValue(null as never);
    const first = deferred<never>();
    const replacement = deferred<never>();
    vi.mocked(api.tvShowDetail)
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(replacement.promise)
      .mockResolvedValue(showRecord() as never);
    const wrapper = mount(TVShowInspector, {
      props: {
        selection: episode(),
        scanRevision: 0,
        csrfToken: "",
        labels,
      },
    });

    const overview = () => wrapper.findComponent({ name: "TVOverviewTab" });
    return { wrapper, overview, first, replacement };
  }

  describe.each(["episode", "season"] as const)(
    "switch to %s before first detail",
    (kind) => {
      it.each(["initial-first", "replacement-first"])(
        "populates pristine detail with %s settlement",
        async (order) => {
          const { wrapper, overview, first, replacement } = setup();
          try {
            await wrapper.setProps({
              selection:
                kind === "episode"
                  ? episode(8)
                  : { kind: "season", showId: 1, seasonNumber: 2 },
            });
            expect(api.tvShowDetail).toHaveBeenCalledTimes(2);
            const settleFirst = async () => {
              first.resolve(showRecord("Obsolete first load") as never);
              await flushPromises();
            };
            const settleReplacement = async () => {
              replacement.resolve(showRecord() as never);
              await flushPromises();
            };
            if (order === "initial-first") {
              await settleFirst();
              await settleReplacement();
            } else {
              await settleReplacement();
              await settleFirst();
            }
            expect(overview().exists()).toBe(true);
            expect(wrapper.get(".unit-path").text()).toContain("Current show");
            expect(overview().props("draft").title).toBe(kind === "episode" ? "Show.8.mkv" : "Season 2");
            expect(wrapper.text()).not.toContain("Obsolete first load");
            expect(wrapper.getComponent({ name: "InspectorToolbar" }).props("hasDetail")).toBe(true);
            expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(false);
            expect(overview().props("selectedUnitPath")).toBe(
              kind === "episode" ? "Show.8.mkv" : "",
            );
            // Subsequent detail changes remain usable, rather than requiring remount/reload.
            vi.mocked(api.tvShowDetail).mockResolvedValue(
              showRecord("Later detail") as never,
            );
            await wrapper.setProps({ scanRevision: 1 });
            await flushPromises();
            expect(wrapper.get(".unit-path").text()).toContain("Later detail");
          } finally {
            wrapper.unmount();
          }
        },
      );
    },
  );

  it("recovers pristine detail after initial failure, failed selection check and Retry", async () => {
    const { wrapper, overview, first, replacement } = setup();
    try {
      first.reject(new RequestError("Initial detail failed", 500));
      await flushPromises();
      expect(wrapper.text()).toContain("Initial detail failed");
      await wrapper.setProps({ selection: episode(8) });
      replacement.reject(new RequestError("Retry needed", 500));
      await flushPromises();
      expect(wrapper.find(".inspector-hero").exists()).toBe(false);
      expect(wrapper.vm.scrapeBlocked).toBe(true);
      await wrapper.get("[role=alert] button").trigger("click");
      await flushPromises();
      expect(overview().exists()).toBe(true);
      expect(wrapper.get(".unit-path").text()).toContain("Current show");
      expect(overview().props("draft").title).toBe("Show.8.mkv");
      expect(overview().props("selectedUnitPath")).toBe("Show.8.mkv");
      expect(wrapper.text()).not.toContain("Initial detail failed");
      expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(false);
      await wrapper.setProps({ selection: { kind: "show", showId: 1 } });
      await flushPromises();
      await heroButton(wrapper, labels.edit).trigger("click");
      await flushPromises();
      overview().props("draft").title = "Real unsaved draft";
      await wrapper.setProps({ selection: episode(7), scanRevision: 1 });
      await flushPromises();
      expect(overview().props("draft").title).toBe("Show.7.mkv");
      await wrapper.setProps({ selection: { kind: "show", showId: 1 } });
      await flushPromises();
      expect(overview().props("draft").title).toBe("Real unsaved draft");
    } finally {
      wrapper.unmount();
    }
  });
});

describe("same-show selection lifecycle", () => {
  const episode = (episodeId = 7, seasonNumber = 1) => ({
    kind: "episode" as const,
    showId: 1,
    episodeId,
    seasonNumber,
  });
  const showRecord = () => ({
    ...record(),
    episodes: [7, 8, 9].map((id) => ({
      id,
      seasonNumber: id === 9 ? 2 : 1,
      episodeStart: id - 6,
      relativePath: `Show.${id}.mkv`,
      fileSize: 1,
      sidecars: [],
    })),
  });
  async function setup() {
    vi.mocked(api.tvShowDetail).mockResolvedValue(showRecord() as never);
    const wrapper = shallowMount(TVShowInspector, {
      global: { stubs: inspectorStubs },
      props: {
        selection: episode(),
        scanRevision: 0,
        csrfToken: "",
        labels,
      },
    });
    await flushPromises();

    await heroButton(wrapper, labels.edit).trigger("click");
    await flushPromises();
    const draft = wrapper
      .findComponent({ name: "TVOverviewTab" })
      .props("draft");
    draft.title = "Keep same-show draft";
    return { wrapper, draft };
  }

  it.each([false, true])(
    "reschedules checking for E02 and ignores stale E01 failure=%s",
    async (fails) => {
      const { wrapper, draft } = await setup();
      const old = deferred<never>();
      const latest = deferred<never>();
      vi.mocked(api.tvShowDetail)
        .mockReturnValueOnce(old.promise)
        .mockReturnValueOnce(latest.promise);
      await wrapper.setProps({ scanRevision: 1 });
      await wrapper.setProps({ selection: episode(8) });
      expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true);
      if (fails) old.reject(new RequestError("old selection missing", 404));
      else old.resolve({ ...record(), episodes: [] } as never);
      await flushPromises();
      expect(api.tvShowDetail).toHaveBeenCalledTimes(3);
      expect(wrapper.text()).not.toContain("no longer in the library");
      expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true);
      latest.resolve(showRecord() as never);
      await flushPromises();
      expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(false);
      expect(draft.title).toBe("Keep same-show draft");
      expect(wrapper.find(".edit-title-input").exists()).toBe(true);
      wrapper.unmount();
    },
  );

  it.each(["episode", "season"] as const)(
    "does not carry missing status onto a valid %s",
    async (kind) => {
      const { wrapper, draft } = await setup();
      vi.mocked(api.tvShowDetail).mockResolvedValueOnce({
        ...record(),
        episodes: [],
      } as never);
      await wrapper.setProps({ scanRevision: 1 });
      await flushPromises();
      expect(wrapper.text()).toContain("no longer in the library");
      await wrapper.setProps({
        selection:
          kind === "episode"
            ? episode(8)
            : { kind: "season", showId: 1, seasonNumber: 2 },
      });
      await flushPromises();
      expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(false);
      expect(draft.title).toBe("Keep same-show draft");
      wrapper.unmount();
    },
  );

  it("does not apply mutation detail data after same-show navigation", async () => {
    const { wrapper, draft } = await setup();
    vi.mocked(api.saveTVMetadata).mockResolvedValue({} as never);
    const detail = deferred<never>();
    vi.mocked(api.tvShowDetail).mockReturnValueOnce(detail.promise);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    await wrapper.setProps({ selection: episode(8) });
    await flushPromises();
    detail.resolve({
      ...showRecord(),
      metadata: { title: "Obsolete mutation result" },
    } as never);
    await flushPromises();
    expect(draft.title).toBe("Keep same-show draft");
    expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
    expect(wrapper.emitted("metadataSaved")).toHaveLength(1);
    wrapper.unmount();
  });

  it("ignores a pending mutation on disposal", async () => {
    const { wrapper } = await setup();
    const mutation = deferred<never>();
    vi.mocked(api.saveTVMetadata).mockReturnValueOnce(mutation.promise);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    wrapper.unmount();
    mutation.reject(new Error("late save failure"));
    await flushPromises();
    expect(api.tvShowDetail).toHaveBeenCalledTimes(1);
    expect(wrapper.emitted("metadataSaved")).toBeUndefined();
  });

  it("coalesces rapid episode/season switches and disposal stops queued checks", async () => {
    const { wrapper } = await setup();
    const old = deferred<never>();
    vi.mocked(api.tvShowDetail).mockReturnValueOnce(old.promise);
    await wrapper.setProps({ scanRevision: 1 });
    await wrapper.setProps({ selection: episode(8) });
    await wrapper.setProps({
      selection: { kind: "season", showId: 1, seasonNumber: 2 },
    });
    const signal = vi.mocked(api.tvShowDetail).mock.calls.at(-1)?.[1];
    wrapper.unmount();
    expect(signal?.aborted).toBe(true);
    old.reject(new RequestError("late", 404));
    await flushPromises();
    expect(api.tvShowDetail).toHaveBeenCalledTimes(2);
  });

  it.each(["save", "episode scrape", "season scrape", "candidate"] as const)(
    "releases token-owned busy state after %s across selection changes",
    async (operation) => {
      for (const fails of [false, true]) {
        vi.clearAllMocks();
        const { wrapper } = await setup();
        if (operation === "season scrape") {
          await wrapper.setProps({
            selection: { kind: "season", showId: 1, seasonNumber: 1 },
          });
          await flushPromises();
        }
        const mutate = vi.mocked(
          operation === "save"
            ? api.saveTVMetadata
            : operation === "episode scrape"
              ? api.scrapeTVEpisode
              : operation === "season scrape"
                ? api.scrapeTVSeason
                : api.selectTVShowCandidate,
        );
        const old = deferred<never>();
        mutate.mockReturnValueOnce(old.promise);
        if (operation === "candidate") {
          await wrapper.setProps({ selection: { kind: "show", showId: 1 } });
          await flushPromises();
          await heroButton(wrapper, labels.scrape).trigger("click");
          wrapper.getComponent({ name: "ScraperModal" }).vm.$emit("select", { id: "candidate" });
        } else if (operation === "save") {
          await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
        } else {
          await heroButton(wrapper, labels.scrape).trigger("click");
        }
        await flushPromises();
        expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
        await wrapper.setProps({ selection: episode(8) });
        await flushPromises();
        // A late child event must also respect the pending operation.
        expect(wrapper.get(".mobile-save-bar .btn-primary").attributes("disabled")).toBeDefined();
        wrapper.getComponent({ name: "MobileEditActions" }).vm.$emit("save");
        await flushPromises();
        expect(api.saveTVMetadata).toHaveBeenCalledTimes(
          operation === "save" ? 1 : 0,
        );
        if (fails) old.reject(new Error("old mutation failed"));
        else old.resolve({} as never);
        await flushPromises();
        expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
        expect(wrapper.emitted("metadataSaved") ?? []).toHaveLength(fails ? 0 : 1);
        expect(wrapper.text()).not.toContain("old mutation failed");
        const newer = deferred<never>();
        vi.mocked(api.saveTVMetadata).mockReturnValueOnce(newer.promise);
        await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
        await flushPromises();
        expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
        await wrapper.setProps({ scanRevision: 1 });
        await flushPromises();
        expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
        newer.resolve({} as never);
        await flushPromises();
        expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
        expect(wrapper.emitted("metadataSaved")).toHaveLength(fails ? 1 : 2);
        wrapper.unmount();
      }
    },
  );
});

describe("movie preview and confirmation availability ordering", () => {
  async function setup() {
    vi.mocked(api.mediaDetail).mockResolvedValue(record() as never);
    vi.mocked(api.applyNfo).mockResolvedValue({ ...previewPlan, state: "applied", metadataSaved: true, nfoWritten: true });
    const wrapper = shallowMount(MovieInspector, {
      global: { stubs: inspectorStubs },
      props: { itemId: 1, scanRevision: 0, csrfToken: "", labels },
    });
    await flushPromises();

    await heroButton(wrapper, labels.edit).trigger("click");
    await flushPromises();
    const draft = wrapper
      .findComponent({ name: "MovieOverviewTab" })
      .props("draft");
    draft.title = "Save draft";
    const preview = deferred<api.WritePlan>();
    const check = deferred<never>();
    vi.mocked(api.previewNfo).mockReturnValueOnce(preview.promise);
    await wrapper.get(".mobile-save-bar .btn-primary").trigger("click");
    await flushPromises();
    vi.mocked(api.mediaDetail).mockReturnValueOnce(check.promise);
    await wrapper.setProps({ scanRevision: 1 });
    preview.resolve(previewPlan);
    await flushPromises();
    expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
    expect(api.saveMetadata).not.toHaveBeenCalled();
    return { wrapper, draft, check };
  }

  it("waits for an independent check then writes exactly once without waiting for draft replacement", async () => {
    const { wrapper, check } = await setup();
    check.resolve(record() as never);
    await flushPromises();
    expect(api.previewNfo).toHaveBeenCalledTimes(1);
    expect(api.previewNfo).toHaveBeenCalledWith(
      "",
      1,
      expect.objectContaining({ title: "Save draft" }),
    );
    expect(api.applyNfo).not.toHaveBeenCalled();
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
    await flushPromises();
    expect(api.applyNfo).toHaveBeenCalledTimes(1);
    expect(wrapper.getComponent({ name: "MovieInspectorHero" }).props("isSaving")).toBe(false);
    expect(wrapper.emitted("metadataSaved")).toHaveLength(1);
    wrapper.unmount();
  });

  it.each([404, 500])(
    "blocks confirmation after unavailable check %s",
    async (status) => {
      const { wrapper, draft, check } = await setup();
      check.reject(new RequestError("unavailable", status));
      await flushPromises();
      expect(api.saveMetadata).not.toHaveBeenCalled();
      expect(api.applyNfo).not.toHaveBeenCalled();
      expect(wrapper.find("[role=dialog]").exists()).toBe(false);
      expect(wrapper.text()).toContain(status === 404 ? labels.scanTargetMissing : labels.scanTargetUncertain);
      expect(draft.title).toBe("Save draft");
      expect(wrapper.find(".edit-title-input").exists()).toBe(true);
      expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
      expect(wrapper.emitted("metadataSaved")).toBeUndefined();
      wrapper.unmount();
    },
  );

  it("waits through a superseding scan check before deciding availability", async () => {
    const { wrapper, check } = await setup();
    const latest = deferred<never>();
    vi.mocked(api.mediaDetail).mockReturnValueOnce(latest.promise);
    await wrapper.setProps({ scanRevision: 2 });
    check.resolve(record() as never);
    await flushPromises();
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(true);
    latest.resolve(record() as never);
    await flushPromises();
    expect(api.previewNfo).toHaveBeenCalledTimes(1);
    expect(api.applyNfo).not.toHaveBeenCalled();
    await wrapper.get("[role=dialog] .btn-primary").trigger("click");
    await flushPromises();
    expect(api.applyNfo).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("blocks confirmation when the availability deadline aborts", async () => {
    vi.useFakeTimers();
    const { wrapper, check } = await setup();
    const signal = vi.mocked(api.mediaDetail).mock.calls.at(-1)?.[1];
    signal?.addEventListener("abort", () =>
      check.reject(new DOMException("Aborted", "AbortError")),
    );
    await vi.advanceTimersByTimeAsync(15_000);
    await flushPromises();
    expect(signal?.aborted).toBe(true);
    expect(wrapper.find(".mobile-save-bar .btn-outline:disabled").exists()).toBe(false);
    expect(wrapper.text()).toContain(labels.scanTargetUncertain);
    expect(wrapper.find("[role=dialog]").exists()).toBe(false);
    expect(api.saveMetadata).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("disposal settles the waiting continuation without writing or late refresh", async () => {
    const { wrapper, check } = await setup();
    wrapper.unmount();
    await flushPromises();
    check.resolve(record() as never);
    await flushPromises();
    expect(api.saveMetadata).not.toHaveBeenCalled();
    expect(api.applyNfo).not.toHaveBeenCalled();
    expect(api.mediaDetail).toHaveBeenCalledTimes(2);
    expect(wrapper.emitted("metadataSaved")).toBeUndefined();
  });
});
