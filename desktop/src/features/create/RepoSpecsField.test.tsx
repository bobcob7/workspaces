import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { RepoSpecsField } from "./RepoSpecsField";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => []),
  Channel: class {},
}));

afterEach(() => {
  vi.restoreAllMocks();
});

describe("RepoSpecsField", () => {
  it("removes a spec through its remove button", async () => {
    vi.spyOn(api, "cacheRepos").mockResolvedValue([]);
    const onChange = vi.fn();
    renderWithStore(<RepoSpecsField value={["api", "web"]} onChange={onChange} />, testStore());

    await userEvent.click(screen.getByRole("button", { name: "Remove api" }));

    expect(onChange).toHaveBeenCalledWith(["web"]);
  });

  it("adds a typed spec through onChange", async () => {
    vi.spyOn(api, "cacheRepos").mockResolvedValue([]);
    const onChange = vi.fn();
    renderWithStore(<RepoSpecsField value={[]} onChange={onChange} />, testStore());

    await userEvent.type(screen.getByRole("combobox", { name: /Repositories/ }), "api{Enter}");

    expect(onChange).toHaveBeenLastCalledWith(["api"]);
  });
});
