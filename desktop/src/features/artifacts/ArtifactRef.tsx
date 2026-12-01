import { useEffect, type JSX } from "react";
import { useStore } from "react-redux";
import { useAppDispatch, useAppSelector, type RootState } from "../../store";
import { artifactLinkOpened, loadArtifacts } from "./artifactsSlice";
import styles from "./ArtifactRef.module.css";

export interface ArtifactRefProps {
  readonly id: string;
  readonly rev: number | null;
  /** What the text said, shown until the artifact's title is known. */
  readonly raw: string;
}

/** The least time between list loads that references start for ids the list lacks. */
export const REFERENCE_REFETCH_MS = 5000;

/**
 * Loads the artifact list once, so references can show titles and know which
 * ids exist. After a failed load it doesn't try again: the Artifacts section
 * reloads the list, and references show their raw text meanwhile.
 */
export const useArtifactsLoaded = (): boolean => {
  const dispatch = useAppDispatch();
  const loaded = useAppSelector((s) => s.artifacts.loaded);
  const failed = useAppSelector((s) => s.artifacts.error !== null);
  useEffect(() => {
    if (!loaded && !failed) {
      void dispatch(loadArtifacts());
    }
  }, [dispatch, loaded, failed]);
  return loaded;
};

/**
 * Loads the list again when `missing` (a reference's id isn't in the loaded
 * list), at most once per REFERENCE_REFETCH_MS across all references: an
 * artifact made after the list loaded shows up without visiting the section.
 * A refetch inside the window waits for it to end.
 */
const useRefetchWhenMissing = (missing: boolean): (() => void) => {
  const dispatch = useAppDispatch();
  const store = useStore<RootState>();
  /** Loads now, or when the throttle window ends; a load that started after `since` already covers this reference. */
  const refetch = (since = Date.now()): number | null => {
    const { loading, loadStartedAt } = store.getState().artifacts;
    if (loadStartedAt !== null && loadStartedAt > since) {
      return null;
    }
    const wait = loadStartedAt === null ? 0 : loadStartedAt + REFERENCE_REFETCH_MS - Date.now();
    if (wait > 0) {
      return window.setTimeout(() => refetch(since), wait);
    }
    if (!loading) {
      void dispatch(loadArtifacts());
    }
    return null;
  };
  useEffect(() => {
    if (!missing) {
      return;
    }
    const timer = refetch();
    return () => {
      if (timer !== null) {
        window.clearTimeout(timer);
      }
    };
    // Once per time the reference goes missing, not on each load it starts.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [missing]);
  return () => void refetch();
};

/**
 * A reference to an artifact, as a link that opens it in the app at the
 * revision it names (ADR 0084). It shows the title or name once the list
 * has loaded. An id the list lacks stays a link showing its raw text, and
 * the list is refetched in case the artifact is new.
 */
export const ArtifactRef = ({ id, rev, raw }: ArtifactRefProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const loaded = useArtifactsLoaded();
  const artifact = useAppSelector((s) => s.artifacts.items.find((item) => item.id === id));
  const unresolved = loaded && artifact === undefined;
  const refetch = useRefetchWhenMissing(unresolved);
  const label = artifact === undefined ? raw : `${artifact.title ?? artifact.name}${rev === null ? "" : ` (r${rev})`}`;
  return (
    <a
      href={`#${id}`}
      className={unresolved ? styles.unresolved : styles.link}
      title={unresolved ? "not in the store yet" : raw}
      onClick={(event) => {
        event.preventDefault();
        if (unresolved) {
          refetch();
        }
        dispatch(artifactLinkOpened({ id, rev }));
      }}
    >
      {label}
    </a>
  );
};
