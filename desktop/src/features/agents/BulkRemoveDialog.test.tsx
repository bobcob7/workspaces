import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { entry, treeEntries } from "../../test/fixtures";
import { BulkRemoveDialog } from "./BulkRemoveDialog";
import { planBulk, withDescendants } from "./selection";

const noContext = () => ({ environment: undefined, now: 0, busy: false });

const withPaths = () => treeEntries().map((e) => ({ ...e, path: `/w/${e.key}` }));

const WARNING =
  "Their agents are stopped and deleted, and their workspaces removed with anything not pushed: uncommitted changes, unpushed commits and stashes.";

const planFor = (keys: readonly string[], entries = treeEntries()) => planBulk("remove", entries, withDescendants(entries, keys), noContext);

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

  it("the title says '1 agent' for a single agent it started", () => {
    // t1-impl has exactly one child, t1-review.
    renderTitle(planFor(["t1"]));
    expect(screen.getByRole("heading", { name: "Remove t1-impl and 1 agent it started?" })).toBeInTheDocument();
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

  it("the paths toggle controls the body that holds the deleted paths", async () => {
    const user = userEvent.setup();
    renderDialog(planFor(["orch"], withPaths()), withPaths());
    const toggle = screen.getByRole("button", { name: /Workspaces deleted/ });
    // Disclosure derives its body id from the id prop: disclosure-<id>-body.
    const controls = toggle.getAttribute("aria-controls");
    expect(controls).toBe("disclosure-bulk-remove-paths-body");
    await user.click(toggle);
    const body = document.getElementById("disclosure-bulk-remove-paths-body");
    expect(body).not.toBeNull();
    expect(within(body as HTMLElement).getByRole("list", { name: "Workspaces deleted" })).toBeInTheDocument();
  });

  it("the disclosure count is the paths listed, not the agents removed, when a bare session goes too", async () => {
    const user = userEvent.setup();
    // A bare session has no workspace, so it removes nothing from disk and gets no path.
    const bare = entry({ key: "bare", workspaceId: null, sessionId: "s-1", name: "bare-session", status: "stopped" });
    const entries = [...withPaths(), bare];
    renderDialog(planFor(["bare", "orch"], entries), entries);
    const toggle = screen.getByRole("button", { name: /Workspaces deleted/ });
    // Removed: bare-session plus orchestrate, review-42, t1-impl, t1-review (5). Paths: the 4 with a workspace.
    expect(toggle).toHaveTextContent(/Workspaces deleted\s*4$/);
    await user.click(toggle);
    expect(within(screen.getByRole("list", { name: "Workspaces deleted" })).getAllByRole("listitem")).toHaveLength(4);
  });

  it("lists skipped agents with their reasons", () => {
    renderDialog(planFor(["shell", "solo"]));
    expect(screen.getByText("1 selected agent won't be removed:")).toBeInTheDocument();
    const skipped = screen.getByRole("list", { name: "Not removed" });
    expect(within(skipped).getByText("scratch — A shell is closed from its pane, not removed")).toBeInTheDocument();
  });

  it("pluralises the skipped count when several agents are skipped", () => {
    const second = entry({ key: "shell-2", workspaceId: "shell-2", name: "scratch-2", kind: "shell", status: "running" });
    const entries = [...treeEntries(), second];
    renderDialog(planFor(["solo", "shell", "shell-2"], entries), entries);
    expect(screen.getByText("2 selected agents won't be removed:")).toBeInTheDocument();
    expect(within(screen.getByRole("list", { name: "Not removed" })).getAllByRole("listitem")).toHaveLength(2);
  });

  it("focus starts on Cancel; Confirm calls onConfirm once and closes", async () => {
    const user = userEvent.setup();
    const { onConfirm, onClose } = renderDialog(planFor(["solo"]));
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
    // The danger tone: ConfirmDialog maps tone "danger" to MUI's error colour on the confirm button.
    expect(screen.getByRole("button", { name: "Remove" })).toHaveClass("MuiButton-colorError");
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

  it("sorts the other environments alphabetically", () => {
    // childrenOf lists the more recently active child first, so box comes before alpha in the walk.
    // Only the sort can turn that into "alpha, box".
    const kids = [
      { ...remoteKid("kid-box", "box", "remote-box"), updatedAt: "2026-11-11T09:00:00Z" },
      { ...remoteKid("kid-alpha", "alpha", "remote-alpha"), updatedAt: "2026-11-11T08:00:00Z" },
    ];
    const entries = [...treeEntries(), ...kids];
    renderDialog(planFor(["solo"], entries), entries);
    expect(screen.getByText(/Workspaces on other environments \(alpha, box\)/)).toBeInTheDocument();
  });

  it("names each other environment once when several children run on it", () => {
    const kids = [remoteKid("kid-box-1", "box", "remote-one"), remoteKid("kid-box-2", "box", "remote-two")];
    const entries = [...treeEntries(), ...kids];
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

describe("BulkRemoveDialog with kept children", () => {
  const family = () => [
    entry({ key: "boss", workspaceId: "boss", name: "boss", status: "stopped", updatedAt: "2026-11-11T09:00:00Z" }),
    entry({ key: "kid-a", workspaceId: "kid-a", name: "kid-a", parentId: "boss", status: "stopped", updatedAt: "2026-11-11T08:00:00Z" }),
    entry({ key: "kid-b", workspaceId: "kid-b", name: "kid-b", parentId: "boss", status: "stopped", updatedAt: "2026-11-11T07:00:00Z" }),
    entry({ key: "kid-c", workspaceId: "kid-c", name: "kid-c", parentId: "boss", status: "stopped", updatedAt: "2026-11-11T06:00:00Z" }),
  ];
  const partial = (keys: readonly string[]) => planBulk("remove", family(), keys, noContext);

  it("lists children first, the parent last with its Kept as top-level line, and the summary", () => {
    renderDialog(partial(["boss", "kid-a"]), family());
    const removed = within(screen.getByRole("list", { name: "Removed" })).getAllByRole("listitem");
    expect(removed.map((li) => li.querySelector("b")?.textContent)).toEqual(["kid-a", "boss"]);
    expect(removed[1]).toHaveTextContent("Kept as top-level: kid-b, kid-c");
    expect(removed[0]).not.toHaveTextContent("Kept as top-level");
    expect(screen.getByText("2 unselected children are kept and become top-level agents.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Remove 2 agents?" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove 2 agents" })).toBeInTheDocument();
  });

  it("says 1 unselected child in the singular", () => {
    renderDialog(partial(["boss", "kid-a", "kid-b"]), family());
    expect(screen.getByText("1 unselected child is kept and becomes a top-level agent.")).toBeInTheDocument();
  });

  it("does not list an unselected child as removed, and has no kept text when every child goes", () => {
    renderDialog(partial(["boss", "kid-a"]), family());
    expect(within(screen.getByRole("list", { name: "Removed" })).queryByText("kid-b")).not.toBeInTheDocument();
  });

  it("has no kept text when every child is selected", () => {
    renderDialog(partial(["boss", "kid-a", "kid-b", "kid-c"]), family());
    expect(screen.queryByText(/Kept as top-level/)).not.toBeInTheDocument();
    expect(screen.queryByText(/unselected child/)).not.toBeInTheDocument();
  });
});

// A child of the local agent "solo" that runs on another environment, with no parentId (ADR 0044 scope parent).
const remoteKid = (key: string, environment: string, name: string) =>
  entry({
    key,
    workspaceId: key,
    parentId: null,
    environment,
    scopeParent: { environment: "local", workspaceId: "solo" },
    name,
    path: `/r/${key}`,
  });

// Renders the dialog for the title tests, returning the unmount for the next case.
function renderTitle(plan: ReturnType<typeof planFor>) {
  return render(<BulkRemoveDialog plan={plan} entries={treeEntries()} open onClose={vi.fn()} onConfirm={vi.fn()} />);
}
