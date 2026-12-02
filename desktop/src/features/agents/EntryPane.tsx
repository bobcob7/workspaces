import { Button, Chip, Tab, Tabs, Tooltip, Typography, useMediaQuery } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import { api, type Entry, type LoopAttention, type OpenWith } from "../../api";
import { repoLabel } from "../../format";
import { isWeb } from "../../platform";
import { useAppDispatch, useAppSelector } from "../../store";
import { DisabledReason } from "../../ui/DisabledReason";
import { EmptyState } from "../../ui/EmptyState";
import { InlineEditor } from "../../ui/InlineEditor";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { IconButton as UiIconButton } from "../../ui/IconButton";
import { Tag } from "../../ui/Tag";
import { type MenuItemSpec } from "../../ui/OverflowMenu";
import { ConversationView } from "../conversation/ConversationView";
import { ReplyBox } from "../terminals/ReplyBox";
import { TerminalView } from "../terminals/TerminalView";
import {
  attachKey,
  closeTerminal,
  dirKey,
  openTerminal,
  terminalShown,
  type TerminalInfo,
} from "../terminals/terminalsSlice";
import { ownerRepo } from "../reviews/groups";
import { reviewSelected } from "../reviews/reviewsSlice";
import { agentViewChosen, noticeShown, sectionChosen, selected, type AgentView } from "../ui/uiSlice";
import { openWorkspace, renameEntry, setEntryHidden, stopAgent } from "./agentsSlice";
import { attachAction } from "./undo";
import { ChildrenCard } from "./ChildrenCard";
import { EnvBadge } from "./EnvBadge";
import { StatusDot } from "../../ui/StatusDot";
import { childrenOf, dotStatusOf, isLive, statusLabels } from "./status";
import { RemoveDialog, asError } from "./RemoveDialog";
import { entryActions, type ActionState } from "./remote";
import { ProjectTag } from "../wiki/ProjectTag";
import { RootProgress } from "./RootProgress";
import { ScopeBadges } from "./ScopeBadges";
import { parentOf } from "./tree";
import { RunCard } from "./RunCard";
import { readDetailsExpanded, writeDetailsExpanded } from "./detailsPreference";
import { isRunnerRunning, modelTooltip, stepLabel, tokensLine } from "./runner";
import styles from "./EntryPane.module.css";

const PHONE_QUERY = "(max-width:720px)";

export interface EntryPaneProps {
  readonly entry: Entry;
}

/** The terminal shown for an entry: its agent's attach terminal, or the shell terminal linked to its workspace. */
const terminalFor = (items: readonly TerminalInfo[], entry: Entry): TerminalInfo | undefined => {
  if (entry.kind === "agent" && entry.sessionId !== null) {
    const key = attachKey(entry.sessionId);
    return items.find((t) => t.key === key);
  }
  if (entry.kind === "shell" && entry.workspaceId !== null) {
    return items.find((t) => t.spec.kind === "shell" && t.workspaceId === entry.workspaceId);
  }
  return undefined;
};

const attentionLabel = (attention: LoopAttention): string => (attention === "blocked" ? "Blocked" : "Needs attention");

const EyeOffIcon = (): JSX.Element => (
  <svg
    width="14"
    height="14"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="2"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M10.6 5.1A10.6 10.6 0 0 1 12 5c6.4 0 10 7 10 7a17.6 17.6 0 0 1-2.8 3.7M6.6 6.6C3.7 8.4 2 12 2 12s3.6 7 10 7a9.6 9.6 0 0 0 5.4-1.6" />
    <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
    <path d="m3 3 18 18" />
  </svg>
);

export const EntryPane = ({ entry }: EntryPaneProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const isRunner = entry.runner === "ws";
  const run = entry.wsRunner;
  const stepText = stepLabel(run);
  const usageText = run?.usage ? tokensLine(run.usage) : null;
  const terminal = useAppSelector((s) => terminalFor(s.terminals.items, entry));
  const termKey = terminal?.key ?? (entry.kind === "agent" && entry.sessionId !== null ? attachKey(entry.sessionId) : null);
  const busy = useAppSelector((s) => s.agents.busy.includes(entry.key));
  const view = useAppSelector((s) => s.ui.agentView);
  const dirTerminal = useAppSelector((s) => s.terminals.items.find((t) => t.key === dirKey(entry.key)));
  const reviewing = useAppSelector((s) =>
    s.reviews.view?.prs.find((pr) => pr.reviews.some((r) => r.workspaceId === entry.workspaceId)),
  );
  const parent = useAppSelector((s) => parentOf(s.agents.entries, entry));
  const children = useAppSelector((s) => childrenOf(s.agents.entries, entry));
  const crossParent = parent !== undefined && parent.environment !== entry.environment;
  const environment = useAppSelector((s) => s.environments.items.find((env) => env.name === entry.environment));
  const remote = entry.environment !== "local";
  const actions = entryActions(entry, environment, Date.now());
  const phone = useMediaQuery(PHONE_QUERY);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [expanded, setExpanded] = useState(readDetailsExpanded);
  const toggleExpanded = (): void => {
    const next = !expanded;
    setExpanded(next);
    writeDetailsExpanded(next);
  };
  // A phone keeps its own Details toggle and always shows the progress and child cards.
  const detailsShown = phone ? detailsOpen : expanded;
  const cardsShown = phone || expanded;
  const [confirming, setConfirming] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [opening, setOpening] = useState<OpenWith | null>(null);
  const openIn = (openWith: OpenWith): void => {
    setOpening(openWith);
    void dispatch(openWorkspace({ entry, with: openWith })).finally(() => setOpening(null));
  };
  const renamable = entry.workspaceId !== null && entry.kind !== "unknown";
  const attach = (): void => {
    const action = attachAction(entry);
    if (action === null || !actions.attach.enabled) {
      return;
    }
    dispatch(action);
  };
  // Attach when an agent that's running is selected, as agent view does.
  // A stopped one waits for Resume, since attaching restarts it.
  useEffect(() => {
    if (!isRunner && entry.kind === "agent" && isLive(entry.status) && entry.status !== "starting") {
      attach();
    }
  }, [entry.key]);
  const openShell = (): void => {
    if (dirTerminal === undefined || dirTerminal.state === "exited") {
      dispatch(
        openTerminal({
          key: dirKey(entry.key),
          title: entry.name,
          spec: { kind: "dir", cwd: entry.path },
        }),
      );
    }
    dispatch(agentViewChosen("shell"));
  };
  const attached = terminal !== undefined && terminal.state !== "exited";
  const isAgent = entry.kind === "agent" && entry.sessionId !== null;
  // Without a shell terminal for this entry, the shell view falls back to the conversation.
  // A remote agent's conversation isn't read here, so its pane opens on Terminal.
  const requestedView: AgentView =
    isRunner && view === "terminal" ? "conversation" : remote && view === "conversation" ? "terminal" : view;
  const fallbackView: AgentView = remote ? "terminal" : "conversation";
  const shownView: AgentView = requestedView === "shell" && dirTerminal === undefined ? fallbackView : requestedView;
  const shellShown = shownView === "shell" && dirTerminal !== undefined;
  const showConversation = isAgent && !remote && shownView === "conversation";
  // The conversation types into the hidden terminal, so it counts as shown
  // and isn't the one detached to make room for another.
  useEffect(() => {
    if (showConversation && termKey !== null && terminal !== undefined) {
      dispatch(terminalShown(termKey));
    }
  }, [showConversation, termKey, terminal?.generation]);
  const removable = entry.kind !== "shell" && entry.kind !== "unknown";
  const loopRun = entry.loopRun;
  const hideable = renamable && !loopRun?.attention;
  const canStopAgent = !isRunner && isAgent && isLive(entry.status);
  const canStopRunner = isRunnerRunning(entry);
  const canDetach = isAgent && attached && termKey !== null;
  const reasonOf = (state: ActionState): string | undefined => (state.enabled ? undefined : state.reason || "Not available right now");
  const openDisabled = (state: ActionState): string | undefined => {
    if (entry.kind === "pending") return "ws is still handing this workspace to its session";
    if (busy) return "Working…";
    if (opening !== null) return "Opening…";
    return reasonOf(state);
  };
  const stop = async (): Promise<void> => {
    try {
      await dispatch(stopAgent(entry)).unwrap();
    } catch {
      return;
    }
    dispatch(
      noticeShown({
        severity: "info",
        message: `Stopped ${entry.name}`,
        ...(isRunner ? {} : { action: { label: "Resume", command: { kind: "resumeAgent", target: entry.key } } }),
      }),
    );
  };
  const toggleHidden = async (): Promise<void> => {
    const hidden = !entry.hidden;
    try {
      await dispatch(setEntryHidden({ entry, hidden })).unwrap();
    } catch {
      return;
    }
    dispatch(
      noticeShown(
        hidden
          ? { severity: "info", message: `Hid ${entry.name}`, undo: { kind: "unhide", target: entry.key } }
          : { severity: "info", message: `Unhid ${entry.name}` },
      ),
    );
  };
  const openItems: MenuItemSpec[] = [
    ...(isWeb()
      ? []
      : [
          {
            label: "Open in editor",
            disabledReason: openDisabled(actions.openFolder),
            onSelect: () => openIn("editor"),
          },
          {
            label: "Open folder",
            disabledReason: openDisabled(actions.openFolder),
            onSelect: () => openIn("fileManager"),
          },
        ]),
    ...(remote
      ? []
      : [
          {
            label: "Open terminal",
            disabledReason: entry.kind === "pending" ? openDisabled(actions.openFolder) : undefined,
            onSelect: openShell,
          },
        ]),
  ];
  const primaryActions: PaneAction[] = [
    ...(isAgent && !isRunner && !attached
      ? [
          {
            id: "attach",
            label: isLive(entry.status) ? "Attach" : "Resume",
            onSelect: attach,
            disabledReason: reasonOf(actions.attach),
            busy,
          },
        ]
      : []),
    ...(openItems.length > 0
      ? [{ id: "open", label: "Open", onSelect: () => undefined, items: openItems, busy: opening !== null }]
      : []),
    ...(canStopAgent
      ? [{ id: "stop", label: "Stop", onSelect: () => void stop(), disabledReason: reasonOf(actions.stop), busy }]
      : []),
  ];
  const overflow: MenuItemSpec[] = [
    ...(canDetach ? [{ label: "Detach", onSelect: () => void dispatch(closeTerminal(termKey)) }] : []),
    ...(renamable
      ? [{ label: "Rename…", disabledReason: busy ? "Working…" : reasonOf(actions.rename), onSelect: () => setRenaming(true) }]
      : []),
    ...(hideable
      ? [
          {
            label: entry.hidden ? "Unhide" : "Hide",
            disabledReason: busy ? "Working…" : reasonOf(actions.hide),
            onSelect: () => void toggleHidden(),
          },
        ]
      : []),
    ...(canStopRunner
      ? [{ label: "Stop runner", disabledReason: busy ? "Working…" : reasonOf(actions.stopRunner), onSelect: () => void stop() }]
      : []),
    ...(removable
      ? [
          { divider: true as const },
          { label: "Remove…", danger: true, disabledReason: busy ? "Working…" : reasonOf(actions.remove), onSelect: () => setConfirming(true) },
        ]
      : []),
  ];
  const offline = remote && !entry.environmentOnline;
  return (
    <section className={styles.root} aria-label={entry.name}>
      <PaneHeader
        title={entry.name}
        status={<StatusDot status={dotStatusOf(entry.status)} label={statusLabels[entry.status]} showLabel />}
        tags={
          <>
            {!phone && (
              <UiIconButton
                label={expanded ? "Collapse details" : "Expand details"}
                icon={<span aria-hidden="true">{expanded ? "▴" : "▾"}</span>}
                aria-expanded={expanded}
                onClick={toggleExpanded}
              />
            )}
            {phone && (
              <UiIconButton
                label="Details"
                icon={<span aria-hidden="true">{detailsOpen ? "▴" : "▾"}</span>}
                aria-expanded={detailsOpen}
                onClick={() => setDetailsOpen((o) => !o)}
              />
            )}
            {entry.model !== null && (
              <Tooltip title={modelTooltip(entry) ?? ""} disableHoverListener={modelTooltip(entry) === undefined}>
                <span>
                  <Tag>{entry.model}</Tag>
                </span>
              </Tooltip>
            )}
            {remote && <EnvBadge label={entry.environment} />}
            {offline && <EnvBadge label="offline" warn />}
            {entry.environmentOnline && entry.snapshotStale && <EnvBadge label="stale" warn />}
            {entry.stale === true && <Tag tone="warning">Started before the daemon</Tag>}
            {children.length > 0 && <Tag>{`${children.length} children`}</Tag>}
            {entry.repos.map((r) => (
              <Tag key={r.path}>{repoLabel(r.id, r.ref)}</Tag>
            ))}
            {entry.workspaceId !== null && !remote && <ProjectTag workspaceId={entry.workspaceId} />}
          </>
        }
        actions={primaryActions}
        overflow={overflow}
        titleEditor={
          renaming ? (
            <InlineEditor
              value={entry.name}
              label="Name"
              autoFocus
              validate={(value) =>
                value.trim() === "" ? "Name can't be empty" : /\s/.test(value.trim()) ? "Name can't contain spaces" : null
              }
              onCancel={() => setRenaming(false)}
              onSave={async (value) => {
                try {
                  await dispatch(renameEntry({ entry, name: value.trim() })).unwrap();
                } catch (caught) {
                  throw asError(caught, "Couldn't rename the agent.");
                }
                setRenaming(false);
              }}
            />
          ) : undefined
        }
      />
      {renaming && entry.workspaceId !== null && (
        <Typography variant="caption" component="p" color="text.secondary">
          {`The directory stays ${entry.workspaceId}.`}
        </Typography>
      )}
      {remote && isAgent && !isRunner && offline && <DisabledReason id={`offline-${entry.key}`}>{actions.attach.reason}</DisabledReason>}
      {isAgent && !isRunner && (
        <Tabs aria-label="View" value={shownView} onChange={(_e, value: AgentView) => dispatch(agentViewChosen(value))}>
          <Tab value="conversation" label="Conversation" disabled={!actions.conversation.enabled} />
          <Tab value="terminal" label="Terminal" />
          {dirTerminal !== undefined && <Tab value="shell" label="Shell" />}
        </Tabs>
      )}
      {(detailsShown || cardsShown) && (
        <div className={styles.details}>
          {detailsShown && (
            <div className={styles.facts}>
              {phone && entry.stale === true && (
                <Chip size="small" variant="outlined" label="old environment" title="Started before the background service; ws restart gives it the new environment" />
              )}
              <div className={styles.meta}>
                {remote ? (
                  <span className={styles.mono} title={actions.openFolder.reason}>
                    {entry.path}
                  </span>
                ) : (
                  <button
                    type="button"
                    className={styles.path}
                    title="Open in the file manager"
                    onClick={() => void dispatch(openWorkspace({ entry, with: "fileManager" }))}
                  >
                    {entry.path}
                  </button>
                )}
                {crossParent && (
                  <span className={styles.note}>{`Started on ${entry.environment} from ${parent.name} on ${parent.environment}`}</span>
                )}
                {!crossParent && remote && parent !== undefined && (
                  <span className={styles.note}>Runs on {entry.environment}, like its parent</span>
                )}
                {parent === undefined && entry.scopeParent !== null && (
                  <span className={styles.note}>{`Started from ${entry.scopeParent.workspaceId} on ${entry.scopeParent.environment}`}</span>
                )}
                {entry.sessionId !== null && <span className={styles.mono}>session {entry.sessionId}</span>}
                {run?.endpoint && <span className={styles.mono}>endpoint {run.endpoint}</span>}
                {stepText !== null && <Chip size="small" variant="outlined" label={stepText} />}
                {usageText !== null && <Chip size="small" variant="outlined" label={usageText} />}
                {entry.repos.map((r) => (
                  <Chip key={r.path} size="small" label={repoLabel(r.id, r.ref)} title={r.id} />
                ))}
                {parent !== undefined && (
                  <Chip
                    size="small"
                    variant="outlined"
                    clickable
                    className={styles.parentChip}
                    label={`↳ ${parent.name}`}
                    title={
                      crossParent
                        ? "Started from this workspace; removed by the controller after it is removed"
                        : "Started from this workspace, and removed with it"
                    }
                    onClick={() => dispatch(selected(parent.key))}
                  />
                )}
                {entry.scope !== null && <ScopeBadges scope={entry.scope} />}
                {loopRun !== null && loopRun.attention !== null && (
                  <Chip
                    size="small"
                    color="warning"
                    label={attentionLabel(loopRun.attention)}
                    title={`A run of loop ${loopRun.loop}; shown until it's resolved`}
                  />
                )}
                {loopRun !== null && <Chip size="small" variant="outlined" label={`Loop ${loopRun.loop}`} />}
                {entry.hidden && (
                  <Chip
                    size="small"
                    icon={<EyeOffIcon />}
                    label="Hidden"
                    title="Left out of the Agents list's groups and the waiting count; Unhide shows it"
                  />
                )}
                {reviewing !== undefined && (
                  <Chip
                    size="small"
                    color="primary"
                    variant="outlined"
                    clickable
                    label={`Reviewing ${ownerRepo(reviewing.repo)}#${reviewing.number}`}
                    onClick={() => {
                      dispatch(reviewSelected(reviewing.key));
                      dispatch(sectionChosen("reviews"));
                    }}
                  />
                )}
              </div>
              {entry.detail !== null && <p className={styles.detail}>{entry.detail}</p>}
              {entry.intent !== null && (
                <details className={styles.intent}>
                  <summary>Task</summary>
                  <p>{entry.intent}</p>
                </details>
              )}
              {entry.result !== null && <p className={styles.result}>{entry.result}</p>}
              {entry.links.length > 0 && (
                <div className={styles.links}>
                  {entry.links.map((link) => (
                    <Chip
                      key={link.href}
                      size="small"
                      color="primary"
                      variant="outlined"
                      clickable
                      label={link.href.replace(/^https:\/\/github\.com\//, "")}
                      onClick={() => void api.openExternal(link.href)}
                    />
                  ))}
                </div>
              )}
            </div>
          )}
          {cardsShown && (
            <>
              <RootProgress entry={entry} />
              <ChildrenCard entry={entry} />
              {run !== null && <RunCard entry={entry} run={run} />}
            </>
          )}
        </div>
      )}
      {remote && isAgent && !isRunner && <p className={styles.note}>{actions.conversation.reason}</p>}
      {shellShown && dirTerminal !== undefined ? (
        <TerminalView terminalKey={dirTerminal.key} generation={dirTerminal.generation} />
      ) : showConversation && entry.sessionId !== null ? (
        <>
          <ConversationView
            sessionId={entry.sessionId}
            workspaceId={isRunner ? entry.workspaceId : null}
            status={entry.status}
            detail={entry.detail}
            onShowTerminal={() => dispatch(agentViewChosen("terminal"))}
            linkWorkspaceId={remote ? null : entry.workspaceId}
          />
          {terminal !== undefined && termKey !== null && (
            <ReplyBox terminalKey={termKey} disabled={!attached || terminal.state === "opening"} citeWorkspaceId={remote ? null : entry.workspaceId} />
          )}
        </>
      ) : terminal !== undefined && termKey !== null ? (
        <>
          <TerminalView terminalKey={termKey} generation={terminal.generation} />
          {isAgent && (
            <ReplyBox terminalKey={termKey} disabled={!attached || terminal.state === "opening"} citeWorkspaceId={remote ? null : entry.workspaceId} />
          )}
        </>
      ) : isAgent && !isRunner && entry.status !== "starting" ? (
        // Not attached: the terminal tab explains it and offers Attach (or Resume for a stopped agent).
        // An offline reason is the DisabledReason above, which the button names through aria-describedby.
        <EmptyState
          title="Not attached"
          action={
            <Button
              variant="outlined"
              onClick={attach}
              aria-disabled={!actions.attach.enabled || undefined}
              aria-describedby={actions.attach.enabled ? undefined : offline ? `offline-${entry.key}` : `attach-reason-${entry.key}`}
            >
              {isLive(entry.status) ? "Attach" : "Resume"}
            </Button>
          }
          secondary={!actions.attach.enabled && !offline ? <DisabledReason id={`attach-reason-${entry.key}`}>{reasonOf(actions.attach)}</DisabledReason> : undefined}
        >
          {isLive(entry.status) ? "Attach to show this agent's terminal here." : "Resume attaches to it and restarts it."}
        </EmptyState>
      ) : (
        <div className={styles.placeholder}>
          {entry.kind === "shell" && "This shell runs in another terminal."}
          {entry.kind === "pending" && "ws is still handing this workspace to its session."}
          {entry.kind === "unknown" && "This directory has no ws state; ws never deletes it."}
          {isAgent && !isLive(entry.status) && "The agent is stopped. Resume attaches to it and restarts it."}
          {isAgent && entry.status === "starting" && "The agent is starting."}
        </div>
      )}
      <RemoveDialog entry={entry} open={confirming} onClose={() => setConfirming(false)} />
    </section>
  );
};
