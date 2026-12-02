export const isMac = (): boolean => /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
export const modLabel = (): string => (isMac() ? "⌘" : "Ctrl");
