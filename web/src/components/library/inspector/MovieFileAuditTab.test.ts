import source from "./RenamePlanner.vue?raw";
import * as api from "@/api/library";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import MovieFileAuditTab from "./MovieFileAuditTab.vue";
import type { MediaInspection, MediaItem } from "@/api/types";

vi.mock("@/api/library", () => ({
  settings: vi.fn(async () => ({})),
  previewMediaRename: vi.fn(),
  applyRenamePlan: vi.fn(),
  job: vi.fn(),
  getRenamePlan: vi.fn(),
}));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.previewMediaRename).mockRejectedValue(new Error("No preview"));
});

const labels = new Proxy<Record<string, string>>(
  {},
  { get: (_, key) => String(key) },
);
const item: MediaItem = {
  id: 7,
  sourceId: 1,
  relativePath: "Movie.mkv",
  titleHint: "Movie",
  yearHint: 2024,
  fileSize: 100,
  modifiedAt: "",
  sidecars: [],
};
const inspection: MediaInspection = {
  probeStatus: "ready",
  cached: true,
  probedAt: "",
  format: { name: "matroska", durationSeconds: 120, bitRate: 1000 },
  video: [
    {
      index: 0,
      codec: "hevc",
      width: 3840,
      height: 2160,
      bitDepth: 10,
      hdr: "HDR10",
    },
  ],
  audio: [
    {
      index: 1,
      codec: "eac3",
      channels: 6,
      channelLayout: "5.1",
      language: "eng",
    },
  ],
  subtitles: [{ index: 2, codec: "subrip", language: "zho" }],
  files: [
    {
      relativePath: "Movie.mkv",
      kind: "video",
      size: 100,
      mimeType: "video/x-matroska",
      modifiedAt: "",
      permissions: "-rw-r-----",
      writable: true,
      regular: true,
      symlink: false,
      valid: true,
      warnings: [],
    },
  ],
};

describe("MovieFileAuditTab", () => {
  it("keeps mobile rename actions above navigation with a full-width touch target", () => {
    // JSDOM has no layout: guard the responsive rules here; Ego checks actual pointer hit testing.
    const navStyles = source
      .split("@media (max-width: 768px) {")[1]
      ?.split("@media")[0];
    expect(navStyles).toContain(
      ".sticky-action-bar { bottom: calc(60px + env(safe-area-inset-bottom)); }",
    );
    const touchStyles = source.split("@media (max-width: 700px) {")[1];
    expect(touchStyles).toContain(".action-bar-right { flex-wrap: wrap; }");
    expect(touchStyles).toContain(
      ".action-bar-right .btn { flex: 1; min-height: 44px; }",
    );
    expect(touchStyles).toContain(
      ".action-bar-right .btn-primary { flex-basis: 100%; }",
    );
  });

  it("renders real file and stream values and requests a preview", async () => {
    const wrapper = mount(MovieFileAuditTab, {
      props: {
        item,
        labels,
        inspection,
        inspectionLoading: false,
        inspectionError: null,
      },
    });
    expect(wrapper.text()).toContain("3840×2160");
    expect(wrapper.text()).toContain("video/x-matroska");
    expect(wrapper.text()).toContain("HDR10");

    await wrapper.find(".btn-primary").trigger("click");
    expect(api.previewMediaRename).toHaveBeenCalledExactlyOnceWith("", 7,
      "${title} (${year})/${title} (${year})",
    );
  });

  it("renders read-only supplemental samples and extras with bounded status", async () => {
    const supplemental: MediaInspection = {
      ...inspection,
      supplementalStatus: "ready",
      supplementalFiles: [
        {
          ...inspection.files[0],
          relativePath: "Movie/Extras/Trailer.mkv",
          kind: "extra",
          size: 2048,
          modifiedAt: "2026-09-02T16:00:00Z",
          mimeType: "video/x-matroska",
        },
        {
          ...inspection.files[0],
          relativePath: "Movie-sample.mkv",
          kind: "sample",
        },
      ],
    };
    const wrapper = mount(MovieFileAuditTab, {
      props: { item, labels, inspection: supplemental },
    });
    expect(wrapper.find(".supplemental-card").text()).toContain("Trailer.mkv");
    expect(wrapper.find(".supplemental-card").text()).toContain("extra");
    expect(wrapper.find(".supplemental-card").text()).toContain("sample");
    expect(wrapper.findAll(".supplemental-card button")).toHaveLength(0);

    await wrapper.setProps({
      inspection: {
        ...supplemental,
        supplementalStatus: "truncated",
      },
    });
    expect(wrapper.find(".supplemental-status").text()).toContain(
      "supplementalTruncated",
    );
    expect(wrapper.findAll(".supplemental-table tbody tr")).toHaveLength(2);
    expect(wrapper.find(".supplemental-table").text()).toContain("Trailer.mkv");
    expect(wrapper.findAll(".supplemental-card button")).toHaveLength(0);
  });

  it("keeps the supplemental section backward compatible when the response omits it", () => {
    const wrapper = mount(MovieFileAuditTab, {
      props: { item, labels, inspection },
    });
    expect(wrapper.find(".supplemental-card").exists()).toBe(true);
    expect(wrapper.find(".supplemental-card").text()).toContain(
      "supplementalNone",
    );
  });

  it("shows filesystem safety warnings", () => {
    const warned: MediaInspection = {
      ...inspection,
      files: [
        {
          ...inspection.files[0],
          symlink: true,
          valid: false,
          warnings: ["symlink"],
        },
      ],
    };
    const wrapper = mount(MovieFileAuditTab, {
      props: {
        item,
        labels,
        inspection: warned,
        inspectionLoading: false,
        inspectionError: null,
      },
    });
    expect(wrapper.text()).toContain("audit_symlink");
    expect(wrapper.find(".audit-row--warning").exists()).toBe(true);
  });

  it("renders the directory move and permits only one submission", async () => {
    const renamePlan = {
      id: "plan-123",
      mediaItemId: 7,
      pattern: "${title} (${year})/${title} (${year})",
      state: "previewed" as const,
      hasConflicts: false,
      warnings: [],
      createdAt: "2026-09-02T16:00:00Z",
      items: [
        {
          kind: "directory",
          currentPath: "Movie",
          plannedPath: "Movie (2024)",
          operation: "rename_dir" as const,
          conflict: false,
          status: "pending",
        },
        {
          kind: "video",
          currentPath: "Movie/Movie.mkv",
          plannedPath: "Movie (2024)/Movie (2024).mkv",
          operation: "rename" as const,
          conflict: false,
          status: "pending",
        },
      ],
    };

    const queued: api.Job = { id: 9, state: "queued", progressCurrent: 0, message: "", errorMessage: "" };
    let accept!: (job: api.Job) => void;
    vi.mocked(api.previewMediaRename).mockResolvedValueOnce(renamePlan);
    vi.mocked(api.applyRenamePlan).mockReturnValueOnce(new Promise(resolve => { accept = resolve; }));
    vi.mocked(api.job).mockResolvedValueOnce({ ...queued, state: "succeeded" });
    vi.mocked(api.getRenamePlan).mockResolvedValueOnce({ ...renamePlan, state: "applied" });
    const wrapper = mount(MovieFileAuditTab, { props: { item, labels, inspection } });
    await wrapper.get(".pattern-action-row button").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Movie (2024)");
    expect(wrapper.text()).toContain("noConflictsDetected");
    const submit = wrapper.get(".sticky-action-bar .btn-primary");
    await submit.trigger("click");
    expect(submit.attributes("disabled")).toBeDefined();
    await submit.trigger("click");
    accept(queued);
    await flushPromises();
    expect(api.applyRenamePlan).toHaveBeenCalledExactlyOnceWith("", "plan-123");
    expect(api.getRenamePlan).toHaveBeenCalledWith("plan-123", expect.any(AbortSignal));
    expect(wrapper.text()).toContain("jobState_succeeded");
    expect(wrapper.find(".sticky-action-bar").exists()).toBe(false);
    vi.mocked(api.previewMediaRename).mockResolvedValueOnce({ ...renamePlan, hasConflicts: true });
    await wrapper.get(".pattern-action-row button").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("conflictsDetected");
    expect(wrapper.find(".sticky-action-bar").exists()).toBe(false);
    await wrapper.get(".plan-header-actions button:last-child").trigger("click");
    expect(wrapper.find(".rename-plan-card").exists()).toBe(false);
    wrapper.unmount();
  });

  it("updates pattern when preset is changed", async () => {
    const wrapper = mount(MovieFileAuditTab, {
      props: {
        item,
        labels,
        inspection,
        inspectionLoading: false,
        inspectionError: null,
      },
    });

    const select = wrapper.find(".preset-select");
    await select.setValue("plex");
    expect(
      (wrapper.find(".pattern-input").element as HTMLInputElement).value,
    ).toBe("${title} (${year})/${title} (${year})");

    await wrapper.find(".btn-primary").trigger("click");
    expect(api.previewMediaRename).toHaveBeenCalledExactlyOnceWith("", 7,
      "${title} (${year})/${title} (${year})",
    );
  });
});
