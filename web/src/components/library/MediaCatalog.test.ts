import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import MediaCatalog from "./MediaCatalog.vue";
import contextMenuSource from "./CatalogContextMenu.vue?raw";

const movies = Array.from({ length: 500 }, (_, i) => ({
  id: i + 1,
  sourceId: 1,
  relativePath: `Movie${i}.mkv`,
  titleHint: `Movie ${i}`,
  title: `Movie ${i}`,
  yearHint: 2024,
  fileSize: 1,
  modifiedAt: "",
  sidecars: [],
  posterUrl: "/poster.jpg",
}));

describe("MediaCatalog", () => {
  it("applies missing asset shortcuts to the catalog query", async () => {
    const wrapper = mount(MediaCatalog, { props: {
      items: [{ ...movies[0]!, posterUrl: "", sidecars: [{ kind: "nfo", relativePath: "Movie0.nfo", valid: false }] }], selectedId: null, activeJob: undefined,
      labels: { posterMissing: "Missing poster", nfoMissing: "Missing NFO", filterAll: "All" },
    } });
    expect(wrapper.get(".missing-poster").text()).toBe("Missing poster");
    expect(wrapper.get(".status-dots .dot").attributes("title")).toBe("Missing NFO");
    const filters = wrapper.findAll(".catalog-quick-filters button");
    await filters[1]!.trigger("click");
    expect(wrapper.emitted("search")?.at(-1)).toEqual(["", { filter: "poster_missing", sort: "title" }]);
    await filters[2]!.trigger("click");
    expect(wrapper.emitted("search")?.at(-1)).toEqual(["", { filter: "nfo_missing", sort: "title" }]);
    wrapper.unmount();
  });

  it("keeps a remote poster marked missing until a local poster exists", () => {
    const wrapper = mount(MediaCatalog, { props: {
      items: [{ ...movies[0]!, posterUrl: "https://image.example/poster.jpg", localPoster: false }],
      selectedId: null,
      activeJob: undefined,
      labels: { posterMissing: "Missing poster", posterReady: "Poster Complete" },
    } });

    expect(wrapper.get(".missing-poster").text()).toBe("Missing poster");
    expect(wrapper.findAll(".status-dots .dot")[1]!.attributes("title")).toBe("Missing poster");
    wrapper.unmount();
  });

  it("uses the URL-provided title sort over a saved local sort", async () => {
    localStorage.setItem("mediagrap.sort.movies", "year");
    const wrapper = mount(MediaCatalog, {
      props: {
        items: movies.slice(0, 1),
        selectedId: null,
        activeJob: undefined,
        initialOptions: { filter: "all", sort: "title" },
        labels: { filterByStatus: "Filter", sortTitle: "Title", sortYear: "Year" },
      },
    });

    try {
      await wrapper.get('[title="Filter"]').trigger("click");
      const choices = wrapper.findAll(".popover-item");
      const titleChoice = choices.find(choice => choice.text() === "Title");
      const yearChoice = choices.find(choice => choice.text() === "Year");
      expect(titleChoice?.classes()).toContain("active");
      expect(yearChoice?.classes()).not.toContain("active");
    } finally {
      localStorage.removeItem("mediagrap.sort.movies");
      wrapper.unmount();
    }
  });

  it("moves selection with list keys and opens the row actions menu", async () => {
    const wrapper = mount(MediaCatalog, {
      attachTo: document.body,
      props: {
        items: movies.slice(0, 3),
        selectedId: null,
        activeJob: undefined,
        labels: { contextMore: "More actions" },
      },
    });

    const rows = wrapper.findAll(".media-row");
    await wrapper.findAll(".row-more-button")[0]!.trigger("keydown", { key: "ArrowDown" });
    expect(wrapper.emitted("select")).toEqual([[2]]);
    await rows[1]!.trigger("keydown", { key: "End" });
    expect(wrapper.emitted("select")).toEqual([[2], [3]]);

    await wrapper.findAll(".row-more-button")[0]!.trigger("click");
    expect(document.body.querySelector('[role="menu"]')).not.toBeNull();
    expect(document.body.querySelector('[role="menuitem"]')?.textContent).toContain("Auto-scrape");
    document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await wrapper.vm.$nextTick();
    wrapper.unmount();
  });

  it("keeps context menu actions at least 44px tall on a phone viewport", async () => {
    const previousWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    const wrapper = mount(MediaCatalog, {
      attachTo: document.body,
      props: {
        items: movies.slice(0, 1),
        selectedId: null,
        activeJob: undefined,
        labels: { contextMore: "More actions" },
      },
    });

    try {
      await wrapper.find(".row-more-button").trigger("click");
      const menuItem = document.body.querySelector<HTMLElement>('[role="menuitem"]');
      expect(menuItem).not.toBeNull();
      expect(menuItem?.classList.contains("context-item")).toBe(true);
      expect(contextMenuSource).toMatch(/\.context-item\s*\{[\s\S]*min-height:\s*44px/);
    } finally {
      document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      await wrapper.vm.$nextTick();
      Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
      wrapper.unmount();
    }
  });

  it("prefers metadata year and falls back to filename hints", async () => {
    const item = {
      ...movies[0]!,
      title: "Blade Runner 2049",
      yearHint: 2049,
      year: 2017,
    };
    const wrapper = mount(MediaCatalog, {
      props: {
        items: [item],
        selectedId: null,
        activeJob: undefined,
        labels: {},
      },
    });
    expect(wrapper.get(".year-txt").text()).toBe("2017");
    await wrapper.setProps({ items: [{ ...item, year: undefined }] });
    expect(wrapper.get(".year-txt").text()).toBe("2049");
    wrapper.unmount();
  });
  it("shows the server total while bounding rows and lazy images", async () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: movies,
        total: 10000,
        selectedId: null,
        activeJob: undefined,
        labels: { movies: "Movies" },
        hasMore: true,
      },
    });
    expect(wrapper.get(".count-main").text()).toBe("10000 Movies");
    expect(wrapper.findAll(".media-row").length).toBeLessThan(30);
    expect(wrapper.get("img").attributes("loading")).toBe("lazy");
    const list = wrapper.get(".catalog-list");
    Object.defineProperty(list.element, "scrollTop", {
      value: 29000,
      configurable: true,
    });
    Object.defineProperty(list.element, "clientHeight", {
      value: 600,
      configurable: true,
    });
    Object.defineProperty(list.element, "scrollHeight", {
      value: 30000,
      configurable: true,
    });
    await list.trigger("scroll");
    expect(wrapper.text()).toContain("Movie 480");
    expect(wrapper.findAll(".media-row").length).toBeLessThan(30);
    Object.defineProperty(list.element, "scrollTop", {
      value: 29400,
      configurable: true,
    });
    await list.trigger("scroll");
    expect(wrapper.emitted("loadMore")).toHaveLength(1);
    wrapper.unmount();
  });

  it("offers retry without automatic retry loops", async () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: [],
        total: null,
        selectedId: null,
        activeJob: undefined,
        labels: { catalogRetry: "Retry" },
        loadError: "offline",
        hasMore: true,
      },
    });
    await wrapper.get(".load-status button").trigger("click");
    expect(wrapper.emitted("loadMore")).toHaveLength(1);
    expect(wrapper.find(".catalog-empty").exists()).toBe(false);
    wrapper.unmount();
  });
  it("queues a scan when the refresh button is clicked", async () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: [],
        selectedId: null,
        activeJob: undefined,
        labels: { refresh: "Refresh", movies: "Movies" },
      },
    });

    await wrapper.get('[title="Refresh"]').trigger("click");

    expect(wrapper.emitted("scan")).toHaveLength(1);
  });

  it("disables and spins the refresh button while a scan is active", async () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: [],
        selectedId: null,
        activeJob: {
          id: 5,
          kind: "scan",
          state: "running",
          progressCurrent: 10,
          progressTotal: 0,
          message: "Indexing media files",
          errorMessage: "",
        },
        scanning: true,
        labels: { scanningLibrary: "Scanning library…", refresh: "Refresh", jobKind_scan: "Library scan", jobState_running: "Running", jobProcessedCount: "{count} processed" },
      },
    });

    const button = wrapper.get('[title="Scanning library…"]');
    expect(button.attributes("disabled")).toBeDefined();
    expect(button.attributes("aria-busy")).toBe("true");
    expect(button.classes()).toContain("scanning");
    expect(wrapper.text()).toContain("Library scan · #5");
    expect(wrapper.text()).toContain("10 processed");
  });

  it("scrolls active movie into view when selectedId or items change", async () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: movies,
        selectedId: 50,
        activeJob: undefined,
        labels: { movies: "Movies" },
      },
    });
    const list = wrapper.get(".catalog-list");
    Object.defineProperty(list.element, "clientHeight", {
      value: 600,
      configurable: true,
    });
    let scrolledTop = 0;
    Object.defineProperty(list.element, "scrollTop", {
      get: () => scrolledTop,
      set: (val: number) => { scrolledTop = val; },
      configurable: true,
    });

    await wrapper.setProps({ selectedId: 80 });
    await new Promise((r) => setTimeout(r, 10));
    // Item 80 is at index 79, targetTop = 79 * 60 = 4740
    expect(scrolledTop).toBeGreaterThan(0);
    wrapper.unmount();
  });

  it("keeps scroll position when loading more items while an earlier movie is selected", async () => {
    const firstPage = movies.slice(0, 50);
    const wrapper = mount(MediaCatalog, {
      props: {
        items: firstPage,
        selectedId: 1,
        activeJob: undefined,
        labels: { movies: "Movies" },
        hasMore: true,
      },
    });
    const list = wrapper.get(".catalog-list");
    Object.defineProperty(list.element, "clientHeight", {
      value: 600,
      configurable: true,
    });
    let scrolledTop = 0;
    Object.defineProperty(list.element, "scrollTop", {
      get: () => scrolledTop,
      set: (val: number) => { scrolledTop = val; },
      configurable: true,
    });

    // Initial mount already settled selection; user scrolls down to load the next page.
    await new Promise((r) => setTimeout(r, 10));
    scrolledTop = 2400;
    await list.trigger("scroll");

    await wrapper.setProps({ items: movies.slice(0, 100) });
    await new Promise((r) => setTimeout(r, 10));
    expect(scrolledTop).toBe(2400);
    wrapper.unmount();
  });

  it("displays the directory path for scraped movies like the TV catalog", () => {
    const wrapper = mount(MediaCatalog, {
      props: {
        items: [
          {
            ...movies[0]!,
            title: "Inception",
            relativePath: "Sci-Fi/Inception (2010)/Inception.2010.mkv",
          },
        ],
        selectedId: null,
        activeJob: undefined,
        labels: {},
      },
    });
    expect(wrapper.get(".title-sub").text()).toBe("Sci-Fi/Inception (2010)");
    expect(wrapper.get(".title-sub").attributes("title")).toBe(
      "Sci-Fi/Inception (2010)/Inception.2010.mkv",
    );
    wrapper.unmount();
  });

  it("opens right-click context menu with quick actions and two-step DB-only removal", async () => {
    const wrapper = mount(MediaCatalog, {
      attachTo: document.body,
      props: {
        items: [movies[0]!],
        selectedId: null,
        activeJob: undefined,
        labels: {
          contextOpenArtwork: "Artwork",
          contextRemoveIndex: "Remove from library",
          contextRemoveConfirm: "Confirm remove (DB only)",
        },
      },
    });

    await wrapper.get(".media-row").trigger("contextmenu", { clientX: 100, clientY: 120 });
    const menuItems = document.body.querySelectorAll('[role="menuitem"]');
    expect(menuItems.length).toBe(7);

    // First click on Remove switches to inline confirmation without emitting delete yet
    (menuItems[6] as HTMLButtonElement).click();
    await wrapper.vm.$nextTick();
    expect(wrapper.emitted("delete")).toBeUndefined();
    expect(document.body.textContent).toContain("Confirm remove (DB only)");

    // Second click confirms and emits delete
    (document.body.querySelectorAll('[role="menuitem"]')[6] as HTMLButtonElement).click();
    await wrapper.vm.$nextTick();
    expect(wrapper.emitted("delete")).toEqual([[1]]);
    wrapper.unmount();
  });
});
