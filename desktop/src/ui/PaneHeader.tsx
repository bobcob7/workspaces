import { useId, type JSX, type ReactNode } from "react";
import { Button, Tooltip, useMediaQuery } from "@mui/material";
import { narrowBack } from "../features/ui/uiSlice";
import { useAppDispatch } from "../store";
import { PHONE_QUERY, WIDE_QUERY } from "../styles/breakpoints";
import { ArrowLeftIcon } from "./icons";
import { MenuButton, OverflowMenu, hasActions, isDivider, type MenuItemSpec } from "./OverflowMenu";
import { usePaneHeaderMounted } from "./paneChrome";
import styles from "./PaneHeader.module.css";

export interface PaneAction {
  readonly id: string;
  readonly label: string;
  readonly onSelect: () => void;
  readonly icon?: ReactNode;
  readonly danger?: boolean;
  readonly disabledReason?: string;
  readonly busy?: boolean;
  // Renders a MenuButton; in the ⋯ menu the items are listed in its place.
  readonly items?: readonly MenuItemSpec[];
}

// Secondary actions shown beside the primary: wide ≥1100px shows 3, compact shows 2, phone shows none (the primary only).
const SECONDARY_SLOTS = { wide: 3, compact: 2, phone: 0 } as const;

// A busy action has no reason to be clicked again: once it is in ⋯ it is disabled with this reason.
const BUSY_REASON = "Working…";

const withBusyReason = (item: MenuItemSpec, busy: boolean): MenuItemSpec =>
  busy && !isDivider(item) ? { ...item, disabledReason: item.disabledReason ?? BUSY_REASON } : item;

// What an action becomes once it no longer fits: a menu item, or its own items when it is a menu button.
const asMenuItems = (action: PaneAction): readonly MenuItemSpec[] => {
  const busy = action.busy === true;
  if (action.items !== undefined) return action.items.map((item) => withBusyReason(item, busy));
  return [
    withBusyReason(
      {
        label: action.label,
        onSelect: action.onSelect,
        icon: action.icon,
        danger: action.danger,
        disabledReason: action.disabledReason,
      },
      busy,
    ),
  ];
};

const ActionButton = ({
  action,
  variant,
}: {
  readonly action: PaneAction;
  readonly variant: "contained" | "outlined";
}): JSX.Element => {
  const reasonId = useId();
  const reason = action.disabledReason;
  const unavailable = reason !== undefined;
  const button = (
    <Button
      variant={variant}
      color={action.danger === true ? "error" : "primary"}
      className={unavailable ? styles.unavailable : undefined}
      startIcon={action.icon}
      loading={action.busy === true}
      // Named by its label: the tooltip would otherwise name the button with the reason.
      aria-label={action.label}
      // aria-disabled, not disabled: the button keeps focus so its reason stays reachable by keyboard.
      aria-disabled={unavailable || undefined}
      aria-describedby={unavailable ? reasonId : undefined}
      onClick={() => {
        if (!unavailable) action.onSelect();
      }}
    >
      {action.label}
    </Button>
  );

  // A disabled action stays visible and keeps focus; its reason is the tooltip and the accessible description.
  // Tooltip is not given describeChild: that would set a native title attribute on the button.
  return (
    <>
      {unavailable ? <Tooltip title={reason}>{button}</Tooltip> : button}
      {unavailable ? (
        <span id={reasonId} className={styles.srOnly}>
          {reason}
        </span>
      ) : null}
    </>
  );
};

const VisibleAction = ({
  action,
  variant,
}: {
  readonly action: PaneAction;
  readonly variant: "contained" | "outlined";
}): JSX.Element =>
  action.items !== undefined ? (
    <MenuButton label={action.label} items={action.items} variant="text" />
  ) : (
    <ActionButton action={action} variant={variant} />
  );

export interface PaneHeaderProps {
  readonly title: ReactNode;
  readonly titleId?: string;
  readonly status?: ReactNode;
  readonly tags?: ReactNode;
  // Priority order; the first is the primary (contained) unless primary is false.
  readonly actions: readonly PaneAction[];
  readonly primary?: boolean;
  // Always in ⋯, after the actions that do not fit (rare and destructive; include a divider before destructive items).
  readonly overflow?: readonly MenuItemSpec[];
  // Phone only; defaults to returning to the list.
  readonly onBack?: () => void;
  // Replaces the title while renaming.
  readonly titleEditor?: ReactNode;
}

// The sticky header of every detail pane. Actions beyond the room the width allows move into ⋯ in reverse priority order.
export const PaneHeader = ({
  title,
  titleId,
  status,
  tags,
  actions,
  primary = true,
  overflow = [],
  onBack,
  titleEditor,
}: PaneHeaderProps): JSX.Element => {
  usePaneHeaderMounted();
  const phone = useMediaQuery(PHONE_QUERY);
  const wide = useMediaQuery(WIDE_QUERY);
  const dispatch = useAppDispatch();

  const primaryAction = primary ? actions[0] : undefined;
  const secondaries = primary ? actions.slice(1) : actions;
  const slots = phone ? SECONDARY_SLOTS.phone : wide ? SECONDARY_SLOTS.wide : SECONDARY_SLOTS.compact;
  const visible = secondaries.slice(0, slots);
  const collapsed = secondaries.slice(slots);
  const menuItems: readonly MenuItemSpec[] = [...collapsed.flatMap(asMenuItems), ...overflow];

  const back = (): void => {
    if (onBack) onBack();
    else dispatch(narrowBack());
  };

  return (
    <header className={styles.header}>
      {phone ? (
        <Button className={styles.back} startIcon={<ArrowLeftIcon />} onClick={back}>
          Back
        </Button>
      ) : null}
      <div className={styles.titleBlock}>
        {titleEditor ?? (
          <h1 id={titleId} tabIndex={-1} className={styles.title}>
            {title}
          </h1>
        )}
        {status !== undefined ? <span className={styles.status}>{status}</span> : null}
      </div>
      <div className={styles.actions}>
        {visible.map((action) => (
          <VisibleAction key={action.id} action={action} variant="outlined" />
        ))}
        {primaryAction !== undefined ? (
          <VisibleAction action={primaryAction} variant="contained" />
        ) : null}
        {hasActions(menuItems) ? <OverflowMenu items={menuItems} /> : null}
      </div>
      {tags !== undefined ? <div className={styles.tags}>{tags}</div> : null}
    </header>
  );
};
