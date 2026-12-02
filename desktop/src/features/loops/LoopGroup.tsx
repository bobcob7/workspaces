import type { JSX } from "react";
import type { Loop } from "../../api";
import { until } from "../../format";
import { Banner } from "../../ui/Banner";
import { Disclosure } from "../../ui/Disclosure";
import { List, ListRow } from "../../ui/List";
import { StatusDot } from "../../ui/StatusDot";
import { Tag } from "../../ui/Tag";
import { loopLabel } from "./formValues";
import type { LoopGroup as LoopGroupData } from "./loopsSlice";
import styles from "./LoopGroup.module.css";

const nextText = (loop: Loop): string => {
  const next = until(loop.nextRunAt);
  return next === "" ? "—" : `next ${next}`;
};

/** A loop needs attention when its last run failed to start or ended with an error. */
const needsAttention = (loop: Loop): boolean => loop.lastRun !== null && loop.lastRun.error !== null;

const LoopRow = ({ loop, online }: { readonly loop: Loop; readonly online: boolean }): JSX.Element => {
  const status = !online ? "offline" : loop.paused ? "idle" : "online";
  const label = !online ? "Offline" : loop.paused ? "Paused" : "Active";
  return (
    <ListRow
      leading={<StatusDot status={status} label={label} />}
      primary={loopLabel(loop)}
      secondary={`every ${loop.every}${loop.paused ? "" : ` · ${nextText(loop)}`}`}
      trailing={
        <>
          {loop.paused && <Tag>Paused</Tag>}
          {needsAttention(loop) && <Tag tone="warning">Needs attention</Tag>}
        </>
      }
      muted={loop.paused}
    />
  );
};

export interface LoopGroupProps {
  readonly group: LoopGroupData;
  /** Shown above the loops; false for the plain list when no environment is enrolled. */
  readonly heading: boolean;
  readonly selected: string | null;
  readonly onSelect: (name: string, environment: string) => void;
}

/** One environment's loops: a disclosure with its state, a banner when it can't be used, and a row per loop. */
export const LoopGroup = ({ group, heading, selected, onSelect }: LoopGroupProps): JSX.Element => {
  const { environment, online, reason, stale, loopsUnknown, items } = group;
  const remote = environment !== "local";
  const title = remote ? environment : "This machine";
  const list = (
    <List
      label={heading ? `${title} loops` : "Loops"}
      items={items}
      getKey={(loop) => loop.name}
      selectedKey={selected}
      onSelect={(name) => onSelect(name, environment)}
      renderItem={(loop) => <LoopRow loop={loop} online={online} />}
      empty={<p className={styles.empty}>No loops yet.</p>}
    />
  );
  if (!heading) {
    return list;
  }
  return (
    <Disclosure
      id={`loops.${environment}`}
      level="group"
      defaultOpen
      count={items.length}
      title={
        <span className={styles.heading}>
          <StatusDot status={online ? "online" : "offline"} label={online ? "Online" : "Offline"} showLabel />
          {title}
          {remote && stale && online && <Tag tone="warning">Stale</Tag>}
        </span>
      }
    >
      {!online && (
        <Banner severity="warning">{`${reason}. Loops on ${title} don't run while it is offline; missed runs are skipped, not made up`}</Banner>
      )}
      {remote && loopsUnknown && online && <Banner severity="info">{`${title} runs an older ws: its loops can't run from here`}</Banner>}
      {list}
    </Disclosure>
  );
};
