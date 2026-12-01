import { useEffect, useRef, useState } from "react";
import { api, toAppError, type AppError, type Artifact, type ArtifactContent, type CommentList } from "../../api";
import { useAppSelector } from "../../store";

export interface ArtifactDetailData {
  readonly artifact: Artifact | null;
  readonly content: ArtifactContent | null;
  readonly comments: CommentList | null;
  readonly error: AppError | null;
  /** The revision on screen: the chosen one, else the latest. */
  readonly shownRev: number | null;
  readonly chooseRev: (rev: number) => void;
  /** Loads the artifact and its comments again, after a comment changed. */
  readonly reload: () => void;
  /** Loads everything again, after an error. */
  readonly retry: () => void;
}

/** One artifact's shown data: its summary and revisions, the chosen revision's bytes, and its comment threads. */
export const useArtifactDetail = (id: string): ArtifactDetailData => {
  const updatedAt = useAppSelector((s) => s.artifacts.items.find((item) => item.id === id)?.updatedAt ?? null);
  const requestedRev = useAppSelector((s) => (s.artifacts.selected === id ? s.artifacts.requestedRev : null));
  const linkNonce = useAppSelector((s) => s.artifacts.linkNonce);
  const [reloads, setReloads] = useState(0);
  const [retries, setRetries] = useState(0);
  const loadedRev = useRef<number | null>(null);
  const [artifact, setArtifact] = useState<Artifact | null>(null);
  const [chosenRev, setChosenRev] = useState<number | null>(requestedRev);
  const [content, setContent] = useState<ArtifactContent | null>(null);
  const [comments, setComments] = useState<CommentList | null>(null);
  const [showError, setShowError] = useState<AppError | null>(null);
  const [contentError, setContentError] = useState<AppError | null>(null);
  useEffect(() => {
    setChosenRev(requestedRev);
  }, [id, requestedRev, linkNonce]);
  const shownRev = chosenRev ?? artifact?.latest ?? null;
  const shownContent = content !== null && content.rev === shownRev ? content : null;

  useEffect(() => {
    let active = true;
    const load = async (): Promise<void> => {
      try {
        const [shown, threads] = await Promise.all([api.artifactShow(id), api.artifactComments(id)]);
        if (active) {
          setArtifact(shown);
          setComments(threads);
          setShowError(null);
        }
      } catch (err: unknown) {
        if (active) {
          setShowError(toAppError(err));
        }
      }
    };
    void load();
    return () => {
      active = false;
    };
  }, [id, updatedAt, reloads, retries]);

  useEffect(() => {
    if (shownRev === null || loadedRev.current === shownRev) {
      return;
    }
    let active = true;
    const load = async (): Promise<void> => {
      try {
        const read = await api.artifactRead(id, shownRev);
        if (active) {
          loadedRev.current = read.rev;
          setContent(read);
          setContentError(null);
        }
      } catch (err: unknown) {
        if (active) {
          setContentError(toAppError(err));
          setChosenRev(loadedRev.current);
        }
      }
    };
    void load();
    return () => {
      active = false;
    };
  }, [id, shownRev, retries]);

  return {
    artifact,
    content: shownContent,
    comments,
    error: showError ?? contentError,
    shownRev,
    chooseRev: setChosenRev,
    reload: () => setReloads((count) => count + 1),
    retry: () => {
      setShowError(null);
      setContentError(null);
      setRetries((count) => count + 1);
    },
  };
};
