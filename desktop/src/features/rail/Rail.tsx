import { useEffect, type JSX } from "react";
import { Tooltip } from "@mui/material";
import { useAppDispatch, useAppSelector } from "../../store";
import { needsAttention } from "../agents/status";
import { badgeCount } from "../reviews/groups";
import { sectionChosen, type Section } from "../ui/uiSlice";
import { CountBadge } from "../../ui/CountBadge";
import { Kbd } from "../../ui/Kbd";
import {
  AgentsIcon,
  ArtifactsIcon,
  LoopsIcon,
  ReposIcon,
  ReviewsIcon,
  SettingsIcon,
  StatsIcon,
  WikiIcon,
  type IconProps,
} from "../../ui/icons";
import { matchesMod } from "../../ui/shortcuts";
import styles from "./Rail.module.css";

export const sectionIcons: Readonly<Record<Section, (props: IconProps) => JSX.Element>> = {
  // Stands in until the Inbox has its pane and icon; no rail or phone bar shows it yet.
  inbox: AgentsIcon,
  agents: AgentsIcon,
  repos: ReposIcon,
  reviews: ReviewsIcon,
  loops: LoopsIcon,
  artifacts: ArtifactsIcon,
  wiki: WikiIcon,
  stats: StatsIcon,
  settings: SettingsIcon,
};

export const sectionLabels: Readonly<Record<Section, string>> = {
  inbox: "Inbox",
  agents: "Agents",
  repos: "Repos",
  reviews: "Reviews",
  loops: "Loops",
  artifacts: "Artifacts",
  wiki: "Wiki",
  stats: "Stats",
  settings: "Settings",
};

/** Every section in rail order; Mod+1–8 choose them by this position. */
export const railOrder: readonly Section[] = ["agents", "repos", "reviews", "loops", "artifacts", "wiki", "stats", "settings"];

/** The sections built so far. A section joins the rail when its PR lands. */
export const shownSections: readonly Section[] = ["agents", "repos", "reviews", "loops", "artifacts", "wiki", "stats", "settings"];

/** Settings sits apart, at the bottom of the rail. */
const bottomSections: ReadonlySet<Section> = new Set(["settings"]);

/** The section Mod+<key> chooses, if that key is 1–8 and its section is shown. */
export const shortcutSection = (event: Pick<KeyboardEvent, "key" | "metaKey" | "altKey" | "shiftKey" | "ctrlKey">): Section | null => {
  if (!matchesMod(event)) {
    return null;
  }
  const section = railOrder[Number(event.key) - 1];
  return section !== undefined && shownSections.includes(section) ? section : null;
};

/** The accessible count for a badge: "2 need input" for Agents, "3 to review" for Reviews. */
export const badgeLabel = (section: Section, count: number): string =>
  section === "reviews" ? `${count} to review` : `${count} need input`;

/** Agents counts entries that need input; Reviews counts pull requests to review. Shared by the rail and the bottom navigation. */
export const useSectionBadges = (): Readonly<Partial<Record<Section, number>>> => {
  const attention = useAppSelector((s) => s.agents.entries.filter(needsAttention).length);
  const toReview = useAppSelector((s) => badgeCount(s.reviews.view));
  return { agents: attention, reviews: toReview };
};

export const Rail = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const current = useAppSelector((s) => s.ui.section);
  const badges = useSectionBadges();
  useEffect(() => {
    const onKey = (event: KeyboardEvent): void => {
      const section = shortcutSection(event);
      if (section !== null) {
        event.preventDefault();
        dispatch(sectionChosen(section));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [dispatch]);
  const item = (section: Section): JSX.Element => {
    const Icon = sectionIcons[section];
    const label = sectionLabels[section];
    const badge = badges[section] ?? 0;
    const shortcut = `Mod+${railOrder.indexOf(section) + 1}`;
    return (
      <Tooltip
        key={section}
        placement="right"
        title={
          <>
            <span>{label}</span>
            <Kbd keys={shortcut} />
          </>
        }
      >
        <button
          type="button"
          className={styles.item}
          aria-current={section === current ? "page" : undefined}
          aria-label={badge > 0 ? `${label}, ${badgeLabel(section, badge)}` : label}
          onClick={() => dispatch(sectionChosen(section))}
        >
          <Icon size={20} />
          <span>{label}</span>
          <span className={styles.badgeSlot}>
            <CountBadge count={badge} label={badgeLabel(section, badge)} tone={section === "agents" ? "attention" : "accent"} />
          </span>
        </button>
      </Tooltip>
    );
  };
  const shown = railOrder.filter((s) => shownSections.includes(s));
  return (
    <nav className={styles.root} aria-label="Sections">
      {shown.filter((s) => !bottomSections.has(s)).map(item)}
      <span className={styles.spacer} />
      {shown.filter((s) => bottomSections.has(s)).map(item)}
    </nav>
  );
};
