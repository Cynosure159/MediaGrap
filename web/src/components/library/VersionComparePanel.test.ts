import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import * as api from "@/api/library";
import VersionComparePanel from "./VersionComparePanel.vue";

vi.mock("@/api/library", () => ({
  mediaVersionGroup: vi.fn(),
  mediaVersionFilters: vi.fn(),
  saveMediaVersionFilter: vi.fn(),
  deleteMediaVersionFilter: vi.fn(),
}));

const group = {
  provider: "tmdb",
  providerId: "42",
  title: "Film",
  originalTitle: "Film",
  year: 2024,
  matchingVersionIds: [1, 2],
  duplicateReports: [],
  versions: [
    {
      id: 1,
      sourceId: 1,
      sourceName: "Library",
      sourceRootPath: "/media/library",
      relativePath: "Film/Film.4K.mkv",
      fileSize: 1024,
      modifiedAt: "now",
      sidecars: [{ relativePath: "Film/Film.4K.zh.srt", kind: "subtitle" }],
      inspection: { probeStatus: "ready", cached: true, format: { name: "matroska", durationSeconds: 120, bitRate: 0 }, video: [], audio: [], subtitles: [], files: [{ relativePath: "Film/Film.4K.zh.srt", kind: "subtitle", size: 1, mimeType: "text/plain", modifiedAt: "now", permissions: "-rw-------", writable: true, regular: true, symlink: false, valid: true, warnings: [] }] },
      technical: { sizeBytes: 1024, resolution: "2160p", width: 3840, height: 2160, hdr: "HDR10", probeStatus: "ready", audioStatus: "ready", subtitleStatus: "ready", audio: [{ source: "embedded", language: "zh", languageStatus: "known", codec: "eac3" }], subtitles: [{ source: "external", path: "Film/Film.4K.zh.srt", language: "zh", languageStatus: "known" }] },
      duplicateWith: [],
    },
    {
      id: 2,
      sourceId: 1,
      sourceName: "Library",
      sourceRootPath: "/media/library",
      relativePath: "Film/Film.1080p.mkv",
      fileSize: 512,
      modifiedAt: "now",
      sidecars: [],
      inspection: { probeStatus: "unavailable", cached: false, format: { name: "", durationSeconds: 0, bitRate: 0 }, video: [], audio: [], subtitles: [], files: [] },
      technical: { sizeBytes: 512, resolution: "unknown", width: 0, height: 0, hdr: "unknown", probeStatus: "unavailable", audioStatus: "unprobed", subtitleStatus: "unprobed", audio: [], subtitles: [] },
      duplicateWith: [],
    },
  ],
} as api.MediaVersionGroup;

describe("version comparison", () => {
  it("compares independent files and saves a family filter", async () => {
    vi.mocked(api.mediaVersionGroup).mockResolvedValue(group);
    vi.mocked(api.mediaVersionFilters).mockResolvedValue({ items: [] });
    vi.mocked(api.saveMediaVersionFilter).mockResolvedValue({ id: 7, name: "Family", hasChineseAudio: true, missingChineseSubtitles: false });
    const wrapper = mount(VersionComparePanel, { props: { mediaId: 1, providerId: "42", csrfToken: "csrf", labels: {} } });

    await wrapper.get("button").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Film/Film.4K.mkv");
    expect(wrapper.text()).toContain("Film/Film.1080p.mkv");
    expect(wrapper.text()).toContain("2160p");
    expect(wrapper.text()).toContain("HDR10");
    expect(wrapper.text()).toContain("Library");
    expect(wrapper.text()).toContain("/media/library");
    expect(wrapper.text()).toContain("Unavailable");
    expect(wrapper.text()).toContain("Unprobed");
    expect(wrapper.text()).not.toContain("unavailable");

    await wrapper.findAll(".filter-chip")[0].trigger("click");
    expect(wrapper.text()).toContain("1 / 2");
    await wrapper.get("input").setValue("Family");
    await wrapper.findAll(".version-save-filter button")[0].trigger("click");
    await flushPromises();
    expect(api.saveMediaVersionFilter).toHaveBeenCalledWith("csrf", { name: "Family", hasChineseAudio: true, missingChineseSubtitles: false });
    expect(wrapper.find("select").text()).toContain("Family");

    const requestsBeforeRefresh = vi.mocked(api.mediaVersionGroup).mock.calls.length;
    await wrapper.setProps({ scanRevision: 1 });
    await flushPromises();
    expect(vi.mocked(api.mediaVersionGroup).mock.calls.length).toBeGreaterThan(requestsBeforeRefresh);
  });

  it("keeps comparison hidden until a confirmed provider id exists", () => {
    const wrapper = mount(VersionComparePanel, { props: { mediaId: 1, providerId: "", csrfToken: "csrf", labels: {} } });
    expect(wrapper.find("section").exists()).toBe(false);
  });

  it("drops loaded versions when the selected work changes", async () => {
    vi.mocked(api.mediaVersionGroup).mockResolvedValue(group);
    vi.mocked(api.mediaVersionFilters).mockResolvedValue({ items: [] });
    const wrapper = mount(VersionComparePanel, { props: { mediaId: 1, providerId: "42", csrfToken: "csrf", labels: {} } });

    await wrapper.get("button").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("Film/Film.4K.mkv");

    await wrapper.setProps({ mediaId: 2, providerId: "99" });
    expect(wrapper.text()).not.toContain("Film/Film.4K.mkv");
    expect(wrapper.text()).toContain("Compare movie versions");
  });

  it("uses localized labels for probe states", async () => {
    vi.mocked(api.mediaVersionGroup).mockResolvedValue(group);
    vi.mocked(api.mediaVersionFilters).mockResolvedValue({ items: [] });
    const wrapper = mount(VersionComparePanel, {
      props: {
        mediaId: 1,
        providerId: "42",
        csrfToken: "csrf",
        labels: {
          versionStatusUnavailable: "不可用",
          versionStatusUnprobed: "未探测",
        },
      },
    });

    await wrapper.get("button").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("不可用");
    expect(wrapper.text()).toContain("未探测");
    expect(wrapper.text()).not.toContain("unavailable");
    expect(wrapper.text()).not.toContain("unprobed");
  });
});
