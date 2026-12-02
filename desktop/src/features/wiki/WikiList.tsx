import { useEffect, type JSX, type ReactNode } from "react";
import type { WikiScopeKind } from "../../api";
import { Banner } from "../../ui/Banner";
import { ChipButton } from "../../ui/ChipButton";
import { GlobalIcon, LocalIcon, ProjectIcon, RepoIcon } from "../../ui/icons";
import { Tag, type Tone } from "../../ui/Tag";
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

const kindIcons: Readonly<Record<WikiScopeKind, ReactNode>> = {
  repo: <RepoIcon />,
  project: <ProjectIcon />,
  local: <LocalIcon />,
  global: <GlobalIcon />,
};

/** A stale or unreachable scope is named by a Tag, so the state never rests on colour alone. */
const statusTags: Readonly<Record<string, { readonly label: string; readonly tone: Tone }>> = {
  stale: { label: "stale", tone: "warning" },
  unreachable: { label: "unreachable", tone: "danger" },
};

/** The wiki's sidebar: a chip per visible scope, then the chosen scope's pages as a tree. */
export const WikiList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scopes = useAppSelector((s) => s.wiki.scopes);
  const scope = useAppSelector((s) => s.wiki.scope);
  const workspace = useAppSelector((s) => s.wiki.workspace);
  const cached = useAppSelector((s) => scope !== null && s.wiki.pagesByScope[scope] !== undefined);
  const globalStatus = scopes.find((item) => item.scope === "global")?.status;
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
        {scopes.map((item) => {
          // Any status but ok gets a Tag: the known ones in their tone, others as plain text.
          const status = item.status === "ok" ? undefined : (statusTags[item.status] ?? { label: item.status, tone: "neutral" as const });
          return (
            <ChipButton key={item.scope} pressed={item.scope === scope} onClick={() => dispatch(wikiScopeChosen(item.scope))} icon={kindIcons[item.kind]}>
              <span className={styles.name}>{item.scope}</span> <span className={styles.kind}>{kindLabels[item.kind]}</span>
              {status !== undefined && (
                <>
                  {" "}
                  <Tag tone={status.tone}>{status.label}</Tag>
                </>
              )}
            </ChipButton>
          );
        })}
      </div>
      {globalStatus === "unreachable" && scope === "global" && (
        <Banner severity="error">Global is unreachable. Showing the pages cached on this machine.</Banner>
      )}
      <WikiTree />
    </div>
  );
};
