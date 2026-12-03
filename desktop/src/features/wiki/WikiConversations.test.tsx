import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { WikiConversation } from "../../api";
import { entry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiConversations } from "./WikiConversations";

const conversation = (overrides: Partial<WikiConversation> = {}): WikiConversation => ({
  workspace: "fix-login",
  name: "fix-login",
  environment: null,
  actions: ["read", "cite"],
  first_at: "2026-11-30T10:00:00Z",
  last_at: "2026-11-30T11:00:00Z",
  removed: false,
  ...overrides,
});

describe("WikiConversations", () => {
  it("shows nothing when no conversation used the page", () => {
    const { container } = renderWithStore(<WikiConversations conversations={[]} />, testStore());
    expect(container).toBeEmptyDOMElement();
  });

  it("lists the conversations with what they did", () => {
    renderWithStore(<WikiConversations conversations={[conversation()]} />, testStore());
    const row = screen.getByRole("list").querySelector("li");
    expect(row).toHaveTextContent("fix-login");
    expect(row).toHaveTextContent("read, cite");
  });

  it("marks a removed workspace's conversation as removed", () => {
    renderWithStore(<WikiConversations conversations={[conversation({ removed: true })]} />, testStore());
    expect(screen.getByText(/removed/)).toBeInTheDocument();
  });

  it("opens the agent of a conversation in the Agents section", () => {
    const base = testStore().getState();
    const store = testStore({
      state: {
        agents: { ...base.agents, entries: [entry({ key: "fix-login", workspaceId: "fix-login" })] },
        ui: { ...base.ui, section: "wiki" },
      },
    });
    renderWithStore(<WikiConversations conversations={[conversation()]} />, store);
    fireEvent.click(screen.getByRole("button", { name: "Open" }));
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login" });
  });

  it("disables Open for a workspace the Agents section doesn't list", () => {
    renderWithStore(<WikiConversations conversations={[conversation({ workspace: "gone" })]} />, testStore());
    expect(screen.getByRole("button", { name: "Open" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Open" })).toHaveAccessibleDescription(
      "This agent isn't listed in the Agents section, so it can't be opened here.",
    );
  });
});
