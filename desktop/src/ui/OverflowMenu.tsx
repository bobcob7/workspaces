import { useId, useState, type JSX, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { Button, Divider, Menu, MenuItem } from "@mui/material";
import { CheckIcon, ChevronDownIcon, MoreIcon } from "./icons";
import { IconButton } from "./IconButton";
import styles from "./OverflowMenu.module.css";

export type MenuItemSpec =
  | { readonly divider: true }
  | {
      readonly label: string;
      readonly onSelect: () => void;
      readonly icon?: ReactNode;
      readonly danger?: boolean;
      readonly disabledReason?: string;
      readonly checked?: boolean;
      readonly divider?: false;
    };

type ActionItem = Extract<MenuItemSpec, { readonly label: string }>;

export const isDivider = (item: MenuItemSpec): item is { readonly divider: true } => item.divider === true;

export const hasActions = (items: readonly MenuItemSpec[]): boolean => items.some((item) => !isDivider(item));

// One row of a menu. The label names the item; a disabled item's reason is its description, shown as a second line.
const MenuRow = ({ item, onChoose }: { readonly item: ActionItem; readonly onChoose: (item: ActionItem) => void }): JSX.Element => {
  const labelId = useId();
  const reasonId = useId();
  const disabled = item.disabledReason !== undefined;
  const className = item.danger === true ? `${styles.item} ${styles.danger}` : styles.item;

  return (
    <MenuItem
      disabled={disabled}
      role={item.checked === undefined ? "menuitem" : "menuitemcheckbox"}
      aria-checked={item.checked}
      aria-labelledby={labelId}
      aria-describedby={disabled ? reasonId : undefined}
      className={className}
      onClick={() => onChoose(item)}
    >
      <span className={styles.icon} aria-hidden="true">
        {item.checked === true ? <CheckIcon /> : item.icon}
      </span>
      <span className={styles.text}>
        <span id={labelId}>{item.label}</span>
        {disabled ? (
          <span id={reasonId} className={styles.reason}>
            {item.disabledReason}
          </span>
        ) : null}
      </span>
    </MenuItem>
  );
};

// Closes the menu first, then runs the choice, so a dialog it opens takes focus and focus returns to the trigger on close.
// flushSync commits the close before onSelect runs; otherwise both state updates batch into one render and the order is moot.
const ItemsMenu = ({
  anchorEl,
  items,
  onClose,
}: {
  readonly anchorEl: HTMLElement | null;
  readonly items: readonly MenuItemSpec[];
  readonly onClose: () => void;
}): JSX.Element => {
  const choose = (item: ActionItem): void => {
    if (item.disabledReason !== undefined) return;
    flushSync(() => onClose());
    item.onSelect();
  };

  return (
    <Menu
      anchorEl={anchorEl}
      open={anchorEl !== null}
      onClose={onClose}
      classes={{ paper: styles.paper }}
    >
      {items.map((item, index) =>
        isDivider(item) ? (
          <Divider key={`divider-${index}`} className={styles.divider} />
        ) : (
          <MenuRow key={`${index}-${item.label}`} item={item} onChoose={choose} />
        ),
      )}
    </Menu>
  );
};

// An icon-only trigger with a ⋯ menu. An empty list renders nothing, so no trigger is shown.
export const OverflowMenu = ({
  items,
  label = "More actions",
}: {
  readonly items: readonly MenuItemSpec[];
  readonly label?: string;
}): JSX.Element | null => {
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
  if (!hasActions(items)) return null;

  return (
    <>
      <IconButton
        label={label}
        icon={<MoreIcon />}
        aria-haspopup="menu"
        aria-expanded={anchorEl !== null}
        onClick={(e) => setAnchorEl(e.currentTarget)}
      />
      <ItemsMenu anchorEl={anchorEl} items={items} onClose={() => setAnchorEl(null)} />
    </>
  );
};

// A text or outlined button with a chevron that opens the same menu, for a choice among related targets.
export const MenuButton = ({
  label,
  items,
  variant = "text",
}: {
  readonly label: string;
  readonly items: readonly MenuItemSpec[];
  readonly variant?: "text" | "outlined";
}): JSX.Element | null => {
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
  if (!hasActions(items)) return null;

  return (
    <>
      <Button
        variant={variant}
        endIcon={<ChevronDownIcon />}
        aria-haspopup="menu"
        aria-expanded={anchorEl !== null}
        onClick={(e) => setAnchorEl(e.currentTarget)}
      >
        {label}
      </Button>
      <ItemsMenu anchorEl={anchorEl} items={items} onClose={() => setAnchorEl(null)} />
    </>
  );
};
