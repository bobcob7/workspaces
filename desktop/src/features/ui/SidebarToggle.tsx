import { useEffect, type JSX } from "react";
import { IconButton } from "../../ui/IconButton";
import { SidebarIcon } from "../../ui/icons";
import { isTypingTarget, matchesMod, useShortcut } from "../../ui/shortcuts";
import { useAppDispatch, useAppSelector } from "../../store";
import { sidebarToggled, writeSidebarCollapsed } from "./uiSlice";

export const isSidebarShortcut = (event: Pick<KeyboardEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey">): boolean =>
  matchesMod(event) && event.key.toLowerCase() === "b";

/** Hides or shows the list column on wide and compact screens. Mod+B works everywhere but text fields and the terminal. */
export const SidebarToggle = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const collapsed = useAppSelector((s) => s.ui.sidebarCollapsed);
  useShortcut("Mod+B", (event) => {
    if (isTypingTarget(event.target)) {
      return;
    }
    event.preventDefault();
    dispatch(sidebarToggled());
  });
  useEffect(() => {
    writeSidebarCollapsed(collapsed);
  }, [collapsed]);
  return (
    <IconButton
      label={collapsed ? "Expand list" : "Collapse list"}
      icon={<SidebarIcon size={20} />}
      aria-expanded={!collapsed}
      shortcut="Mod+B"
      onClick={() => dispatch(sidebarToggled())}
    />
  );
};
