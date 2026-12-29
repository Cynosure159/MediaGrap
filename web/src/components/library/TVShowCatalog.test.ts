import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import * as api from "@/api/library";
import { showDetail } from "./test/inspectorFixtures";
import TVShowCatalog from "./TVShowCatalog.vue";

describe("TVShowCatalog", () => {
  it("uses refreshed metadata titles for rows, tooltips and search while retaining filename hints", async () => {
    const show = {
      id: 1,
      sourceId: 1,
      relativePath: "Original Folder",
      titleHint: "Original Name",
      yearHint: null,
      seasonCount: 1,
      episodeCount: 1,
    };
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: [show],
        selected: null,
        activeJob: undefined,
        labels: {},
      },
    });
    expect(wrapper.get(".title-primary").text()).toBe("Original Name");
    await wrapper.setProps({ items: [{ ...show, title: "刮削后的剧名" }] });
    expect(wrapper.get(".title-primary").text()).toBe("刮削后的剧名");
    expect(wrapper.get(".title-primary").attributes("title")).toBe(
      "刮削后的剧名",
    );
    await wrapper.get("input").setValue("刮削后的剧名");
    expect(wrapper.find(".title-primary").exists()).toBe(true);
    await wrapper.get("input").setValue("Original Name");
    expect(wrapper.find(".title-primary").exists()).toBe(true);
    wrapper.unmount();
  });

  it("moves between show rows with list keys and opens the row actions menu", async () => {
    const shows = [
      { id: 1, sourceId: 1, relativePath: "North Letter", titleHint: "North Letter", yearHint: 2020, seasonCount: 1, episodeCount: 1 },
      { id: 2, sourceId: 1, relativePath: "South Market", titleHint: "South Market", yearHint: 2021, seasonCount: 2, episodeCount: 4 },
    ];
    const wrapper = mount(TVShowCatalog, {
      attachTo: document.body,
      props: {
        items: shows,
        selected: null,
        activeJob: undefined,
        labels: { contextMore: "More actions" },
      },
    });

    await wrapper.findAll(".row-more-button")[0]!.trigger("keydown", { key: "ArrowDown" });
    expect(wrapper.emitted("select")).toEqual([[{ kind: "show", showId: 2 }]]);
    expect(document.activeElement).toBe(wrapper.findAll(".media-row .row-select")[1]!.element);

    await wrapper.findAll(".row-more-button")[0]!.trigger("click");
    expect(document.body.querySelector('[role="menu"]')).not.toBeNull();
    wrapper.unmount();
  });

  it("navigates the expanded tree and opens episode actions without selecting the row", async () => {
    const detail = vi.spyOn(api, "tvShowDetail").mockResolvedValue(showDetail);
    const wrapper = mount(TVShowCatalog, {
      attachTo: document.body,
      props: {
        items: [showDetail.show],
        selected: null,
        activeJob: undefined,
        labels: { contextMore: "更多操作", contextOpenFiles: "文件审计" },
      },
    });
    try {
      await wrapper.get(".tree-chevron-btn").trigger("click");
      await flushPromises();
      const show = wrapper.get(".media-row .row-select");
      const season = wrapper.get(".season-row");
      const episode = wrapper.get(".episode-row .row-select");
      const more = wrapper.get(".episode-row .row-more-button");
      const selection = { kind: "episode", showId: 1, seasonNumber: 0, episodeId: 3 };
      expect(more.attributes("aria-label")).toBe("更多操作");
      await more.trigger("click");
      expect(wrapper.emitted("select")).toBeUndefined();
      const files = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'))
        .find(item => item.textContent === "文件审计");
      expect(files).toBeDefined();
      files!.click();
      expect(wrapper.emitted("openTab")).toEqual([[selection, "files"]]);

      await show.trigger("keydown", { key: "ArrowDown" });
      expect(document.activeElement).toBe(season.element);
      await season.trigger("keydown", { key: "End" });
      expect(document.activeElement).toBe(episode.element);
      await episode.trigger("keydown", { key: "Home" });
      expect(document.activeElement).toBe(show.element);
      expect(wrapper.emitted("select")).toEqual([
        [{ kind: "season", showId: 1, seasonNumber: 0 }],
        [selection],
        [{ kind: "show", showId: 1 }],
      ]);
    } finally {
      wrapper.unmount();
      detail.mockRestore();
    }
  });

  it("queues a scan when the refresh button is clicked", async () => {
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: [],
        selected: null,
        activeJob: undefined,
        labels: { refresh: "Refresh", tvShows: "TV shows" },
      },
    });

    await wrapper.get('[title="Refresh"]').trigger("click");

    expect(wrapper.emitted("scan")).toHaveLength(1);
  });

  it("disables and spins the refresh button while a scan is active", async () => {
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: [],
        selected: null,
        activeJob: {
          id: 6,
          kind: "scan",
          state: "running",
          progressCurrent: 1500,
          progressTotal: 3000,
          message: "Indexing media files",
          errorMessage: "",
        },
        scanning: true,
        labels: {
          scanningLibrary: "Scanning library…",
          refresh: "Refresh",
          tvShows: "TV shows",
          jobKind_scan: "Library scan",
          jobState_running: "Running",
          jobProcessedCount: "{count} processed",
        },
      },
    });

    const button = wrapper.get('[title="Scanning library…"]');
    expect(button.attributes("disabled")).toBeDefined();
    expect(button.attributes("aria-busy")).toBe("true");
    expect(button.classes()).toContain("scanning");
    expect(wrapper.text()).toContain("Library scan · #6");
    expect(wrapper.text()).toContain("1,500 / 3,000 · 50%");
  });

  it("scrolls active TV show into view when selected or items change", async () => {
    const shows = Array.from({ length: 20 }, (_, i) => ({
      id: i + 1,
      sourceId: 1,
      relativePath: `Show ${i + 1}`,
      titleHint: `Show ${i + 1}`,
      yearHint: 2024,
      seasonCount: 1,
      episodeCount: 1,
    }));
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: shows,
        selected: null,
        activeJob: undefined,
        labels: {},
      },
    });

    const list = wrapper.get(".catalog-list");
    Object.defineProperty(list.element, "clientHeight", {
      value: 400,
      configurable: true,
    });
    let scrolledTop = 0;
    Object.defineProperty(list.element, "scrollTop", {
      get: () => scrolledTop,
      set: (val: number) => { scrolledTop = val; },
      configurable: true,
    });

    await wrapper.setProps({ selected: { kind: "show", showId: 15 } });
    await new Promise((r) => setTimeout(r, 10));
    wrapper.unmount();
  });

  it("displays scraped metadata year over yearHint in TV rows", async () => {
    const show = {
      id: 1,
      sourceId: 1,
      relativePath: "Breaking Bad",
      titleHint: "Breaking Bad",
      yearHint: null,
      year: null as number | null,
      seasonCount: 5,
      episodeCount: 62,
    };
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: [show],
        selected: null,
        activeJob: undefined,
        labels: {},
      },
    });
    expect(wrapper.get(".year-txt").text()).toBe("—");
    await wrapper.setProps({ items: [{ ...show, year: 2008 }] });
    expect(wrapper.get(".year-txt").text()).toBe("2008");
    wrapper.unmount();
  });

  it("keeps scroll position when items refresh after the active show was already scrolled", async () => {
    const shows = Array.from({ length: 20 }, (_, i) => ({
      id: i + 1,
      sourceId: 1,
      relativePath: `Show ${i + 1}`,
      titleHint: `Show ${i + 1}`,
      yearHint: 2024,
      seasonCount: 1,
      episodeCount: 1,
    }));
    const wrapper = mount(TVShowCatalog, {
      props: {
        items: shows,
        selected: { kind: "show", showId: 1 },
        activeJob: undefined,
        labels: {},
      },
    });
    const list = wrapper.get(".catalog-list");
    Object.defineProperty(list.element, "clientHeight", {
      value: 400,
      configurable: true,
    });
    let scrolledTop = 0;
    Object.defineProperty(list.element, "scrollTop", {
      get: () => scrolledTop,
      set: (val: number) => { scrolledTop = val; },
      configurable: true,
    });

    await new Promise((r) => setTimeout(r, 10));
    scrolledTop = 900;

    await wrapper.setProps({ items: [...shows], selected: { kind: "show", showId: 1 } });
    await new Promise((r) => setTimeout(r, 10));
    expect(scrolledTop).toBe(900);
    wrapper.unmount();
  });

  it("opens right-click context menu on TV show row and requires two-step confirmation for delete", async () => {
    const show = {
      id: 7,
      sourceId: 1,
      relativePath: "Breaking Bad",
      titleHint: "Breaking Bad",
      yearHint: 2008,
      seasonCount: 5,
      episodeCount: 62,
    };
    const wrapper = mount(TVShowCatalog, {
      attachTo: document.body,
      props: {
        items: [show],
        selected: null,
        activeJob: undefined,
        labels: {
          contextRemoveIndex: "Remove from library",
          contextRemoveConfirm: "Confirm remove (DB only)",
        },
      },
    });

    await wrapper.get(".media-row").trigger("contextmenu", { clientX: 80, clientY: 90 });
    const items = document.body.querySelectorAll('[role="menuitem"]');
    expect(items.length).toBe(8);

    (items[7] as HTMLButtonElement).click();
    await wrapper.vm.$nextTick();
    expect(wrapper.emitted("deleteShow")).toBeUndefined();

    (document.body.querySelectorAll('[role="menuitem"]')[7] as HTMLButtonElement).click();
    await wrapper.vm.$nextTick();
    expect(wrapper.emitted("deleteShow")).toEqual([[7]]);
    wrapper.unmount();
  });
});
