import { createContext, useContext, useEffect } from "react";

// A PaneHeader tells the app shell that it is mounted, so the shell can hide its own fallback back bar (T13, T35).
export interface PaneChrome {
  readonly setHeaderMounted: (mounted: boolean) => void;
}

export const PaneChromeContext = createContext<PaneChrome>({ setHeaderMounted: () => undefined });

export const usePaneHeaderMounted = (): void => {
  const { setHeaderMounted } = useContext(PaneChromeContext);
  useEffect(() => {
    setHeaderMounted(true);
    return () => setHeaderMounted(false);
  }, [setHeaderMounted]);
};
