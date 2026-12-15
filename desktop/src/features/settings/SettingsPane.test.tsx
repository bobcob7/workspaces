import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Api, ConfigListing } from "../../api";
import { fakeApi, listedProfiles, notificationSettings, openSettings, reviewSettings, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { installTokenStyles } from "../../test/theme";
import { AppThemeProvider, THEME_KEY } from "../../styles/useTheme";
import { SettingsList } from "./SettingsList";
import { groupChosen, saveReviewSettings, settingsReducer } from "./settingsSlice";
import { SettingsPane } from "./SettingsPane";

/** The row of a setting that names one control: the group around the control its label names. */
const rowOf = (label: string): HTMLElement => {
  const row = screen.getByLabelText(label).closest<HTMLElement>('[role="group"]');
  if (row === null) {
    throw new Error(`no row for ${label}`);
  }
  return row;
};

describe("SettingsPane", () => {
  it("saves a rule as soon as it's changed", async () => {
    const api = fakeApi();
    renderWithStore(<SettingsPane />, testStore({ api }));
    await userEvent.click(await screen.findByRole("checkbox", { name: "Only when my review is requested" }));
    expect(api.settingsSetReviews).toHaveBeenCalledWith(reviewSettings({ onlyRequested: true }));
  });

  it("has no Review task setting", async () => {
    renderWithStore(<SettingsPane />, testStore());
    await screen.findByLabelText("Review agent");
    expect(screen.queryByRole("group", { name: "Review task" })).not.toBeInTheDocument();
  });

  it("names the single-control rows by their visible label, and focuses the control on a click of it", async () => {
    renderWithStore(<SettingsPane />, testStore());
    const interval = await screen.findByLabelText("Check for pull requests");
    await userEvent.click(screen.getByText("Check for pull requests"));
    expect(interval).toHaveFocus();
    expect(screen.getByLabelText("Wait for a review")).toHaveAttribute("role", "combobox");
    expect(screen.getByLabelText("At most")).toHaveAttribute("type", "number");
  });

  it("saves the review agent's model and permission mode", async () => {
    const api = fakeApi();
    renderWithStore(<SettingsPane />, testStore({ api }));
    await userEvent.click(await screen.findByLabelText("Review agent"));
    await userEvent.click(screen.getByRole("option", { name: "opus" }));
    expect(api.settingsSetReviews).toHaveBeenCalledWith(reviewSettings({ model: "opus" }));
  });

  it("saves the Ask Claude model", async () => {
    const api = fakeApi();
    renderWithStore(<SettingsPane />, testStore({ api }));
    await userEvent.click(await screen.findByLabelText("Ask Claude"));
    await userEvent.click(screen.getByRole("option", { name: "Opus" }));
    expect(api.settingsSetReviews).toHaveBeenCalledWith(reviewSettings({ askModel: "opus" }));
  });

  it("lists Default once and keeps a stored Ask model this build doesn't know", async () => {
    const settingsGet = vi.fn(async () => ({
      reviews: reviewSettings({ askModel: "future-model" }),
      notifications: notificationSettings(),
      open: openSettings(),
    }));
    renderWithStore(<SettingsPane />, testStore({ api: fakeApi({ settingsGet }) }));
    await userEvent.click(await screen.findByLabelText("Ask Claude"));
    const names = screen.getAllByRole("option").map((o) => o.textContent);
    expect(names).toContain("Future-model");
    expect(names.filter((n) => n === "Default").length).toBe(1);
  });

  it("shows a failed save under its control and keeps the old value", async () => {
    const api = fakeApi({
      settingsSetReviews: vi.fn(async () => Promise.reject({ code: "setting_invalid", message: "at most 1 to 20" })),
    });
    renderWithStore(<SettingsPane />, testStore({ api }));
    const max = await screen.findByLabelText("At most");
    await userEvent.clear(max);
    await userEvent.type(max, "0");
    await userEvent.tab();
    // The field's error and the save status are both alerts: ws's message under the field, and "Couldn't save." with Retry.
    expect(await screen.findByText("at most 1 to 20")).toHaveAttribute("role", "alert");
    expect(screen.getByText("Couldn't save.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(max).toHaveValue(2);
  });
});

describe("Reviewer profiles", () => {
  const open = async (api = fakeApi()): Promise<Api> => {
    renderWithStore(<SettingsPane />, testStore({ api }));
    await screen.findByText("efficiency");
    return api;
  };

  const choose = async (label: string, option: string): Promise<void> => {
    await userEvent.click(screen.getByLabelText(label));
    await userEvent.click(screen.getByRole("option", { name: option }));
  };

  it("lists every profile ws lists, with when it runs, its model, and its files", async () => {
    await open();
    const rows = within(screen.getByRole("table")).getAllByRole("row").slice(1);
    // Each row shows the profile's description under its name.
    expect(rows.map((r) => r.textContent?.replaceAll("\u200b", ""))).toEqual([
      "securitySecurity: injection, secrets, and authorizationAlwaysDefaultEditReset",
      "testsTestsAlwayshaikuEdit",
      "goGoWhen files matchDefault*.go, go.modEdit",
      "efficiencyEfficiencyOffDefaultEdit",
    ]);
  });

  it("saves a changed Runs to config.toml, then lists the profiles again", async () => {
    const api = await open();
    vi.mocked(api.reviewsProfiles).mockClear();
    await choose("Runs for go", "Always");
    expect(api.configSet).toHaveBeenCalledWith("review.profiles.go.when", ["always"]);
    await waitFor(() => expect(api.reviewsProfiles).toHaveBeenCalledTimes(1));
    expect(api.settingsSetReviews).not.toHaveBeenCalled();
  });

  it("saves a model alias for a profile", async () => {
    const api = await open();
    await choose("Model for security", "opus");
    expect(api.configSet).toHaveBeenCalledWith("review.profiles.security.model", ["opus"]);
  });

  it("saves a typed model id", async () => {
    const api = await open();
    await choose("Model for security", "Model id…");
    await userEvent.type(screen.getByLabelText("Model id for security"), "claude-opus-5-5{Enter}");
    expect(api.configSet).toHaveBeenCalledWith("review.profiles.security.model", ["claude-opus-5-5"]);
  });

  it("unsets a model set back to Default", async () => {
    const api = await open();
    await choose("Model for tests", "Default");
    expect(api.configUnset).toHaveBeenCalledWith("review.profiles.tests.model");
    expect(api.configSet).not.toHaveBeenCalledWith("review.profiles.tests.model", expect.anything());
  });

  it("shows a model id from config.toml as the row's model", async () => {
    const api = fakeApi({
      reviewsProfiles: vi.fn(async () =>
        listedProfiles().map((p) => (p.name === "security" ? { ...p, model: "claude-opus-5-5" } : p)),
      ),
    });
    await open(api);
    expect(screen.getByLabelText("Model for security")).toHaveTextContent("claude-opus-5-5");
  });

  it("resets one row's keys with its Reset button, and only for a row config.toml sets", async () => {
    const api = await open();
    expect(screen.queryByRole("button", { name: "Reset go" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Reset security" }));
    expect(api.configUnset).toHaveBeenCalledWith("review.profiles.security.model");
    expect(api.configUnset).not.toHaveBeenCalledWith("review.profiles.security.when");
  });

  it("can't run a profile without file patterns when files match", async () => {
    await open();
    await userEvent.click(screen.getByLabelText("Runs for security"));
    expect(screen.getByRole("option", { name: "When files match" })).toHaveAttribute("aria-disabled", "true");
  });

  it("resets to defaults by unsetting every review.profiles key config.toml sets", async () => {
    const api = await open();
    await userEvent.click(screen.getByRole("button", { name: "Reset to defaults" }));
    expect(api.configUnset).toHaveBeenCalledWith("review.profiles.security.model");
    expect(api.configUnset).toHaveBeenCalledTimes(1);
    expect(api.settingsSetReviews).not.toHaveBeenCalled();
  });

  it("has nothing to reset when config.toml sets no profile", async () => {
    await open(fakeApi({ configList: vi.fn(async (): Promise<ConfigListing> => ({ path: "/c/config.toml", settings: [] })) }));
    expect(screen.getByRole("button", { name: "Reset to defaults" })).toBeDisabled();
  });

  it("shows why the profiles couldn't be listed", async () => {
    const api = fakeApi({
      reviewsProfiles: vi.fn(async () => Promise.reject({ code: "ws_missing", message: "`ws` isn't on PATH" })),
    });
    renderWithStore(<SettingsPane />, testStore({ api }));
    expect(await screen.findByText("`ws` isn't on PATH")).toBeInTheDocument();
  });
});

describe("settingsReducer", () => {
  it("clears a control's error once it saves", () => {
    const failed = settingsReducer(
      undefined,
      saveReviewSettings.rejected(null, "r1", { skipDrafts: false }, { code: "x", message: "nope" }),
    );
    expect(failed.fieldErrors.skipDrafts).toBe("nope");
    const saved = settingsReducer(failed, saveReviewSettings.fulfilled({ reviews: reviewSettings(), notifications: notificationSettings(), open: openSettings() }, "r2", { skipDrafts: false }));
    expect(saved.fieldErrors.skipDrafts).toBeUndefined();
  });
});

describe("Notifications", () => {
  const open = async (api = fakeApi()): Promise<Api> => {
    const store = testStore({ api });
    store.dispatch(groupChosen("notifications"));
    renderWithStore(<SettingsPane />, store);
    await screen.findByRole("group", { name: "Notify me" });
    return api;
  };

  it("shows the three checkboxes, checked by default", async () => {
    await open();
    for (const name of ["Show notifications", "When an agent needs input", "When an agent is done"]) {
      expect(screen.getByRole("checkbox", { name })).toBeChecked();
    }
  });

  it("saves a change to When an agent is done", async () => {
    const api = await open();
    await userEvent.click(screen.getByRole("checkbox", { name: "When an agent is done" }));
    expect(api.settingsSetNotifications).toHaveBeenCalledWith({ enabled: true, needsInput: true, done: false });
  });

  it("disables the other two checkboxes when notifications are off", async () => {
    await open(fakeApi({ settingsGet: vi.fn(async () => ({ reviews: reviewSettings(), notifications: notificationSettings({ enabled: false }), open: openSettings() })) }));
    expect(screen.getByRole("checkbox", { name: "Show notifications" })).toBeEnabled();
    expect(screen.getByRole("checkbox", { name: "When an agent needs input" })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: "When an agent is done" })).toBeDisabled();
  });

  it("shows why a change didn't save as an alert", async () => {
    await open(fakeApi({ settingsSetNotifications: vi.fn(async () => Promise.reject({ code: "state_newer", message: "newer" })) }));
    await userEvent.click(screen.getByRole("checkbox", { name: "When an agent is done" }));
    expect(await screen.findByText("newer")).toHaveAttribute("role", "alert");
    expect(screen.getByText("Couldn't save.")).toBeInTheDocument();
  });
});

describe("Workspaces", () => {
  const open = async (api = fakeApi()): Promise<Api> => {
    const store = testStore({ api });
    store.dispatch(groupChosen("workspaces"));
    renderWithStore(<SettingsPane />, store);
    await screen.findByLabelText("File manager");
    return api;
  };

  it("shows the default commands as placeholders", async () => {
    await open();
    await waitFor(() => expect(screen.getByLabelText("File manager")).toHaveAttribute("placeholder", "open"));
    expect(screen.getByLabelText("Editor")).toHaveAttribute("placeholder", "code");
  });

  it("saves the editor command on blur, trimmed", async () => {
    const api = await open();
    await userEvent.type(screen.getByLabelText("Editor"), "  zed  ");
    await userEvent.tab();
    expect(api.settingsSetOpen).toHaveBeenCalledWith({ fileManager: "", editor: "zed" });
  });

  it("shows a rejected command under its field and reverts it", async () => {
    await open(
      fakeApi({
        settingsSetOpen: vi.fn(async () =>
          Promise.reject({ code: "setting_invalid", message: 'the editor command has an unclosed "' }),
        ),
      }),
    );
    const editor = screen.getByLabelText("Editor");
    await userEvent.type(editor, '"');
    await userEvent.tab();
    expect(await screen.findByText('the editor command has an unclosed "')).toHaveAttribute("role", "alert");
    expect(editor).toHaveValue("");
  });
});

describe("SettingsList", () => {
  const groupNames = (): (string | null)[] => {
    const items = within(screen.getByRole("listbox", { name: "Settings groups" })).getAllByRole("option");
    return items.map((item) => item.textContent);
  };

  it("lists Appearance first, then the other groups in order", () => {
    renderWithStore(<SettingsList />, testStore());
    expect(groupNames()).toEqual([
      "Appearance",
      "Repos",
      "Reviews",
      "Forges",
      "Models",
      "Agent roles",
      "Notifications",
      "Workspaces",
      "Environments",
      "About",
    ]);
  });

  it("marks the chosen group with aria-selected", () => {
    const store = testStore();
    store.dispatch(groupChosen("forges"));
    renderWithStore(<SettingsList />, store);
    expect(screen.getByRole("option", { name: "Forges" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("option", { name: "Appearance" })).toHaveAttribute("aria-selected", "false");
  });

  it("still lists Workspaces in the web app", () => {
    Reflect.deleteProperty(window, "__TAURI_INTERNALS__");
    renderWithStore(<SettingsList />, testStore());
    expect(groupNames()).toContain("Workspaces");
  });
});

describe("Reviews config", () => {
  const open = async (api = fakeApi()): Promise<Api> => {
    renderWithStore(<SettingsPane />, testStore({ api }));
    await screen.findByLabelText("Wait for a review");
    return api;
  };

  it("saves the review wait timeout to config.toml", async () => {
    const api = await open();
    await userEvent.click(screen.getByLabelText("Wait for a review"));
    await userEvent.click(screen.getByRole("option", { name: "2 hours" }));
    expect(api.configSet).toHaveBeenCalledWith("review.timeout", ["2h"]);
  });

  it("shows a wait timeout that isn't a choice as its raw value", async () => {
    await open(
      fakeApi({
        configList: vi.fn(async (): Promise<ConfigListing> => ({
          path: "/c/config.toml",
          settings: [{ key: "review.timeout", type: "duration", value: "45m", default: "1h", set: true }],
        })),
      }),
    );
    expect(screen.getByLabelText("Wait for a review")).toHaveTextContent("45m");
  });

  it("resets the wait timeout only when config.toml sets it", async () => {
    const api = await open(
      fakeApi({
        configList: vi.fn(async (): Promise<ConfigListing> => ({
          path: "/c/config.toml",
          settings: [{ key: "review.timeout", type: "duration", value: "2h", default: "1h", set: true }],
        })),
      }),
    );
    await userEvent.click(within(rowOf("Wait for a review")).getByRole("button", { name: "Reset" }));
    expect(api.configUnset).toHaveBeenCalledWith("review.timeout");
  });

  it("shows Couldn't save on the wait timeout row when its Reset fails", async () => {
    await open(
      fakeApi({
        configList: vi.fn(async (): Promise<ConfigListing> => ({
          path: "/c/config.toml",
          settings: [{ key: "review.timeout", type: "duration", value: "2h", default: "1h", set: true }],
        })),
        configUnset: vi.fn(async () => Promise.reject({ code: "config_value_invalid", message: "config is read-only" })),
      }),
    );
    const row = within(rowOf("Wait for a review"));
    await userEvent.click(row.getByRole("button", { name: "Reset" }));
    expect(await row.findByText(/Couldn't save\./)).toBeInTheDocument();
  });

  it("shows the config.toml path as visible text in a row's help, not in a tooltip", async () => {
    await open(
      fakeApi({
        configList: vi.fn(async (): Promise<ConfigListing> => ({
          path: "/c/config.toml",
          settings: [{ key: "review.timeout", type: "duration", value: "2h", default: "1h", set: true }],
        })),
      }),
    );
    // The path is in two rows (the wait timeout and clean-up); each row shows it as text, with no title tooltip.
    for (const name of ["Wait for a review", "Clean up finished reviews"]) {
      const path = within(rowOf(name)).getByText("/c/config.toml");
      expect(path).not.toHaveAttribute("title");
    }
  });

  it("has no wait timeout Reset when config.toml leaves it at its default", async () => {
    await open();
    expect(within(rowOf("Wait for a review")).queryByRole("button", { name: "Reset" })).not.toBeInTheDocument();
  });

  it("unchecking clean-up saves review.remove_finished as false", async () => {
    const api = await open();
    await userEvent.click(screen.getByLabelText("Clean up finished reviews"));
    expect(api.configSet).toHaveBeenCalledWith("review.remove_finished", ["false"]);
  });

  it("moves legacy profile overrides into config.toml, then clears them", async () => {
    const api = await open(
      fakeApi({
        settingsGet: vi.fn(async () => ({
          reviews: reviewSettings({ profiles: { go: { runs: "off", model: "" } } }),
          notifications: notificationSettings(),
          open: openSettings(),
        })),
      }),
    );
    expect(screen.getByText(/This app still overrides 1 profile\(s\)/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Move to ws config" }));
    expect(api.configSet).toHaveBeenCalledWith("review.profiles.go.when", ["off"]);
    expect(api.configUnset).toHaveBeenCalledWith("review.profiles.go.model");
    expect(api.settingsSetReviews).toHaveBeenCalledWith(reviewSettings({ profiles: {} }));
    await waitFor(() => expect(screen.queryByText(/This app still overrides/)).not.toBeInTheDocument());
  });

  it("shows why the move stopped, and keeps the overrides", async () => {
    const api = await open(
      fakeApi({
        settingsGet: vi.fn(async () => ({
          reviews: reviewSettings({ profiles: { go: { runs: "off", model: "" } } }),
          notifications: notificationSettings(),
          open: openSettings(),
        })),
        configSet: vi.fn(async () => Promise.reject({ code: "config_value_invalid", message: "not a valid when" })),
      }),
    );
    await userEvent.click(screen.getByRole("button", { name: "Move to ws config" }));
    expect(await screen.findByText("not a valid when")).toBeInTheDocument();
    expect(api.settingsSetReviews).not.toHaveBeenCalled();
    expect(screen.getByText(/This app still overrides 1 profile/)).toBeInTheDocument();
  });
});

describe("Workspaces in the web app", () => {
  it("notes that the web app has no Open buttons, and keeps both commands", async () => {
    Reflect.deleteProperty(window, "__TAURI_INTERNALS__");
    const store = testStore();
    store.dispatch(groupChosen("workspaces"));
    renderWithStore(<SettingsPane />, store);
    expect(await screen.findByText(/The web app has no Open buttons/)).toBeInTheDocument();
    expect(screen.getByLabelText("File manager")).toBeInTheDocument();
    expect(screen.getByLabelText("Editor")).toBeInTheDocument();
  });
});

describe("Appearance", () => {
  it("opens from the list without waiting for the settings to load", async () => {
    const removeTokenStyles = installTokenStyles();
    localStorage.setItem(THEME_KEY, "light");
    try {
      const store = testStore();
      store.dispatch(groupChosen("appearance"));
      renderWithStore(
        <AppThemeProvider>
          <SettingsPane />
        </AppThemeProvider>,
        store,
      );
      expect(await screen.findByRole("heading", { name: "Appearance" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Light" })).toHaveAttribute("aria-pressed", "true");
    } finally {
      removeTokenStyles();
      localStorage.clear();
    }
  });
});
