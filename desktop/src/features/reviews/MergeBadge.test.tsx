import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { MergeInfo } from "../../api";
import { MergeBadge } from "./MergeBadge";

const checks = { total: 3, passed: 2, failed: 1, pending: 0 };

const merge = (overrides: Partial<MergeInfo> = {}): MergeInfo => ({
  status: "ready",
  reasons: [],
  checks: { total: 2, passed: 2, failed: 0, pending: 0 },
  ...overrides,
});

describe("MergeBadge", () => {
  it("shows the label for a ready pull request", () => {
    render(<MergeBadge merge={merge()} />);
    expect(screen.getByText("Ready to merge")).toBeInTheDocument();
  });

  it("shows the label for failing checks", () => {
    render(<MergeBadge merge={merge({ status: "failing", reasons: ["failing"], checks })} />);
    expect(screen.getByText("Checks failing")).toBeInTheDocument();
  });

  it("shows the label for a branch behind its base", () => {
    render(<MergeBadge merge={merge({ status: "behind", reasons: ["behind"] })} />);
    expect(screen.getByText("Needs update")).toBeInTheDocument();
  });

  it("shows every other reason and the checks summary as visible text", () => {
    render(<MergeBadge merge={merge({ status: "failing", reasons: ["failing", "awaitingApproval"], checks })} />);
    expect(screen.getByText("Checks failing")).toBeInTheDocument();
    expect(screen.getByText("Awaiting approval")).toBeInTheDocument();
    expect(screen.getByText("2 passed, 1 failed")).toBeInTheDocument();
    expect(screen.getByText("Checks failing")).not.toHaveAttribute("title");
  });

  it("shows the checks summary as visible text when there are no reasons", () => {
    render(<MergeBadge merge={merge()} />);
    expect(screen.getByText("Ready to merge")).toBeInTheDocument();
    expect(screen.getByText("2 passed")).toBeInTheDocument();
  });

  it("is toned as an error for conflicts", () => {
    render(<MergeBadge merge={merge({ status: "conflicting", reasons: ["conflicting"] })} />);
    expect(screen.getByText("Conflicts")).toHaveAttribute("data-tone", "error");
  });
});
