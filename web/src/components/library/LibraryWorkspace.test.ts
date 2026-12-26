import { flushPromises, mount } from "@vue/test-utils";
import { shallowRef } from "vue";
import { describe, expect, it, vi } from "vitest";
import { useLibrary } from "@/composables/useLibrary";
import LibraryWorkspace from "./LibraryWorkspace.vue";
import TVShowCatalog from "./TVShowCatalog.vue";
import { heroButton, labels } from "./test/inspectorControls";
import * as api from "@/api/library";
import { showDetail } from "./test/inspectorFixtures";

vi.mock("@/composables/useLibrary", () => ({ useLibrary: vi.fn() }));

describe("catalog scanning", () => {
  it("renders and clears terminal errors outside the split panes", async () => {
    const error = shallowRef<string | null>("Scan failed");
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(false),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      jobItems: shallowRef([]),
      error,
      hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
      refresh: vi.fn(),
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: { csrfToken: "", username: "", labels: {} },
      global: { stubs: { MediaCatalog: true, MovieInspector: true } },
    });
    expect(wrapper.get(".workspace-alert").text()).toBe("Scan failed");
    expect(wrapper.find(".split-pane-layout [role=alert]").exists()).toBe(
      false,
    );
    error.value = null;
    await flushPromises();
    expect(wrapper.find("[role=alert]").exists()).toBe(false);
    expect(wrapper.find(".split-pane-layout").exists()).toBe(true);
    wrapper.unmount();
  });
  it("uses title as the catalog sort default when the URL has no sort", async () => {
    localStorage.setItem("mediagrap.sort.movies", "year");
    const refresh = vi.fn();
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(false),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      jobItems: shallowRef([]),
      error: shallowRef(null),
      hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
      refresh,
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: { mediaKind: "movies", csrfToken: "", username: "", labels: {} },
      global: {
        stubs: {
          MediaCatalog: { name: "MediaCatalog", props: ["initialOptions"], template: "<div />" },
          MovieInspector: true,
        },
      },
    });
    await flushPromises();
    expect(refresh).toHaveBeenCalledWith("", { filter: "all", sort: "title" });
    expect(wrapper.getComponent({ name: "MediaCatalog" }).props("initialOptions")).toEqual({ filter: "all", sort: "title" });
    localStorage.removeItem("mediagrap.sort.movies");
    wrapper.unmount();
  });
  it("refreshes the TV list when a save finishes after switching shows", async () => {
    const refreshTVShows = vi.fn();
    const detail = vi.spyOn(api, "tvShowDetail").mockImplementation(async (id) => ({
      show: { id, sourceId: 1, relativePath: `Show ${id}`, titleHint: `Show ${id}`, yearHint: null, episodeCount: 1, seasonCount: 1 },
      episodes: [], artwork: [], writable: true, metadataOrigin: "draft",
      metadata: { showId: id, title: `Show ${id}`, overview: "", provider: "manual", providerId: "", originalTitle: "", year: null, genres: [], posterUrl: "", backdropUrl: "", rating: null, votes: null, status: "", network: "", cast: [], episodes: [] },
    }));
    const raw = vi.spyOn(api, "tvNfoRaw").mockResolvedValue({ exists: false, targetPath: "", content: "" });
    let finish!: () => void;
    const save = vi.spyOn(api, "saveTVMetadata").mockImplementation((_csrf, edit) =>
      new Promise(resolve => { finish = () => resolve(edit); }),
    );
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(false),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      jobItems: shallowRef([]),
      error: shallowRef(null),
      hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
      refresh: vi.fn(),
      refreshTVShows,
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: {
        mediaKind: "shows", csrfToken: "csrf", username: "", labels,
        selectedTvSelection: { kind: "show", showId: 1 },
      },
      global: { stubs: { TVShowCatalog: true } },
    });
    try {
      await flushPromises();
      await heroButton(wrapper, labels.edit).trigger("click");
      await wrapper.get(".edit-title-input").setValue("New title");
      await heroButton(wrapper, labels.saveToLibrary).trigger("click");
      expect(save).toHaveBeenCalledExactlyOnceWith("csrf", { kind: "show", showId: 1, title: "New title", overview: "" });
      await wrapper.setProps({ selectedTvSelection: { kind: "show", showId: 2 } });
      await flushPromises();
      expect(wrapper.get("h1.main-title").text()).toBe("Show 2");
      expect(refreshTVShows).not.toHaveBeenCalled();
      finish();
      await flushPromises();
      expect(refreshTVShows).toHaveBeenCalledExactlyOnceWith("");
      expect(detail.mock.calls.map(([id]) => id)).toEqual([1, 2]);
      expect(wrapper.get("h1.main-title").text()).toBe("Show 2");
      expect(wrapper.find(".saved-message").exists()).toBe(false);
    } finally {
      wrapper.unmount();
      save.mockRestore();
      raw.mockRestore();
      detail.mockRestore();
    }
  });
  it("shares one TV detail request between the expanded catalog row and inspector", async () => {
    const detailRequest = vi.spyOn(api, "tvShowDetail").mockResolvedValue(structuredClone(showDetail));
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(false),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([showDetail.show]),
      jobItems: shallowRef([]),
      error: shallowRef(null),
      hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
      refresh: vi.fn(),
      refreshTVShows: vi.fn(),
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: {
        mediaKind: "shows", csrfToken: "csrf", username: "admin", labels,
        selectedTvSelection: { kind: "show", showId: showDetail.show.id },
      },
    });
    try {
      await flushPromises();
      expect(detailRequest).toHaveBeenCalledExactlyOnceWith(showDetail.show.id);
    } finally {
      wrapper.unmount();
      detailRequest.mockRestore();
    }
  });
  it("closes the selected show when deleting its final episode", async () => {
    const remove = vi.spyOn(api, "deleteMediaItem").mockResolvedValue({ deleted: true, id: 10 });
    vi.mocked(useLibrary).mockReturnValue({
      scanRevision: shallowRef(0),
      jobItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
      error: shallowRef(null),
      refresh: vi.fn(),
      refreshTVShows: vi.fn(),
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: {
        mediaKind: "shows", csrfToken: "csrf", username: "", labels: {},
        selectedTvSelection: { kind: "episode", showId: 1, seasonNumber: 1, episodeId: 10 },
      },
      global: { stubs: { TVShowCatalog: true, TVShowInspector: true } },
    });
    wrapper.getComponent(TVShowCatalog).vm.$emit("deleteEpisode", 10, 1);
    await flushPromises();
    expect(remove).toHaveBeenCalledWith("csrf", 10);
    expect(wrapper.emitted("closeSelection")).toHaveLength(1);
    wrapper.unmount();
    remove.mockRestore();
  });
  it("prioritizes a running scan over newer queued jobs and passes active job counts", async () => {
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(true),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      jobItems: shallowRef([
        { id: 9, kind: "scan", state: "queued", progressCurrent: 0, progressTotal: 0, message: "Retry queued", errorMessage: "" },
        { id: 8, kind: "scan", state: "running", progressCurrent: 1200, progressTotal: 1500, message: "Indexing media files", errorMessage: "" },
        { id: 10, kind: "artwork_download", state: "succeeded", progressCurrent: 1, progressTotal: 1, message: "done", errorMessage: "" },
      ]),
      error: shallowRef(null),
      hasSources: shallowRef(true),
      refresh: vi.fn(),
    } as unknown as ReturnType<typeof useLibrary>);
    const wrapper = mount(LibraryWorkspace, {
      props: { mediaKind: "shows", csrfToken: "", username: "", labels: {} },
      global: {
        stubs: {
          TVShowCatalog: {
            props: ["labels", "activeJob", "scanning", "queuedCount", "activeJobCount"],
            template: "<div />",
          },
          TVShowInspector: true,
        },
      },
    });
    const catalog = wrapper.getComponent(TVShowCatalog);
    expect(catalog.props("activeJob")).toMatchObject({ id: 8, state: "running" });
    expect(catalog.props("scanning")).toBe(true);
    expect(catalog.props("queuedCount")).toBe(1);
    expect(catalog.props("activeJobCount")).toBe(2);
    wrapper.unmount();
  });

  it.each(["movies", "shows"] as const)(
    "scans all enabled sources from %s without duplicate clicks",
    async (mediaKind) => {
      let finish!: () => void;
      const scan = vi
        .fn()
        .mockImplementationOnce(
          () =>
            new Promise<void>((resolve) => {
              finish = resolve;
            }),
        )
        .mockResolvedValue(undefined);
      const scanRevision = shallowRef(0);
      vi.mocked(useLibrary).mockReturnValue({
        scanning: shallowRef(false),
        scanRevision,
        sourceItems: shallowRef([
          { id: 1, enabled: true },
          { id: 2, enabled: true },
          { id: 3, enabled: false },
        ]),
        mediaItems: shallowRef([]),
        tvShowItems: shallowRef([]),
        jobItems: shallowRef([]),
        error: shallowRef(null),
        hasSources: shallowRef(true),
      sourcesLoaded: shallowRef(true),
      sourcesError: shallowRef(null),
        refresh: vi.fn(),
        scan,
      } as unknown as ReturnType<typeof useLibrary>);
      const catalog = {
        props: ["labels"],
        emits: ["scan"],
        template: "<button @click=\"$emit('scan')\">Scan</button>",
      };
      const inspectorMounted = vi.fn();
      const inspector = {
        props: ["labels"],
        setup() {
          inspectorMounted();
          return {};
        },
        template: "<div />",
      };
      const wrapper = mount(LibraryWorkspace, {
        props: { mediaKind, csrfToken: "csrf", username: "admin", labels: {} },
        global: {
          stubs: {
            MediaCatalog: catalog,
            TVShowCatalog: catalog,
            MovieInspector: inspector,
            TVShowInspector: inspector,
          },
        },
      });
      await flushPromises();
      await wrapper.get("button").trigger("click");
      await wrapper.get("button").trigger("click");
      expect(scan).toHaveBeenCalledTimes(1);
      expect(inspectorMounted).toHaveBeenCalledTimes(1);
      finish();
      await flushPromises();
      expect(inspectorMounted).toHaveBeenCalledTimes(1);
      scanRevision.value++;
      await flushPromises();
      expect(inspectorMounted).toHaveBeenCalledTimes(1);
      expect(scan.mock.calls).toEqual([
        [1, ""],
        [2, ""],
      ]);
      wrapper.unmount();
    },
  );

  function mockWorkspaceSources(overrides: Record<string, unknown>) {
    vi.mocked(useLibrary).mockReturnValue({
      scanning: shallowRef(false),
      scanRevision: shallowRef(0),
      sourceItems: shallowRef([]),
      mediaItems: shallowRef([]),
      tvShowItems: shallowRef([]),
      jobItems: shallowRef([]),
      error: shallowRef(null),
      sourcesLoaded: shallowRef(false),
      sourcesError: shallowRef(null),
      hasSources: shallowRef(false),
      refresh: vi.fn(),
      ...overrides,
    } as unknown as ReturnType<typeof useLibrary>);
  }

  it("shows a loading state instead of onboarding while sources load", () => {
    mockWorkspaceSources({});
    const wrapper = mount(LibraryWorkspace, {
      props: { csrfToken: "", username: "", labels: {} },
      global: { stubs: { MediaCatalog: true, MovieInspector: true } },
    });
    expect(wrapper.find(".source-onboarding").exists()).toBe(true);
    expect(wrapper.text()).toContain("Loading library");
    expect(wrapper.text()).not.toContain("Add your first media folder");
    wrapper.unmount();
  });

  it("shows a retry state instead of onboarding when sources fail to load", async () => {
    const refresh = vi.fn();
    mockWorkspaceSources({
      sourcesError: shallowRef("Unable to load sources"),
      refresh,
    });
    const wrapper = mount(LibraryWorkspace, {
      props: { csrfToken: "", username: "", labels: {} },
      global: { stubs: { MediaCatalog: true, MovieInspector: true } },
    });
    expect(wrapper.text()).toContain("Unable to load media sources");
    expect(wrapper.text()).not.toContain("Add your first media folder");
    await wrapper.get(".source-load-state button").trigger("click");
    expect(refresh).toHaveBeenCalled();
    wrapper.unmount();
  });

  it("shows onboarding only once sources loaded empty", () => {
    mockWorkspaceSources({ sourcesLoaded: shallowRef(true) });
    const wrapper = mount(LibraryWorkspace, {
      props: { csrfToken: "", username: "", labels: {} },
      global: { stubs: { MediaCatalog: true, MovieInspector: true } },
    });
    expect(wrapper.text()).toContain("Add your first media folder");
    expect(wrapper.find(".loading-inline").exists()).toBe(false);
    wrapper.unmount();
  });
});
