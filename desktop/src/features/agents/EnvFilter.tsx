import type { JSX } from "react";
import type { RemoteEnvironment } from "../../api";
import { ChipButton } from "../../ui/ChipButton";
import { StatusDot, type DotStatus } from "../../ui/StatusDot";
import styles from "./EnvFilter.module.css";

export interface EnvFilterProps {
  readonly environments: readonly RemoteEnvironment[];
  /** The chosen environment, `local` or a name; null for all. */
  readonly value: string | null;
  readonly onChange: (environment: string | null) => void;
}

/** The environment's state word beside its chip; the dot is never the only signal (ui/StatusDot). */
const dotStatus: Readonly<Record<RemoteEnvironment["status"], DotStatus>> = {
  online: "online",
  offline: "offline",
  unknown: "unknown",
  pending: "pending",
};

/** The Agents list's environment chips: All, This machine, and each environment with its status word (ADR 0075). */
export const EnvFilter = ({ environments, value, onChange }: EnvFilterProps): JSX.Element => (
  <div role="group" aria-label="Environment" className={styles.row}>
    <ChipButton pressed={value === null} onClick={() => onChange(null)}>
      All
    </ChipButton>
    <ChipButton pressed={value === "local"} onClick={() => onChange("local")}>
      This machine
    </ChipButton>
    {environments.map((env) => (
      <ChipButton key={env.name} pressed={value === env.name} onClick={() => onChange(env.name)}>
        {env.name} <StatusDot status={dotStatus[env.status]} label={env.status} showLabel />
      </ChipButton>
    ))}
  </div>
);
