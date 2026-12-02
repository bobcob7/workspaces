import { act, render, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Button } from "@mui/material";
import { Banner } from "./Banner";
import { DisabledReason } from "./DisabledReason";
import { EmptyState } from "./EmptyState";
import { ErrorState } from "./ErrorState";
import { ListSkeleton } from "./ListSkeleton";
import { Spinner, useDelayedFlag } from "./Spinner";

describe("EmptyState", () => {
  it("renders the heading, the sentence and the action", () => {
    render(
      <EmptyState title="No agents yet" action={<Button variant="contained">New agent…</Button>}>
        Start an agent or a shell in a new workspace.
      </EmptyState>,
    );
    expect(screen.getByRole("heading", { level: 2, name: "No agents yet" })).toBeInTheDocument();
    expect(screen.getByText("Start an agent or a shell in a new workspace.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New agent…" })).toBeInTheDocument();
  });

  it("renders a secondary element when given one", () => {
    render(<EmptyState title="Nothing selected" secondary={<a href="#new">Start one</a>} />);
    expect(screen.getByRole("link", { name: "Start one" })).toBeInTheDocument();
  });
});

describe("ErrorState", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("announces itself as an alert with the title", () => {
    render(<ErrorState title="Couldn't load pull requests." />);
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't load pull requests.");
  });

  it("calls back when Retry is pressed", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    render(<ErrorState title="Couldn't load agents." onRetry={onRetry} />);
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("puts Retry in its loading state while retrying", () => {
    render(<ErrorState title="Couldn't load agents." onRetry={() => undefined} retrying />);
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
  });

  it("keeps the raw detail closed until Details is opened", async () => {
    const user = userEvent.setup();
    const raw = "gh: HTTP 502 Bad Gateway while listing pull requests";
    render(<ErrorState title="Couldn't load pull requests." detail={raw} />);

    const details = screen.getByRole("button", { name: "Details" });
    expect(details).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByText(raw).closest("[data-open]")).toHaveAttribute("data-open", "false");

    await user.click(details);
    expect(details).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText(raw).closest("[data-open]")).toHaveAttribute("data-open", "true");
  });

  it("gives each Details body its own id when two share a screen", () => {
    render(
      <>
        <ErrorState title="First." detail="one" />
        <ErrorState title="Second." detail="two" />
      </>,
    );
    const controls = screen.getAllByRole("button", { name: "Details" }).map((b) => b.getAttribute("aria-controls"));
    expect(controls[0]).toBeTruthy();
    expect(controls[0]).not.toBe(controls[1]);
  });
});

describe("Banner", () => {
  beforeEach(() => {
    sessionStorage.clear();
  });

  afterEach(() => {
    sessionStorage.clear();
  });

  it("uses the severity class and an alert role for errors", () => {
    render(<Banner severity="error">Disconnected. Reconnecting in 8 s…</Banner>);
    const banner = screen.getByRole("alert");
    expect(banner).toHaveClass("danger");
    expect(banner).toHaveTextContent("Disconnected. Reconnecting in 8 s…");
  });

  it("uses a polite status role for warnings", () => {
    render(<Banner severity="warning">Couldn't refresh since 14:02. Retrying.</Banner>);
    expect(screen.getByRole("status")).toHaveClass("warning");
  });

  it("renders its action", () => {
    render(<Banner severity="warning" action={<Button>Retry now</Button>}>Couldn't refresh.</Banner>);
    expect(screen.getByRole("button", { name: "Retry now" })).toBeInTheDocument();
  });

  it("does not offer a dismiss control unless it is informational", () => {
    render(<Banner severity="warning" dismissible>Still broken.</Banner>);
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull();
  });

  it("dismisses an info banner and remembers it for the session", async () => {
    const user = userEvent.setup();
    const { unmount } = render(<Banner severity="info" dismissible>Tip: press / to search.</Banner>);
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText("Tip: press / to search.")).toBeNull();
    expect(JSON.parse(sessionStorage.getItem("ws.banner.dismissed") ?? "[]")).toEqual(["Tip: press / to search."]);

    unmount();
    render(<Banner severity="info" dismissible>Tip: press / to search.</Banner>);
    expect(screen.queryByText("Tip: press / to search.")).toBeNull();
  });

  it("ignores a stored dismissal that is not a list", () => {
    sessionStorage.setItem("ws.banner.dismissed", "{not json");
    render(<Banner severity="info" dismissible>Still here.</Banner>);
    expect(screen.getByText("Still here.")).toBeInTheDocument();
  });
});

describe("Spinner", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders nothing before 400 ms, then a named progressbar", () => {
    render(<Spinner label="Loading agents" />);
    expect(screen.queryByRole("progressbar")).toBeNull();
    act(() => {
      vi.advanceTimersByTime(399);
    });
    expect(screen.queryByRole("progressbar")).toBeNull();
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(screen.getByRole("progressbar", { name: "Loading agents" })).toBeInTheDocument();
  });

  it("shows at once when the delay is 0", () => {
    render(<Spinner label="Saving" delay={0} size={16} />);
    expect(screen.getByRole("progressbar", { name: "Saving" })).toBeInTheDocument();
  });
});

describe("useDelayedFlag", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("stays false for a fast load and true after the delay for a slow one", () => {
    const { result, rerender } = renderHook(({ loading }) => useDelayedFlag(loading, 400, 500), {
      initialProps: { loading: true },
    });
    expect(result.current).toBe(false);
    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(result.current).toBe(true);

    rerender({ loading: false });
    expect(result.current).toBe(true);
    act(() => {
      vi.advanceTimersByTime(499);
    });
    expect(result.current).toBe(true);
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(result.current).toBe(false);
  });

  it("never shows when loading ends before the delay", () => {
    const { result, rerender } = renderHook(({ loading }) => useDelayedFlag(loading, 400, 500), {
      initialProps: { loading: true },
    });
    act(() => {
      vi.advanceTimersByTime(100);
    });
    rerender({ loading: false });
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(result.current).toBe(false);
  });
});

describe("ListSkeleton", () => {
  it("renders 6 rows by default inside a named status region", () => {
    render(<ListSkeleton />);
    const region = screen.getByRole("status", { name: "Loading" });
    expect(region.children).toHaveLength(6);
  });

  it("clamps the row count to 3 to 8", () => {
    const { unmount } = render(<ListSkeleton rows={1} label="Loading agents" />);
    expect(screen.getByRole("status", { name: "Loading agents" }).children).toHaveLength(3);
    unmount();
    render(<ListSkeleton rows={20} label="Loading agents" />);
    expect(screen.getByRole("status", { name: "Loading agents" }).children).toHaveLength(8);
  });

  it("renders a second bar per row for two-line rows", () => {
    render(<ListSkeleton rows={3} lines={2} />);
    const row = screen.getByRole("status").children[0] as HTMLElement;
    expect(row.querySelectorAll(".skeletonBar").length).toBe(2);
  });
});

describe("DisabledReason", () => {
  it("renders its text with the id that aria-describedby points at", () => {
    render(
      <>
        <DisabledReason id="mini-offline">mini is offline, so these actions are unavailable until it reconnects.</DisabledReason>
        <Button aria-describedby="mini-offline" disabled>
          Restart
        </Button>
      </>,
    );
    const reason = document.getElementById("mini-offline");
    expect(reason).toHaveTextContent("mini is offline, so these actions are unavailable until it reconnects.");
    expect(screen.getByRole("button", { name: "Restart" })).toHaveAttribute("aria-describedby", "mini-offline");
  });
});
