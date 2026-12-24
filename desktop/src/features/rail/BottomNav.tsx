import { useEffect, useState, type JSX } from "react";
import { useMediaQuery } from "@mui/material";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { CountBadge } from "../../ui/CountBadge";
import { BottomSheet } from "../../ui/Drawer";
import { MoreIcon } from "../../ui/icons";
import { useAppDispatch, useAppSelector } from "../../store";
import { useStatusValues } from "../stats/StatsBar";
import { sectionChosen, type Section } from "../ui/uiSlice";
import { badgeLabel, sectionIcons, sectionLabels, useSectionBadges } from "./Rail";
import styles from "./BottomNav.module.css";

/** The bottom bar's own slots; the other sections live in the More sheet. */
const slots: readonly Section[] = ["inbox", "agents", "reviews", "loops"];
const moreSections: readonly Section[] = ["repos", "artifacts", "wiki", "stats", "settings"];

const tone = (section: Section): "attention" | "accent" => (section === "agents" ? "attention" : "accent");

/**
 * The phone's section switcher (layout.md › Phone). It renders only at 720px and below, where the rail and the
 * status bar are hidden. More opens a sheet with the status values and the sections that have no slot.
 */
export const BottomNav = (): JSX.Element | null => {
  const phone = useMediaQuery(PHONE_QUERY);
  const dispatch = useAppDispatch();
  const current = useAppSelector((s) => s.ui.section);
  const badges = useSectionBadges();
  const statusValues = useStatusValues();
  const [moreOpen, setMoreOpen] = useState(false);
  useEffect(() => {
    document.documentElement.toggleAttribute("data-has-bottom-nav", phone);
    return () => document.documentElement.removeAttribute("data-has-bottom-nav");
  }, [phone]);
  if (!phone) {
    return null;
  }
  const moreCurrent = moreSections.includes(current);
  const MoreSlotIcon = moreCurrent ? sectionIcons[current] : MoreIcon;
  const chooseFromMore = (section: Section): void => {
    dispatch(sectionChosen(section));
    setMoreOpen(false);
  };
  return (
    <>
      <nav className={styles.nav} aria-label="Sections">
        {slots.map((section) => {
          const Icon = sectionIcons[section];
          const count = badges[section] ?? 0;
          return (
            <button
              key={section}
              type="button"
              className={styles.item}
              aria-current={section === current ? "page" : undefined}
              onClick={() => dispatch(sectionChosen(section))}
            >
              <span className={styles.iconWrap}>
                <Icon size={20} />
              </span>
              <span>{sectionLabels[section]}</span>
              <span className={styles.count}>
                <CountBadge count={count} label={badgeLabel(section, count)} tone={tone(section)} />
              </span>
            </button>
          );
        })}
        <button
          type="button"
          className={styles.item}
          aria-current={moreCurrent ? "page" : undefined}
          aria-haspopup="dialog"
          aria-expanded={moreOpen}
          onClick={() => setMoreOpen(true)}
        >
          <span className={styles.iconWrap}>
            <MoreSlotIcon size={20} />
          </span>
          <span>More</span>
        </button>
      </nav>
      <BottomSheet open={moreOpen} title="More" onClose={() => setMoreOpen(false)}>
        <ul className={styles.status} aria-label="Status">
          {statusValues.map((item) => (
            <li key={item.label}>{item.value}</li>
          ))}
        </ul>
        {moreSections.map((section) => {
          const Icon = sectionIcons[section];
          const count = badges[section] ?? 0;
          return (
            <button
              key={section}
              type="button"
              className={styles.row}
              aria-current={section === current ? "page" : undefined}
              onClick={() => chooseFromMore(section)}
            >
              <Icon size={20} />
              <span>{sectionLabels[section]}</span>
              <span className={styles.rowCount}>
                <CountBadge count={count} label={badgeLabel(section, count)} tone={tone(section)} />
              </span>
            </button>
          );
        })}
      </BottomSheet>
    </>
  );
};
