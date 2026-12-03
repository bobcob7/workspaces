import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { entry, treeEntries } from "../../test/fixtures";
import { BulkRemoveDialog } from "./BulkRemoveDialog";
import { planBulk } from "./selection";

const noContext = () => ({ environment: undefined, now: 0, busy: false });

const withPaths = () => treeEntries().map((e) => ({ ...e, path: `/w/${e.key}` }));

const WARNING =
  "Their agents are stopped and deleted, and their workspaces removed with anything not pushed: uncommitted changes, unpushed commits and stashes.";

const planFor = (keys: readonly string[], entries = treeEntries()) => planBulk("remove", entries, keys, noContext);

const renderDialog = (plan: ReturnType<typeof planFor>, entries = treeEntries(), onConfirm = vi.fn(), onClose = vi.fn()) => {
  render(<BulkRemoveDialog plan={plan} entries={entries} open onClose={onClose} onConfirm={onConfirm} />);
  return { onConfirm, onClose };
};

describe("BulkRemoveDialog", () => {
  it("titles: one agent, one with children, several, several with children", () => {
    const one = planFor(["solo"]);
    const { unmount: unmountOne } = renderTitle(one);
    expect(screen.getByRole("heading", { name: "Remove agent solo?" })).toBeInTheDocument();
    unmountOne();

    const withChildren = planFor(["orch"]);
    const { unmount: unmountKids } = renderTitle(withChildren);
    expect(screen.getByRole("heading", { name: "Remove orchestrate and 3 agents it started?" })).toBeInTheDocument();
    unmountKids();

    const several = planFor(["solo", "t1r"]);
    const { unmount: unmountSeveral } = renderTitle(several);
    expect(screen.getByRole("heading", { name: "Remove 2 agents?" })).toBeInTheDocument();
    unmountSeveral();

    const severalWithChildren = planFor(["solo", "orch"]);
    renderTitle(severalWithChildren);
    expect(screen.getByRole("heading", { name: "Remove 2 agents and 3 they started?" })).toBeInTheDocument();
  });

  it("the confirm button counts every agent removed", () => {
    renderDialog(planFor(["solo", "orch"]));
    expect(screen.getByRole("button", { name: "Remove 5 agents" })).toBeInTheDocument();
  });

  it("lists each removed agent with its children under it", () => {
    renderDialog(planFor(["orch"]));
    const list = screen.getByRole("list", { name: "Removed" });
    const rows = within(list).getAllByRole("listitem");
    // Children follow their parent, most recently active first (childrenOf).
    expect(rows.map((row) => row.textContent?.trim())).toEqual([
      "orchestrate working",
      "review-42 working",
      "t1-impl done",
      "t1-review needs input",
    ]);
  });

  it("indents each child by its depth under its parent", () => {
    renderDialog(planFor(["orch"]));
    const list = screen.getByRole("list", { name: "Removed" });
    const row = (name: string) => within(list).getByText(name).closest("li");
    expect(row("t1-impl")).toHaveStyle({ paddingLeft: "calc(var(--space-4) * 1)" });
    expect(row("t1-review")).toHaveStyle({ paddingLeft: "calc(var(--space-4) * 2)" });
  });

  it("describes a review as keeping its findings", () => {
    const review = entry({
      key: "rv",
      workspaceId: "rv",
      name: "reviewer",
      status: "done",
      review: { repo: "github.com/o/r", ref: "abc", requester: "root", profiles: [], pr: null },
    });
    const entries = [...treeEntries(), review];
    renderDialog(planFor(["rv"], entries), entries);
    const list = screen.getByRole("list", { name: "Removed" });
    expect(within(list).getByRole("listitem")).toHaveTextContent(/reviewer review · its findings are kept$/);
  });

  it("a covered child appears once, under its parent", () => {
    renderDialog(planFor(["orch", "t1r"]));
    const list = screen.getByRole("list", { name: "Removed" });
    expect(within(list).getAllByText("t1-review")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Remove 4 agents" })).toBeInTheDocument();
  });

  it("says it can't be undone and lists the deleted paths in a closed disclosure", async () => {
    const user = userEvent.setup();
    renderDialog(planFor(["orch"], withPaths()), withPaths());
    expect(screen.getByText("This can't be undone.").closest("p")).toHaveTextContent(`${WARNING} This can't be undone.`);
    const toggle = screen.getByRole("button", { name: /Workspaces deleted/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("list", { name: "Workspaces deleted" })).not.toBeInTheDocument();
    await user.click(toggle);
    const paths = within(screen.getByRole("list", { name: "Workspaces deleted" })).getAllByRole("listitem");
    expect(paths.length).toBeGreaterThan(0);
    expect(screen.getByRole("list", { name: "Workspaces deleted" })).toHaveTextContent("/w/orch");
    // The disclosure count is the number of paths it lists.
    expect(toggle).toHaveTextContent(new RegExp(`Workspaces deleted\\s*${paths.length}$`));
  });

  it("lists skipped agents with their reasons", () => {
    renderDialog(planFor(["shell", "solo"]));
    expect(screen.getByText("1 selected agent won't be removed:")).toBeInTheDocument();
    const skipped = screen.getByRole("list", { name: "Not removed" });
    expect(within(skipped).getByText("scratch — A shell is closed from its pane, not removed")).toBeInTheDocument();
  });

  it("focus starts on Cancel; Confirm calls onConfirm once and closes", async () => {
    const user = userEvent.setup();
    const { onConfirm, onClose } = renderDialog(planFor(["solo"]));
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("shows the sessions sentence only when a bare session is removed", () => {
    const bare = entry({ key: "bare", workspaceId: null, sessionId: "s-1", name: "bare-session", status: "stopped" });
    const bareEntries = [...treeEntries(), bare];
    const { unmount } = render(
      <BulkRemoveDialog plan={planFor(["bare"], bareEntries)} entries={bareEntries} open onClose={vi.fn()} onConfirm={vi.fn()} />,
    );
    expect(screen.getByText(/Sessions outside a workspace are deleted/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Workspaces deleted/ })).not.toBeInTheDocument();
    unmount();

    renderDialog(planFor(["solo"]));
    expect(screen.queryByText(/Sessions outside a workspace are deleted/)).not.toBeInTheDocument();
  });

  it("shows the sessions sentence when a bare session is started by a removed agent", () => {
    const bareKid = entry({ key: "bare-kid", workspaceId: null, sessionId: "s-2", name: "bare-kid", parentId: "orch", status: "stopped" });
    const entries = [...treeEntries(), bareKid];
    renderDialog(planFor(["orch"], entries), entries);
    expect(screen.getByText(/Sessions outside a workspace are deleted/)).toBeInTheDocument();
  });

  it("lists a remote workspace path with its environment", async () => {
    const user = userEvent.setup();
    const remoteKid = entry({
      key: "kid-box",
      workspaceId: "kid-box",
      parentId: null,
      environment: "box",
      scopeParent: { environment: "local", workspaceId: "solo" },
      name: "remote-kid",
      path: "/r/kid",
    });
    const entries = [...treeEntries(), remoteKid];
    renderDialog(planFor(["solo"], entries), entries);
    await user.click(screen.getByRole("button", { name: /Workspaces deleted/ }));
    expect(screen.getByRole("list", { name: "Workspaces deleted" })).toHaveTextContent("box: /r/kid");
  });

  it("names the other environments when a child runs elsewhere", () => {
    const remoteKid = entry({
      key: "kid-box",
      workspaceId: "kid-box",
      parentId: null,
      environment: "box",
      scopeParent: { environment: "local", workspaceId: "solo" },
      name: "remote-kid",
      path: "/r/kid",
    });
    const entries = [...treeEntries(), remoteKid];
    renderDialog(planFor(["solo"], entries), entries);
    expect(
      screen.getByText(
        "Workspaces on other environments (box) are removed by the controller about a minute after their parent, once their environment is online.",
      ),
    ).toBeInTheDocument();
  });

  it("does not name other environments when every child runs with its parent", () => {
    renderDialog(planFor(["orch"]));
    expect(screen.queryByText(/Workspaces on other environments/)).not.toBeInTheDocument();
  });
});

// Renders the dialog for the title tests, returning the unmount for the next case.
function renderTitle(plan: ReturnType<typeof planFor>) {
  return render(<BulkRemoveDialog plan={plan} entries={treeEntries()} open onClose={vi.fn()} onConfirm={vi.fn()} />);
}
