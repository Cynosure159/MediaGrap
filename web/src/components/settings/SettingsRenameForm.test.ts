import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { previewRenamePattern, saveSettings } from "@/api/library";
import type { Settings } from "@/api/types";
import SettingsRenameForm from "./SettingsRenameForm.vue";

vi.mock("@/api/library", () => ({
  saveSettings: vi.fn(),
  previewRenamePattern: vi.fn(),
}));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(previewRenamePattern).mockImplementation(async (_csrf, payload) => {
    if (payload.pattern.includes("${,unknown,}")) {
      return { ok: false, error: 'unsupported naming token "unknown"' };
    }
    const res = payload.values?.resolution || "";
    const rendered = payload.pattern
      .replace(/\$\{title\}/g, payload.values?.title || "盗梦空间")
      .replace(/\$\{showTitle\}/g, payload.values?.showTitle || "绝命毒师")
      .replace(/\$\{year\}/g, payload.values?.year || "2010")
      .replace(/\$\{resolution\}/g, res)
      .replace(/\$\{ \[,\s*resolution\s*,\]\}/g, res ? ` [${res}]` : "");
    const parts = rendered.split("/");
    const filename = parts.pop() || "file";
    const folder = parts.join("/");
    return { ok: true, path: folder ? `${folder}/${filename}` : filename, folder, filename };
  });
});

afterEach(() => {
  vi.useRealTimers();
});

describe("rename defaults settings", () => {
  it("saves movie and TV patterns together using session CSRF", async () => {
    const settings = {
      movieRenamePattern: "${title}",
      tvRenamePattern: "${showTitle}",
    } as Settings;
    vi.mocked(saveSettings).mockResolvedValue(settings);
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "en" },
    });
    const inputs = wrapper.findAll("input");
    expect(inputs[0]!.element.value).toBe("${title}");
    expect(inputs[1]!.element.value).toBe("${showTitle}");
    await inputs[0]!.setValue("Movies/${title}");
    await inputs[1]!.setValue("TV/${showTitle}");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(saveSettings).toHaveBeenCalledWith("csrf", {
      movieRenamePattern: "Movies/${title}",
      tvRenamePattern: "TV/${showTitle}",
    });
    expect(wrapper.emitted("saved")?.[0]).toEqual([settings]);
    wrapper.unmount();
  });

  it("shows server validation failures without losing input", async () => {
    vi.mocked(saveSettings).mockRejectedValue(
      new Error("unsupported naming token"),
    );
    const wrapper = mount(SettingsRenameForm, {
      props: { settings: {} as Settings, csrfToken: "csrf", locale: "en" },
    });
    await wrapper.findAll("input")[0]!.setValue("${unknown}");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.get("[role=alert]").text()).toContain(
      "unsupported naming token",
    );
    expect(wrapper.findAll("input")[0]!.element.value).toBe("${unknown}");
    wrapper.unmount();
  });

  it("updates input and server-evaluated live preview when clicking a preset chip", async () => {
    vi.useFakeTimers();
    const settings = {
      movieRenamePattern: "${title}",
      tvRenamePattern: "${showTitle}",
    } as Settings;
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "zh-CN" },
    });
    await flushPromises();

    const presetBtns = wrapper.findAll(".preset-chip");
    expect(presetBtns.length).toBeGreaterThan(0);
    await presetBtns[1]!.trigger("click");
    await vi.advanceTimersByTimeAsync(150);
    await flushPromises();

    const inputs = wrapper.findAll("input");
    expect(inputs[0]!.element.value).toContain("${resolution}");
    expect(wrapper.find(".preview-box").text()).toContain("4K");
    expect(wrapper.find(".preview-file").text()).toMatch(/\.mkv$/);
    wrapper.unmount();
  });

  it("ignores a previous preview that resolves while the next edit is debouncing", async () => {
    vi.useFakeTimers();
    let finishFirst!: (value: Awaited<ReturnType<typeof previewRenamePattern>>) => void;
    vi.mocked(previewRenamePattern).mockImplementationOnce(() => new Promise(resolve => {
      finishFirst = resolve;
    }));
    const wrapper = mount(SettingsRenameForm, {
      props: { settings: {} as Settings, csrfToken: "csrf", locale: "en" },
    });
    await wrapper.get("#default-movie-pattern").setValue("New");
    finishFirst({ ok: true, folder: "", filename: "Old", path: "Old" });
    await flushPromises();
    const preview = wrapper.find(".preview-box");
    expect(preview.text()).toContain("Evaluating preview");
    await vi.advanceTimersByTimeAsync(120);
    expect(preview.text()).toContain("New.mkv");
    wrapper.unmount();
  });

  it("resets to default patterns when clicking reset buttons", async () => {
    const settings = {
      movieRenamePattern: "custom/movie",
      tvRenamePattern: "custom/tv",
    } as Settings;
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "en" },
    });

    const resetBtns = wrapper.findAll(".btn-reset-link");
    expect(resetBtns.length).toBe(2);

    await resetBtns[0]!.trigger("click");
    expect(wrapper.findAll("input")[0]!.element.value).toBe(
      "${title} (${year})/${title} (${year})",
    );

    await resetBtns[1]!.trigger("click");
    expect(wrapper.findAll("input")[1]!.element.value).toContain(
      "${showTitle}",
    );
    wrapper.unmount();
  });

  it("inserts an optional token with edited affixes and restores the cursor", async () => {
    const settings = {
      movieRenamePattern: "Movies/",
      tvRenamePattern: "TV/",
    } as Settings;
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "en" },
    });
    const movieInput = wrapper.findAll("input")[0]!;
    await movieInput.setValue("Movies/");
    movieInput.element.setSelectionRange(7, 7);
    const movieAssist = wrapper.findAll(".rename-assist")[0]!;
    await movieAssist.findAll(".assist-choice")[1]!.trigger("click");
    const affixes = movieAssist.findAll("input");
    await affixes[0]!.setValue(" (");
    await affixes[1]!.setValue(")");
    await wrapper.find(".token-btn").trigger("click");
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(movieInput.element.value).toBe("Movies/${ (,title,)}");
    expect(movieInput.element.selectionStart).toBe(
      movieInput.element.value.length,
    );
    wrapper.unmount();
  });

  it("switches sample data modes and displays server validation errors", async () => {
    vi.useFakeTimers();
    const settings = {
      movieRenamePattern: "${title}${ [,resolution,]}",
      tvRenamePattern: "${showTitle}",
    } as Settings;
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "zh-CN" },
    });
    await flushPromises();
    const moviePreview = wrapper.findAll(".preview-box")[0]!;
    expect(moviePreview.text()).toContain("4K");

    const sampleButtons = moviePreview.findAll(".assist-choice");
    await sampleButtons[1]!.trigger("click");
    await vi.advanceTimersByTimeAsync(150);
    await flushPromises();
    expect(moviePreview.text()).not.toContain("4K");

    await wrapper.findAll("input")[0]!.setValue("${,unknown,}");
    await vi.advanceTimersByTimeAsync(150);
    await flushPromises();
    expect(moviePreview.text()).toContain("unsupported naming token");
    wrapper.unmount();
  });

  it("inserts a required token when clicking a token chip button", async () => {
    const settings = {
      movieRenamePattern: "Movies/",
      tvRenamePattern: "TV/",
    } as Settings;
    const wrapper = mount(SettingsRenameForm, {
      props: { settings, csrfToken: "csrf", locale: "zh-CN" },
    });
    const tokenBtn = wrapper.find(".token-btn");
    expect(tokenBtn.exists()).toBe(true);
    await tokenBtn.trigger("click");
    expect(wrapper.findAll("input")[0]!.element.value).toContain("${title}");
    wrapper.unmount();
  });
});
