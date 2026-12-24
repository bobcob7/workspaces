import { act, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { invoke } from "@tauri-apps/api/core";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Api, FindingDecision, PullRequest, ReportComment, ReviewReport } from "../../api";
import { fakeApi, head, pullRequest, remoteEnvironment, reviewRun, reviewsView, testStore } from "../../test/fixtures";
import { findingPrior, realReport, reportComment, reviewReport } from "../../test/reportFixture";
import { renderWithStore } from "../../test/render";
import { clock } from "../environments/environments";
import { ReportView } from "./ReportView";
import { ReviewsList } from "./ReviewsList";
import { ReviewsPane } from "./ReviewsPane";
import { fetchReport } from "./reportsSlice";
import { fetchReviews, reviewSelected } from "./reviewsSlice";
import { reportInterval } from "./useReports";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => undefined),
  Channel: class {},
}));

const fixSent: FindingDecision = {
  decision: "fix",
  suggestion: null,
  note: "",
  at: "2026-10-26T18:30:00Z",
  done: { fix_sent: "fix-login-rate", at: "2026-10-26T18:31:00Z" },
};

const reviewed = (overrides: Partial<PullRequest> = {}): PullRequest =>
  pullRequest({ group: "reviewed", reviews: [reviewRun()], ...overrides });

const renderReport = (report: ReviewReport = realReport, pr: PullRequest = reviewed(), api?: Api) => {
  const calls = api ?? fakeApi({ reviewReport: vi.fn(async () => report), reviewDecide: vi.fn(async () => report) });
  const store = testStore({ api: calls });
  store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pr] }), "req"));
  store.dispatch(reviewSelected(pr.key));
  renderWithStore(<ReviewsPane />, store);
  return { store, api: calls };
};

const row = (id: string): HTMLElement => {
  const head = document.getElementById(`finding-${id}`);
  if (head === null) {
    throw new Error(`no row for ${id}`);
  }
  return head;
};

const ws = { repo: "github.com/bobcob7/buff-bear", ref: head };

afterEach(() => {
  vi.useRealTimers();
});

describe("ReportView", () => {
  it("opens on Findings with bands in order and Optional collapsed", async () => {
    renderReport();
    expect(await screen.findByRole("tab", { name: "Findings3" })).toHaveAttribute("aria-selected", "true");
    const headings = screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);
    expect(headings).toEqual(["Must fix1", "Should fix1"]);
    expect(screen.getByRole("button", { name: /Optional/ })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByLabelText("Tally")).toHaveTextContent("1 to fix2 undecided1 optional hidden");
  });

  it("reads the report again when the pull request is selected", async () => {
    const { api } = renderReport();
    await screen.findByRole("tab", { name: "Findings3" });
    expect(api.reviewReport).toHaveBeenCalledWith(ws.repo, ws.ref, true, "local", undefined);
  });

  it("shows each profile's model, verdict, and severity", async () => {
    renderReport(reviewReport({ profiles: realReport.profiles.map((p) => ({ ...p, model: "opus" })) }));
    const strip = await screen.findByLabelText("Profiles");
    expect(within(strip).getByRole("button", { name: /security/ })).toHaveTextContent("securityopusrequest changes1 must · 1 should");
  });

  it("sets a decision with the control", async () => {
    const { api } = renderReport();
    await userEvent.click(within(await screen.findByRole("group", { name: "Decision for security:retry-after-zero-1" })).getByRole("button", { name: "Comment" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, {
      findings: ["security:retry-after-zero-1"],
      decision: "comment",
      suggestion: null,
      note: "",
    }, "local", undefined);
  });

  it("clears the decision when the selected segment is clicked, keeping nothing else", async () => {
    const { api } = renderReport();
    const control = await screen.findByRole("group", { name: "Decision for security:spoofable-client-ip-1" });
    expect(within(control).getByRole("button", { name: "Fix" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(within(control).getByRole("button", { name: "Fix" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, {
      findings: ["security:spoofable-client-ip-1"],
      decision: "clear",
      suggestion: null,
      note: "",
    }, "local", undefined);
  });

  it("keeps a decided finding's note when the decision changes", async () => {
    const { api } = renderReport();
    const control = await screen.findByRole("group", { name: "Decision for security:spoofable-client-ip-1" });
    await userEvent.click(within(control).getByRole("button", { name: "Skip" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, expect.objectContaining({ decision: "skip", note: "trusted proxies only" }), "local", undefined);
  });

  it("expands a row to its body, anchors, code, and suggestions; a suggestion sets Fix", async () => {
    const { api } = renderReport();
    await userEvent.click(await screen.findByRole("button", { name: /^9 Any client can choose/ }));
    expect(screen.getByRole("link", { name: "ratelimit/middleware.go:12" })).toBeInTheDocument();
    expect(screen.getByLabelText("Code")).toHaveTextContent("31func clientIP");
    const radios = screen.getAllByRole("radio");
    expect(radios[0]).toBeChecked();
    await userEvent.click(radios[1] as HTMLElement);
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, {
      findings: ["security:spoofable-client-ip-1"],
      decision: "fix",
      suggestion: 1,
      note: "trusted proxies only",
    }, "local", undefined);
  });

  it("links the first anchor to the reviewed commit on GitHub, with a count of the rest", async () => {
    renderReport();
    await screen.findByRole("tab", { name: "Findings3" });
    const link = screen.getByRole("link", { name: /^ratelimit\/ip\.go:31-34/ });
    expect(link).toHaveTextContent("ratelimit/ip.go:31-34 +1");
    await userEvent.click(link);
    expect(invoke).toHaveBeenCalledWith("open_external", {
      target: `https://github.com/bobcob7/buff-bear/blob/${head}/ratelimit/ip.go#L31-L34`,
    });
  });

  it("saves a note typed on an undecided finding with its next decision", async () => {
    const { api } = renderReport();
    await userEvent.click(await screen.findByRole("button", { name: /^7 Retry-After/ }));
    await userEvent.click(screen.getByRole("button", { name: "Add a note for the fixer or the comment" }));
    await userEvent.type(screen.getByLabelText("Note"), "round up");
    fireEvent.blur(screen.getByLabelText("Note"));
    expect(api.reviewDecide).not.toHaveBeenCalled();
    await userEvent.click(within(screen.getByRole("group", { name: "Decision for security:retry-after-zero-1" })).getByRole("button", { name: "Fix" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, expect.objectContaining({ decision: "fix", note: "round up" }), "local", undefined);
  });

  it("filters by profile and shows `n of total` headings", async () => {
    renderReport();
    const filters = await screen.findByRole("toolbar", { name: "Filters" });
    await userEvent.click(within(filters).getByRole("button", { name: "tests" }));
    expect(screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["Must fix0 of 1", "Should fix0 of 1"]);
  });

  it("filters to a profile from its tile, and clears it with a second click", async () => {
    renderReport();
    const tile = within(await screen.findByLabelText("Profiles")).getByRole("button", { name: /security/ });
    await userEvent.click(tile);
    expect(tile).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(tile);
    expect(tile).toHaveAttribute("aria-pressed", "false");
  });

  it("hides decided findings", async () => {
    renderReport();
    await userEvent.click(await screen.findByRole("button", { name: "Hide decided" }));
    expect(document.getElementById("finding-security:spoofable-client-ip-1")).toBeNull();
  });

  it("shows superseded findings read-only, without a control", async () => {
    renderReport();
    await userEvent.click(await screen.findByRole("button", { name: "Show superseded" }));
    await userEvent.click(screen.getByRole("button", { name: /Optional/ }));
    const superseded = row("#2:duplicate-name-1");
    expect(superseded).toHaveTextContent("read-only");
    expect(within(superseded).queryByRole("group")).toBeNull();
    expect(screen.getByLabelText("Tally")).toHaveTextContent("1 read-only (superseded)");
  });

  it("decides several selected findings in one call", async () => {
    const { api } = renderReport();
    await userEvent.click(await screen.findByRole("button", { name: /Optional/ }));
    fireEvent.click(row("security:retry-after-zero-1"), { metaKey: true });
    fireEvent.click(row("tests:missing-over-limit-1"), { metaKey: true });
    await userEvent.click(within(screen.getByRole("group", { name: "Decision for tests:missing-over-limit-1" })).getByRole("button", { name: "Skip" }));
    expect(api.reviewDecide).toHaveBeenCalledTimes(1);
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, {
      findings: ["security:retry-after-zero-1", "tests:missing-over-limit-1"],
      decision: "skip",
      suggestion: null,
      note: "",
    }, "local", undefined);
  });

  it("drives the list from the keyboard", async () => {
    const { api } = renderReport();
    const first = await screen.findByRole("button", { name: /^9 Any client/ });
    first.focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(row("security:retry-after-zero-1").querySelector("button")).toHaveFocus();
    await userEvent.keyboard("c");
    expect(api.reviewDecide).toHaveBeenLastCalledWith(ws.repo, ws.ref, expect.objectContaining({ findings: ["security:retry-after-zero-1"], decision: "comment" }), "local", undefined);
    await userEvent.keyboard("{ArrowUp}{Backspace}");
    expect(api.reviewDecide).toHaveBeenLastCalledWith(ws.repo, ws.ref, expect.objectContaining({ findings: ["security:spoofable-client-ip-1"], decision: "clear" }), "local", undefined);
    await userEvent.keyboard("{Enter}");
    expect(screen.getAllByRole("radio")).toHaveLength(2);
    await userEvent.keyboard("2");
    expect(api.reviewDecide).toHaveBeenLastCalledWith(ws.repo, ws.ref, expect.objectContaining({ decision: "fix", suggestion: 1 }), "local", undefined);
  });

  it("ignores suggestion keys on a collapsed finding and decision keys on a read-only one", async () => {
    const { api } = renderReport();
    (await screen.findByRole("button", { name: /^9 Any client/ })).focus();
    await userEvent.keyboard("1");
    expect(api.reviewDecide).not.toHaveBeenCalled();
  });

  it("shows what was done, and Act again puts the decision back", async () => {
    const report = reviewReport({ comments: [reportComment({ id: "security:a-1", priority: 9, decision: fixSent })] });
    const { api, store } = renderReport(report);
    expect(await screen.findByText("fix-login-rate")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Act again" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, { findings: ["security:a-1"], decision: "fix", suggestion: null, note: "" }, "local", undefined);
    await userEvent.click(screen.getByRole("link", { name: "fix-login-rate" }));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe("fix-login-rate");
  });

  it("disables Comment and Fix while the agent works, and says how many profiles are in", async () => {
    const report = reviewReport({ profiles: [...realReport.profiles, { name: "go", model: "", verdict: null, severity: null, missing: true }] });
    renderReport(report, pullRequest({ group: "reviewing", reviews: [reviewRun({ status: "working" })] }));
    expect(await screen.findByText(/2 of 3 profiles have submitted/)).toBeInTheDocument();
    expect(screen.getByText("not in yet")).toBeInTheDocument();
    expect(within(screen.getByLabelText("Actions")).getByRole("button", { name: /^Comment/ })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Fix…" })).toBeDisabled();
  });

  it("names a profile still missing once the agent is done, quoting its last message", async () => {
    const report = reviewReport({ profiles: [...realReport.profiles, { name: "architecture", model: "opus", verdict: null, severity: null, missing: true }] });
    const api = fakeApi({
      reviewReport: vi.fn(async () => report),
      readTranscript: vi.fn(async () => ({
        items: [{ id: "1", at: null, kind: "assistant" as const, text: "review-architecture failed with review_unverifiable" }],
        next: 1,
        reset: false,
        dropped: 0,
        found: true,
        permissionMode: null,
      })),
    });
    renderReport(report, reviewed(), api);
    expect(await screen.findByText(/never submitted/)).toHaveTextContent(
      'architecture never submitted: the review agent finished without it. Its last message: "review-architecture failed with review_unverifiable". Review again or Open agent.',
    );
    expect(screen.getByText("missing")).toBeInTheDocument();
  });

  it("says when the agent finished without submitting", async () => {
    const report = reviewReport({ profiles: realReport.profiles.map((p) => ({ ...p, missing: true, verdict: null, severity: null })), comments: [], superseded: [] });
    renderReport(report);
    expect(await screen.findByText("The review agent finished without submitting a review.")).toBeInTheDocument();
  });

  it("says when every profile found nothing", async () => {
    renderReport(reviewReport({ comments: [], superseded: [] }));
    expect(await screen.findByRole("heading", { name: "No findings" })).toBeInTheDocument();
    expect(screen.getByText("No findings from 2 profiles.")).toBeInTheDocument();
  });

  it("shows ws's error and keeps the Review agent tab", async () => {
    const api = fakeApi({ reviewReport: vi.fn(async () => Promise.reject({ code: "review_not_found", message: "no review" })) });
    renderReport(realReport, reviewed(), api);
    expect(await screen.findByRole("alert")).toHaveTextContent("review_not_found: no review");
    await userEvent.click(screen.getByRole("tab", { name: "Review agent" }));
    expect(screen.getByRole("button", { name: "Open agent" })).toBeInTheDocument();
  });

  it("opens the full report", async () => {
    const { api } = renderReport();
    await userEvent.click(await screen.findByRole("button", { name: "Open full report" }));
    expect(api.reviewOpenReport).toHaveBeenCalledWith(ws.repo, ws.ref, "local", undefined);
  });

  it("points back to a decision made in an older review", async () => {
    const old = "a41c9f2d0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c";
    const reports: Record<string, ReviewReport> = {
      [head]: reviewReport({ comments: [reportComment({ id: "security:a-1", priority: 9 })] }),
      [old]: reviewReport({ ref: old, comments: [reportComment({ id: "security:a-1", priority: 9, decision: fixSent })] }),
    };
    const api = fakeApi({ reviewReport: vi.fn(async (_repo: string, ref: string) => reports[ref] ?? realReport) });
    const pr = reviewed({
      reviews: [reviewRun(), reviewRun({ workspaceId: "review-old", sha: old, createdAt: "2026-10-23T10:00:00Z" })],
    });
    renderReport(realReport, pr, api);
    expect(await screen.findByText("decided at a41c9f2")).toBeInTheDocument();
    expect(api.reviewReport).toHaveBeenCalledWith(ws.repo, old, false, "local", undefined);
  });

  it("cross-links the requester to Agents", async () => {
    const { store } = renderReport(realReport, reviewed({ reviews: [reviewRun({ requester: "fix-login-rate" })] }));
    await userEvent.click(await screen.findByRole("button", { name: "Requested by fix-login-rate" }));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe("fix-login-rate");
  });

  it("keeps the agent card for a review ws review start didn't make", async () => {
    renderReport(realReport, reviewed({ reviews: [reviewRun({ recorded: false })] }));
    expect(screen.queryByRole("tab", { name: /Findings/ })).toBeNull();
    expect(screen.getByRole("tab", { name: "Review agent" })).toHaveAttribute("aria-selected", "true");
  });
  it("shows Show superseded as a toggle chip, not a menu", async () => {
    renderReport();
    const chip = await screen.findByRole("button", { name: "Show superseded" });
    expect(chip).toHaveAttribute("aria-pressed", "false");
    expect(screen.queryByRole("button", { name: "More filters" })).toBeNull();
    await userEvent.click(chip);
    expect(chip).toHaveAttribute("aria-pressed", "true");
  });

  it("shows the decision the finding has as a pressed segment", async () => {
    const report = reviewReport({
      comments: realReport.comments.map((c) =>
        c.id === "security:retry-after-zero-1" ? { ...c, decision: { decision: "fix" as const, suggestion: null, note: "", at: "2026-10-26T18:30:00Z", done: null } } : c,
      ),
    });
    renderReport(report);
    const group = await screen.findByRole("group", { name: "Decision for security:retry-after-zero-1" });
    expect(within(group).getByRole("button", { name: "Fix" })).toHaveAttribute("aria-pressed", "true");
    expect(within(group).getByRole("button", { name: "Comment" })).toHaveAttribute("aria-pressed", "false");
  });

  it("says why Comment… and Fix… are disabled when nothing is decided yet", async () => {
    renderReport(reviewReport({ comments: realReport.comments.map((c) => ({ ...c, decision: null })) }));
    const actions = within(await screen.findByLabelText("Actions"));
    expect(actions.getByText("Decide at least one finding first")).toBeInTheDocument();
    expect(actions.getByRole("button", { name: "Comment…" })).toBeDisabled();
    expect(actions.getByRole("button", { name: "Comment…" })).toHaveAccessibleDescription("Decide at least one finding first");
    expect(actions.getByRole("button", { name: "Fix…" })).toHaveAccessibleDescription("Decide at least one finding first");
  });

  it("says the review is still running, and disables Comment… and Fix…, while the agent works with decided findings", async () => {
    renderReport(realReport, pullRequest({ group: "reviewing", reviews: [reviewRun({ status: "working" })] }));
    const actions = within(await screen.findByLabelText("Actions"));
    expect(actions.getByText("The review is still running")).toBeInTheDocument();
    expect(actions.getByRole("button", { name: "Comment…" })).toBeDisabled();
    expect(actions.getByRole("button", { name: "Comment…" })).toHaveAccessibleDescription("The review is still running");
    expect(actions.getByRole("button", { name: "Fix…" })).toBeDisabled();
    expect(actions.getByRole("button", { name: "Fix…" })).toHaveAccessibleDescription("The review is still running");
  });

  it("shows the C, F and S hints on the focused finding only, and moves them with focus", async () => {
    renderReport(reviewReport({ comments: realReport.comments.map((c) => ({ ...c, decision: null })) }));
    (await screen.findByRole("button", { name: /^9 Any client/ })).focus();
    expect(screen.getAllByText("C")).toHaveLength(1);
    const before = document.querySelector<HTMLElement>("[data-focused]");
    expect(before).not.toBeNull();
    expect(within(before as HTMLElement).getByText("C")).toBeInTheDocument();
    expect(within(before as HTMLElement).getByText("F")).toBeInTheDocument();
    expect(within(before as HTMLElement).getByText("S")).toBeInTheDocument();
    await userEvent.keyboard("{ArrowDown}");
    const after = document.querySelector<HTMLElement>("[data-focused]");
    expect(after).not.toBe(before);
    expect(within(after as HTMLElement).getByText("C")).toBeInTheDocument();
    expect(screen.getAllByText("C")).toHaveLength(1);
    expect(within(before as HTMLElement).queryByText("C")).toBeNull();
  });

  it("shows a skeleton while the first read of the report is in flight", () => {
    // The pane offers the Findings tab only once a report or an error is known, so the first read is rendered directly.
    const review = reviewRun();
    const pr = pullRequest({ group: "reviewed", reviews: [review] });
    const store = testStore({ api: fakeApi({ reviewReport: vi.fn(() => new Promise<ReviewReport>(() => undefined)) }) });
    renderWithStore(<ReportView pr={pr} review={review} working={false} />, store);
    expect(screen.getByRole("status", { name: "Loading the report" })).toBeInTheDocument();
    expect(screen.queryByRole("progressbar", { name: "Refreshing the report" })).toBeNull();
  });

  it("keeps the findings on screen and shows a refresh strip while a decision is saved", async () => {
    renderReport(realReport, reviewed(), fakeApi({ reviewReport: vi.fn(async () => realReport), reviewDecide: vi.fn(() => new Promise<ReviewReport>(() => undefined)) }));
    const group = await screen.findByRole("group", { name: "Decision for security:retry-after-zero-1" });
    await userEvent.click(within(group).getByRole("button", { name: "Comment" }));
    expect(await screen.findByRole("progressbar", { name: "Refreshing the report" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^7 Retry-After/ })).toBeInTheDocument();
  });

  it("shows an error with Retry, and Retry reads the report again", async () => {
    const reviewReportMock = vi
      .fn<() => Promise<ReviewReport>>()
      .mockRejectedValueOnce({ code: "review_not_found", message: "no review" })
      .mockResolvedValue(realReport);
    renderReport(realReport, reviewed(), fakeApi({ reviewReport: reviewReportMock }));
    expect(await screen.findByText("Couldn't load the report")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: /^7 Retry-After/ })).toBeInTheDocument();
    expect(reviewReportMock).toHaveBeenCalledTimes(2);
  });

  it("says no finding matches the filters, and Clear filters brings them back", async () => {
    const decided = reviewReport({
      comments: realReport.comments.map((c) => ({ ...c, decision: { decision: "skip" as const, suggestion: null, note: "", at: "2026-10-26T18:30:00Z", done: null } })),
    });
    renderReport(decided);
    await userEvent.click(await screen.findByRole("button", { name: "Hide decided" }));
    expect(await screen.findByRole("heading", { name: "No findings match the filters" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.queryByRole("heading", { name: "No findings match the filters" })).toBeNull();
    expect(screen.getByRole("button", { name: "Hide decided" })).toHaveAttribute("aria-pressed", "false");
  });
});

describe("ReviewsList with reports", () => {
  const renderList = (pr: PullRequest, report: ReviewReport) => {
    const api = fakeApi({ reviewReport: vi.fn(async () => report) });
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pr] }), "req"));
    renderWithStore(<ReviewsList />, store);
    return api;
  };

  it("summarizes a reviewed pull request from its report", async () => {
    renderList(reviewed(), realReport);
    expect(await screen.findByText("buff-bear · alice · 1 to fix · 2 undecided")).toBeInTheDocument();
  });

  it("reads a working review's report every 30 s, and again when it goes idle", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const report = reviewReport({ profiles: [...realReport.profiles, { name: "go", model: "", verdict: null, severity: null, missing: true }] });
    const working = pullRequest({ group: "reviewing", reviews: [reviewRun({ status: "working" })] });
    const api = fakeApi({ reviewReport: vi.fn(async () => report) });
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [working] }), "req"));
    renderWithStore(<ReviewsList />, store);
    expect(await screen.findByText("buff-bear · alice · 2 of 3 profiles in")).toBeInTheDocument();
    expect(api.reviewReport).toHaveBeenLastCalledWith(ws.repo, ws.ref, false, "local", undefined);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(reportInterval);
    });
    expect(api.reviewReport).toHaveBeenCalledTimes(2);
    expect(api.reviewReport).toHaveBeenLastCalledWith(ws.repo, ws.ref, true, "local", undefined);
    await act(async () => {
      store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [reviewed()] }), "req2"));
    });
    expect(api.reviewReport).toHaveBeenCalledTimes(3);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(reportInterval * 2);
    });
    expect(api.reviewReport).toHaveBeenCalledTimes(3);
  });
});

describe("useReports on an offline environment", () => {
  const offlineStore = (review: ReturnType<typeof reviewRun>, api: Api) => {
    const store = testStore({
      api,
      state: {
        environments: {
          items: [remoteEnvironment({ status: "offline", lastSeen: "2026-11-23T14:02:00Z" })],
          loadedAt: Date.now(),
          error: null,
          latestRequestId: null,
          warnings: [],
          lastChoice: "local",
        },
      },
    });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pullRequest({ group: "reviewing", reviews: [review] })] }), "req"));
    return store;
  };

  it("does not read the report of an offline environment", async () => {
    const api = fakeApi({ reviewReport: vi.fn(async () => realReport) });
    renderWithStore(<ReviewsList />, offlineStore(reviewRun({ workspaceId: "r1", environment: "linux-server", status: "done" }), api));
    await screen.findByText(/buff-bear/);
    expect(api.reviewReport).not.toHaveBeenCalled();
  });

  it("does not poll a working review on an offline environment", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const api = fakeApi({ reviewReport: vi.fn(async () => realReport) });
    renderWithStore(<ReviewsList />, offlineStore(reviewRun({ workspaceId: "r1", environment: "linux-server", status: "working" }), api));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(reportInterval * 3);
    });
    expect(api.reviewReport).not.toHaveBeenCalled();
  });
});

describe("ReportView on an environment", () => {
  const seen = "2026-11-23T14:02:00Z";
  const reviewId = "review-remote-1";
  const remoteRun = (stale = false) => reviewRun({ workspaceId: reviewId, environment: "linux-server", stale });

  const renderRemote = (options: { offline?: boolean; report?: ReviewReport; load?: boolean; stale?: boolean } = {}) => {
    const report = options.report ?? realReport;
    const api = fakeApi({ reviewReport: vi.fn(async () => report), reviewDecide: vi.fn(async () => report) });
    const env = options.offline === true ? remoteEnvironment({ status: "offline", lastSeen: seen }) : remoteEnvironment();
    const store = testStore({
      api,
      state: { environments: { items: [env], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" } },
    });
    const pr = pullRequest({ group: "reviewed", reviews: [remoteRun(options.stale === true)] });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pr] }), "req"));
    store.dispatch(reviewSelected(pr.key));
    if (options.load === true) {
      store.dispatch(fetchReport.fulfilled(report, "req", { repo: ws.repo, ref: ws.ref, refresh: false, environment: "linux-server", reviewId }));
    }
    renderWithStore(<ReviewsPane />, store);
    return { store, api };
  };

  it("reads the report from the environment", async () => {
    const { api } = renderRemote();
    await screen.findByRole("tab", { name: "Findings3" });
    expect(api.reviewReport).toHaveBeenCalledWith(ws.repo, ws.ref, true, "linux-server", reviewId);
  });

  it("decides on a remote report with the environment and review id", async () => {
    const { api } = renderRemote();
    await userEvent.click(within(await screen.findByRole("group", { name: "Decision for security:retry-after-zero-1" })).getByRole("button", { name: "Comment" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(ws.repo, ws.ref, expect.objectContaining({ decision: "comment" }), "linux-server", reviewId);
  });

  it("opens the full report of a remote review on its environment", async () => {
    const { api } = renderRemote();
    await userEvent.click(await screen.findByRole("button", { name: "Open full report" }));
    expect(api.reviewOpenReport).toHaveBeenCalledWith(ws.repo, ws.ref, "linux-server", reviewId);
  });

  it("shows a remote run with its environment badge", async () => {
    renderRemote();
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    expect(within(screen.getByRole("region", { name: reviewId })).getByText("linux-server")).toBeInTheDocument();
  });

  it("shows no environment badge on a local run", async () => {
    renderReport();
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    expect(screen.queryByText("linux-server")).not.toBeInTheDocument();
  });

  it("dims an offline remote run and disables its report actions", async () => {
    const decidedReport = reviewReport({
      comments: realReport.comments.map((c, i) => (i === 0 ? { ...c, decision: { decision: "comment", suggestion: null, note: "", at: "2026-10-26T18:30:00Z", done: null } } : c)),
    });
    const { api } = renderRemote({ offline: true, load: true, report: decidedReport });
    const reason = `linux-server is offline (last seen ${clock(seen, Date.now())})`;
    expect(await screen.findByText(reason)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open full report" })).toBeDisabled();
    expect(within(screen.getByLabelText("Actions")).getByRole("button", { name: /^Comment/ })).toBeDisabled();
    expect(within(screen.getByLabelText("Actions")).getByRole("button", { name: /^Fix/ })).toBeDisabled();
    for (const name of ["Comment", "Fix", "Skip"]) {
      expect(within(screen.getByRole("group", { name: "Decision for security:retry-after-zero-1" })).getByRole("button", { name })).toBeDisabled();
    }
    expect(screen.getByLabelText("Findings").closest("[data-dimmed]")).not.toBeNull();
    expect(api.reviewReport).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("tab", { name: "Review agent" }));
    expect(screen.getByRole("region", { name: reviewId })).toHaveAttribute("data-dimmed", "true");
  });

  it("does not decide from the keyboard on an offline remote report", async () => {
    const { api } = renderRemote({ offline: true, load: true });
    const first = await screen.findByRole("button", { name: /^7 Retry-After/ });
    first.focus();
    await userEvent.keyboard("c");
    await userEvent.keyboard("f");
    await userEvent.keyboard("{Backspace}");
    expect(api.reviewDecide).not.toHaveBeenCalled();
  });

  it("neither saves nor drafts a note on an offline remote report", async () => {
    const { api, store } = renderRemote({ offline: true, load: true });
    await userEvent.click(await screen.findByRole("button", { name: /^7 Retry-After/ }));
    await userEvent.click(screen.getByRole("button", { name: "Add a note for the fixer or the comment" }));
    await userEvent.type(screen.getByLabelText("Note"), "round up");
    fireEvent.blur(screen.getByLabelText("Note"));
    expect(api.reviewDecide).not.toHaveBeenCalled();
    expect(Object.values(store.getState().reports.triage).flatMap((t) => Object.keys(t.notes))).toEqual([]);
  });

  it("dims a stale remote run on an online environment and says its data may be out of date", async () => {
    renderRemote({ stale: true });
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    const card = screen.getByRole("region", { name: reviewId });
    expect(card).toHaveAttribute("data-dimmed", "true");
    expect(within(card).getByText("linux-server's data may be out of date")).toBeInTheDocument();
  });

  it("does not dim a fresh remote run on an online environment", async () => {
    renderRemote();
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    expect(screen.getByRole("region", { name: reviewId })).not.toHaveAttribute("data-dimmed");
  });

  it("keeps the actions enabled for an online remote run", async () => {
    renderRemote();
    await screen.findByRole("tab", { name: "Findings3" });
    expect(screen.getByRole("button", { name: "Open full report" })).toBeEnabled();
    expect(screen.queryByText(/is offline/)).not.toBeInTheDocument();
    expect(screen.queryByText(/as of/)).not.toBeInTheDocument();
  });

  it("shows a kept report as of the time it was read", async () => {
    renderRemote({ offline: true, load: true });
    expect(await screen.findByText(/as of \d\d:\d\d/)).toBeInTheDocument();
  });

  it("says a truncated finding was cut to fit", async () => {
    const cut = reviewReport({ comments: realReport.comments.map((c, i) => (i === 0 ? { ...c, truncated: true } : c)) });
    renderRemote({ report: cut });
    await screen.findByRole("tab", { name: "Findings3" });
    const toggle = row(cut.comments[0]?.id ?? "").querySelector<HTMLElement>("button");
    expect(toggle).not.toBeNull();
    await userEvent.click(toggle as HTMLElement);
    expect(screen.getByText("This finding was cut to fit; open the full report on linux-server")).toBeInTheDocument();
  });
});

describe("ReportView history", () => {
  const finding = reportComment();
  const labelled = (prior: ReportComment["prior"]): ReviewReport => reviewReport({ comments: [{ ...finding, prior }] });
  const openFinding = async (): Promise<HTMLElement> => {
    await userEvent.click(await screen.findByRole("button", { name: /^5 Something is off/ }));
    return row(finding.id).closest("section") as HTMLElement;
  };
  const skipped = findingPrior().decision as FindingDecision;

  it("marks an unjustified label in words", async () => {
    renderReport(labelled(findingPrior()));
    expect(await screen.findByText("reopens a skip from 9219c68 · no reason given")).toBeInTheDocument();
    const band = await openFinding();
    expect(band).toHaveTextContent("Earlier decisionSkip by fix-login-3f2a9c1by design");
    expect(band).toHaveTextContent("Why nowNo reason given");
  });

  it("shows a justified label with the person's decision and the reviewer's reason", async () => {
    const prior = findingPrior({
      unjustified: false,
      why_now: "the caller gained a context",
      decision: { ...skipped, authority: "person", by: null },
    });
    renderReport(labelled(prior));
    expect(await screen.findByText("reopens a skip from 9219c68")).toBeInTheDocument();
    expect(screen.queryByText(/no reason given/i)).not.toBeInTheDocument();
    const band = await openFinding();
    expect(band).toHaveTextContent("Skip by a person");
    expect(band).toHaveTextContent("Why nowthe caller gained a context");
  });

  it.each([
    ["absent", { authority: undefined, by: undefined }],
    ["null", { authority: null, by: null }],
  ])("shows an unknown decider when authority is %s", async (_, fields) => {
    renderReport(labelled(findingPrior({ decision: { ...skipped, ...fields } })));
    expect(await openFinding()).toHaveTextContent("Skip by unknown");
  });

  it("says when the earlier finding has no decision", async () => {
    renderReport(labelled(findingPrior({ decision: null })));
    expect(await openFinding()).toHaveTextContent("Earlier decisionNone recorded");
  });

  it("shows Markdown in a note, a reason and a label as typed", async () => {
    const text = "**bold** [link](https://example.com) <b>x</b>";
    renderReport(labelled(findingPrior({ label: "*label*", why_now: `why ${text}`, decision: { ...skipped, note: text } })));
    expect(await screen.findByText("*label* · no reason given")).toBeInTheDocument();
    await openFinding();
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.getByText(`why ${text}`)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "link" })).not.toBeInTheDocument();
  });

  it.each([
    [true, "warning", "reopens a skip from 9219c68 · no reason given"],
    [false, "neutral", "reopens a skip from 9219c68"],
  ])("tones a label with unjustified %s as %s", async (unjustified, tone, text) => {
    renderReport(labelled(findingPrior({ unjustified })));
    expect(await screen.findByText(text)).toHaveClass(tone);
  });

  it("puts the history above the suggestions", async () => {
    const suggestions = realReport.comments.find((c) => c.suggestions.length > 0)?.suggestions ?? [];
    renderReport(reviewReport({ comments: [{ ...finding, prior: findingPrior(), suggestions }] }));
    const band = await openFinding();
    const history = within(band).getByText("Earlier decision");
    const group = within(band).getByRole("radiogroup", { name: "Suggestions" });
    expect(history.compareDocumentPosition(group)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it("reads an absent decision as none recorded", async () => {
    const { decision: _, ...prior } = findingPrior();
    renderReport(labelled(prior as ReportComment["prior"]));
    expect(await openFinding()).toHaveTextContent("Earlier decisionNone recorded");
  });

  it.each([
    ["blank", " \n\t "],
    ["absent", undefined],
  ])("says no reason was given when why_now is %s", async (_, why_now) => {
    renderReport(labelled(findingPrior({ why_now })));
    expect(await openFinding()).toHaveTextContent("Why nowNo reason given");
  });

  it("does not name an id whose authority is null", async () => {
    renderReport(labelled(findingPrior({ decision: { ...skipped, authority: null, by: "fix-login-3f2a9c1" } })));
    const band = await openFinding();
    expect(band).toHaveTextContent("Skip by unknown");
    expect(band).not.toHaveTextContent("fix-login-3f2a9c1");
  });

  it.each([
    ["absent", {}],
    ["null", { prior: null }],
  ])("adds nothing when the new fields are %s", async (_, comment) => {
    const lists = "prior" in comment ? { withdrawn: null, lowered: null } : {};
    renderReport(
      reviewReport({ comments: [{ ...finding, ...comment }], profiles: realReport.profiles.map((p) => ({ ...p, ...lists })) }),
    );
    await openFinding();
    expect(screen.queryByText("Earlier decision")).not.toBeInTheDocument();
    expect(screen.queryByText("Changed after reading the history")).not.toBeInTheDocument();
  });

  it("lists withdrawn and lowered findings in a closed section", async () => {
    const [first, ...rest] = realReport.profiles;
    const changed = {
      ...(first as ReviewReport["profiles"][number]),
      withdrawn: [{ id: "lost-ctx-1", priority: 6, title: "The context is dropped." }],
      lowered: [{ id: "slow-loop-1", from: 7, to: 3 }],
    };
    renderReport(reviewReport({ profiles: [changed, ...rest] }));
    const header = await screen.findByRole("button", { name: /Changed after reading the history/ });
    expect(header).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(header);
    expect(screen.getByText("security withdrew lost-ctx-1 (priority 6): The context is dropped.")).toBeInTheDocument();
    expect(screen.getByText("security lowered slow-loop-1 from priority 7 to 3")).toBeInTheDocument();
  });

  it("says how many withdrawn and lowered findings the report left out", async () => {
    const [first, ...rest] = realReport.profiles;
    const cut = { ...(first as ReviewReport["profiles"][number]), withdrawn_omitted: 7, lowered_omitted: 2 };
    renderReport(reviewReport({ profiles: [cut, ...rest] }));
    const header = await screen.findByRole("button", { name: /Changed after reading the history/ });
    expect(header).toHaveAccessibleName("Changed after reading the history9");
    await userEvent.click(header);
    expect(screen.getByText("security: 7 more withdrawn findings left out")).toBeInTheDocument();
    expect(screen.getByText("security: 2 more lowered findings left out")).toBeInTheDocument();
  });

  it("decides on a labelled finding as before", async () => {
    const { api } = renderReport(labelled(findingPrior()));
    const control = await screen.findByRole("group", { name: `Decision for ${finding.id}` });
    await userEvent.click(within(control).getByRole("button", { name: "Fix" }));
    expect(api.reviewDecide).toHaveBeenCalledWith(
      ws.repo,
      ws.ref,
      { findings: [finding.id], decision: "fix", suggestion: null, note: "" },
      "local",
      undefined,
    );
  });
});
