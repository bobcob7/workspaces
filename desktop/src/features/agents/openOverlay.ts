/** True when an element hides itself or an ancestor hides it: display none, visibility hidden, or aria-hidden. */
const isHidden = (el: Element): boolean => {
  if (getComputedStyle(el).visibility === "hidden") {
    return true;
  }
  for (let node: Element | null = el; node !== null; node = node.parentElement) {
    if (node.getAttribute("aria-hidden") === "true" || getComputedStyle(node).display === "none") {
      return true;
    }
  }
  return false;
};

/**
 * Whether an open dialog or menu is on screen. The app always mounts a closed, docked MUI Drawer with
 * role="dialog" and visibility hidden, so only visible ones count.
 */
export const hasOpenOverlay = (): boolean =>
  Array.from(document.querySelectorAll('[role="dialog"], [role="menu"]')).some((el) => !isHidden(el));
