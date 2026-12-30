import { Button, Chip, Tab, Tabs, Tooltip, Typography, useMediaQuery } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import { api, type Entry, type LoopAttention, type OpenWith } from "../../api";
import { asError } from "../../errors";
import { repoLabel } from "../../format";
import { isWeb } from "../../platform";
import { useAppDispatch, useAppSelector } from "../../store";
import { DisabledReason } from "../../ui/DisabledReason";
import { EmptyState } from "../../ui/EmptyState";
import { SplitPane } from "../../ui/SplitPane";
import { InlineEditor } from "../../ui/InlineEditor";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { Tag } from "../../ui/Tag";
import { ArrowReturnIcon, ChevronDownIcon, ChevronUpIcon, EyeOffIcon } from "../../ui/icons";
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
import { WaitingBanner } from "./WaitingBanner";
import { EnvBadge } from "./EnvBadge";
import { StatusDot } from "../../ui/StatusDot";
import { childrenOf, dotStatusOf, isLive, statusLabels } from "./status";
import { RemoveDialog } from "./RemoveDialog";
import { entryActions, type ActionState } from "./remote";
import { ProjectTag } from "../wiki/ProjectTag";
import { RootProgress } from "./RootProgress";
import { ScopeBadges } from "./ScopeBadges";
import { mailKey } from "../mail/mailSlice";
import { openForPerson } from "../conversation/rows";
import { parentOf } from "./tree";
import { RunCard } from "./RunCard";
import { readDetailsExpanded, writeDetailsExpanded } from "./detailsPreference";
import { headlessLine, isDaemonRunner, isRunnerRunning, modelTooltip, runnerStopBlock, stepLabel, tokensLine } from "./runner";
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

const headlessMessageNote = "Talk to it in the Conversation tab's message box; there is no terminal for it.";

const attentionLabel = (attention: LoopAttention): string => (attention === "blocked" ? "Blocked" : "Needs attention");

export const EntryPane = ({ entry }: EntryPaneProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const isRunner = isDaemonRunner(entry);
  const isHeadless = entry.runner === "claude-headless";
  const run = entry.wsRunner;
  const stepText = stepLabel(run);
  const usageText = run?.usage ? tokensLine(run.usage) : null;
  const headlessText = headlessLine(entry.claudeHeadless);
  const terminal = useAppSelector((s) => terminalFor(s.terminals.items, entry));
  const termKey = terminal?.key ?? (entry.kind === "agent" && entry.sessionId !== null ? attachKey(entry.sessionId) : null);
  const busy = useAppSelector((s) => s.agents.busy.includes(entry.key));
  const view = useAppSelector((s) => s.ui.agentView);
  const dirTerminal = useAppSelector((s) => s.terminals.items.find((t) => t.key === dirKey(entry.key)));
  const reviewing = useAppSelector((s) =>
    s.reviews.view?.prs.find((pr) => pr.reviews.some((r) => r.workspaceId === entry.workspaceId)),
  );
  // Once the watch has delivered, its mail is newer than the listing's count.
  const watched = useAppSelector((s) => {
    const key = mailKey(entry.workspaceId ?? "", entry.environment);
    return entry.workspaceId !== null && s.mail.watch[key] !== undefined ? s.mail.byWorkspace[key]?.messages : undefined;
  });
  const openMessages = watched === undefined ? entry.openMessages : openForPerson(watched);
  const parent = useAppSelector((s) => parentOf(s.agents.entries, entry));
  const children = useAppSelector((s) => childrenOf(s.agents.entries, entry));
  const crossParent = parent !== undefined && parent.environment !== entry.environment;
  const environment = useAppSelector((s) => s.environments.items.find((env) => env.name === entry.environment));
  const remote = entry.environment !== "local";
  // Claude's own dialog owns the terminal, so the reply box must not type into it (design.md, rule 11).
  const blockedReason = entry.dialog !== null ? "Claude is showing a dialog. Answer it in the terminal." : undefined;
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
  const stopBlock = canStopRunner ? runnerStopBlock(entry) : undefined;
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
      ? [{ label: "Stop runner", disabledReason: busy ? "Working…" : reasonOf(actions.stopRunner) ?? (stopBlock === undefined ? undefined : `There is ${stopBlock}`), onSelect: () => void stop() }]
      : []),
    ...(removable
      ? [
          { divider: true as const },
          { label: "Remove…", danger: true, disabledReason: busy ? "Working…" : reasonOf(actions.remove), onSelect: () => setConfirming(true) },
        ]
      : []),
  ];
  const offline = remote && !entry.environmentOnline;
  const showDetailsBlock = detailsShown || cardsShown;
  const split = !phone && showDetailsBlock;
  const detailsBlock = showDetailsBlock ? (
      <div className={`${styles.details} ${split ? styles.detailsSplit : ""}`}>
        {detailsShown && (
          <div className={styles.facts}>
            {entry.stale === true && (
              <p id="agents-detail-offline" className={styles.factNote}>
                Started before the daemon; ws restart gives it the new environment
              </p>
            )}
            <div className={styles.meta}>
              {remote ? (
                <Tooltip title={actions.openFolder.reason ?? ""} disableHoverListener={actions.openFolder.reason === undefined}>
                  <span className={styles.mono}>{entry.path}</span>
                </Tooltip>
              ) : (
                <Tooltip title="Open in the file manager">
                  <button
                    type="button"
                    className={styles.path}
                    aria-label={entry.path}
                    onClick={() => void dispatch(openWorkspace({ entry, with: "fileManager" }))}
                  >
                    {entry.path}
                  </button>
                </Tooltip>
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
              {headlessText !== null && <Chip size="small" variant="outlined" label={headlessText} />}
              {isRunner && openMessages > 0 && (
                <Chip
                  size="small"
                  color="warning"
                  label={`${openMessages} open`}
                  aria-label={`${openMessages} open ${openMessages === 1 ? "message" : "messages"}`}
                />
              )}
              {entry.repos.map((r) => (
                <Tooltip key={`${r.id}@${r.ref}`} title={r.id}>
                  <Chip size="small" label={repoLabel(r.id, r.ref)} />
                </Tooltip>
              ))}
              {parent !== undefined && (
                <Tooltip
                  title={
                    crossParent
                      ? "Started from this workspace; removed by the controller after it is removed"
                      : "Started from this workspace, and removed with it"
                  }
                >
                  <Chip
                    size="small"
                    variant="outlined"
                    clickable
                    className={styles.parentChip}
                    icon={<ArrowReturnIcon />}
                    label={parent.name}
                    aria-label={parent.name}
                    onClick={() => dispatch(selected(parent.key))}
                  />
                </Tooltip>
              )}
              {entry.scope !== null && <ScopeBadges scope={entry.scope} />}
              {loopRun !== null && loopRun.attention !== null && (
                <Tooltip title={`A run of loop ${loopRun.loop}; shown until it's resolved`}>
                  <Chip size="small" color="warning" label={attentionLabel(loopRun.attention)} />
                </Tooltip>
              )}
              {loopRun !== null && <Chip size="small" variant="outlined" label={`Loop ${loopRun.loop}`} />}
              {entry.hidden && (
                <Tooltip title="Left out of the Agents list's groups and the waiting count; Unhide shows it">
                  <Chip size="small" icon={<EyeOffIcon />} label="Hidden" />
                </Tooltip>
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
            {loopRun !== null && loopRun.attention !== null && (
              <p className={styles.factNote}>{`A run of loop ${loopRun.loop}; shown until it's resolved`}</p>
            )}
            {entry.hidden && (
              <p className={styles.factNote}>Left out of the Agents list's groups and the waiting count; Unhide shows it</p>
            )}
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
  ) : null;
  const lower = (
    <div className={styles.rest}>
        {!remote && entry.workspaceId !== null && <WaitingBanner workspaceId={entry.workspaceId} />}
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
              terminal={!isRunner}
              onShowTerminal={() => dispatch(agentViewChosen("terminal"))}
              linkWorkspaceId={remote ? null : entry.workspaceId}
              mailWorkspaceId={isRunner ? entry.workspaceId : null}
              mailEnvironment={remote ? entry.environment : undefined}
            />
            {terminal !== undefined && termKey !== null && (
              <ReplyBox terminalKey={termKey} disabled={!attached || terminal.state === "opening"} blockedReason={blockedReason} citeWorkspaceId={remote ? null : entry.workspaceId} />
            )}
          </>
        ) : terminal !== undefined && termKey !== null ? (
          <>
            <TerminalView terminalKey={termKey} generation={terminal.generation} />
            {isAgent && (
              <ReplyBox terminalKey={termKey} disabled={!attached || terminal.state === "opening"} blockedReason={blockedReason} citeWorkspaceId={remote ? null : entry.workspaceId} />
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
    </div>
  );
  return (
    <section className={styles.root} aria-label={entry.name}>
      <PaneHeader
        title={entry.name}
        status={<StatusDot status={dotStatusOf(entry.status)} label={statusLabels[entry.status]} showLabel />}
        tags={
          <>
            {!phone && (
              <Button size="small" startIcon={expanded ? <ChevronUpIcon /> : <ChevronDownIcon />} aria-expanded={expanded} onClick={toggleExpanded}>
                Details
              </Button>
            )}
            {phone && (
              <Button
                size="small"
                startIcon={detailsOpen ? <ChevronUpIcon /> : <ChevronDownIcon />}
                aria-expanded={detailsOpen}
                onClick={() => setDetailsOpen((o) => !o)}
              >
                Details
              </Button>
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
              <Tag key={`${r.id}@${r.ref}`}>{repoLabel(r.id, r.ref)}</Tag>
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
      {offline && <p className={styles.note}>{`${entry.environment} is offline; the last known status is shown`}</p>}
      {entry.environmentOnline && entry.snapshotStale && (
        <p className={styles.note}>{`${entry.environment} hasn't reported lately; the status may be old`}</p>
      )}
      {remote && isAgent && !isRunner && offline && <DisabledReason id={`offline-${entry.key}`}>{actions.attach.reason}</DisabledReason>}
      {isHeadless && isAgent && <p className={styles.note}>{headlessMessageNote}</p>}
      {isAgent && !isRunner && (
        <Tabs aria-label="View" value={shownView} onChange={(_e, value: AgentView) => dispatch(agentViewChosen(value))}>
          <Tab value="conversation" label="Conversation" disabled={!actions.conversation.enabled} />
          <Tab value="terminal" label="Terminal" />
          {dirTerminal !== undefined && <Tab value="shell" label="Shell" />}
        </Tabs>
      )}
      {split ? (
        <div className={styles.splitHost}>
          <SplitPane
            id="agentDetailsHeight"
            orientation="horizontal"
            defaultSize={200}
            min={80}
            max="70%"
            secondaryMin={160}
            label="Resize details"
            primary={detailsBlock}
            secondary={lower}
          />
        </div>
      ) : (
        <>
          {detailsBlock}
          {lower}
        </>
      )}
      <RemoveDialog entry={entry} open={confirming} onClose={() => setConfirming(false)} />
    </section>
  );
};
