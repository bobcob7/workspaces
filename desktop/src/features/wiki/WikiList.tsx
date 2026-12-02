import { useEffect, type JSX } from "react";
import type { WikiScopeKind } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { WikiTree } from "./WikiTree";
import { WorkspacePicker } from "./WorkspacePicker";
import { loadPages, loadScopes, wikiScopeChosen } from "./wikiSlice";
import styles from "./WikiList.module.css";

const kindLabels: Readonly<Record<WikiScopeKind, string>> = {
  repo: "Repo",
  project: "Project",
  local: "Local",
  global: "Global",
};

const kindIcons: Readonly<Record<WikiScopeKind, string>> = {
  repo: "◆",
  project: "▣",
  local: "⌂",
  global: "◎",
};

/** The wiki's sidebar: a chip per visible scope, then the chosen scope's pages as a tree. */
export const WikiList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scopes = useAppSelector((s) => s.wiki.scopes);
  const scope = useAppSelector((s) => s.wiki.scope);
  const workspace = useAppSelector((s) => s.wiki.workspace);
  const cached = useAppSelector((s) => scope !== null && s.wiki.pagesByScope[scope] !== undefined);
  useEffect(() => {
    void dispatch(loadScopes());
  }, [dispatch, workspace]);
  useEffect(() => {
    if (scope !== null && !cached) {
      void dispatch(loadPages(scope));
    }
  }, [dispatch, scope, cached]);
  return (
    <div className={styles.root}>
      <WorkspacePicker />
      <div className={styles.chips} role="group" aria-label="Scope">
        {scopes.map((item) => (
          <button
            key={item.scope}
            type="button"
            className={styles.chip}
            aria-pressed={item.scope === scope}
            onClick={() => dispatch(wikiScopeChosen(item.scope))}
          >
            <span aria-hidden="true" className={styles.icon}>
              {kindIcons[item.kind]}
            </span>
            <span className={styles.name}>{item.scope}</span>{" "}
            <span className={styles.kind}>{kindLabels[item.kind]}</span>
            {item.status !== "ok" && (
              <>
                {" "}
                <span className={styles.status}>{item.status}</span>
              </>
            )}
          </button>
        ))}
      </div>
      <WikiTree />
    </div>
  );
};
