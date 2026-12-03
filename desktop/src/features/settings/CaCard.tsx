import { Alert, Button, Checkbox, CircularProgress, FormControlLabel } from "@mui/material";
import { useCallback, useEffect, useId, useState, type JSX } from "react";
import { api as backend, toAppError, type Api, type CaInfo, type CaStatus } from "../../api";
import { rotateCa } from "../environments/environmentsSlice";
import { useAppDispatch, useAppSelector } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DisabledReason } from "../../ui/DisabledReason";
import { CopyButton } from "./CopyButton";
import styles from "./EnvironmentsGroup.module.css";

const canCopy = (): boolean => typeof navigator !== "undefined" && navigator.clipboard !== undefined;

const dateOf = (iso: string): string => iso.slice(0, 10);

const CaLine = ({ label, ca }: { readonly label: string; readonly ca: CaInfo }): JSX.Element => (
  <div className={styles.caLine}>
    <span className={styles.caLabel}>{label}</span>
    <code className={styles.mono} aria-label={`${label} fingerprint`}>
      {ca.fingerprint.slice(0, 16)}
    </code>
    <span className={styles.muted}>expires {dateOf(ca.notAfter)}</span>
    {canCopy() && <CopyButton label={`${label} fingerprint`} text={ca.fingerprint} />}
  </div>
);

interface CaCardProps {
  readonly client?: Pick<Api, "environmentsCaStatus">;
}

/** The certificate authority that signs the environments' certificates, and its rotation (ADR 0075). */
export const CaCard = ({ client = backend }: CaCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const items = useAppSelector((s) => s.environments.items);
  const reasonId = useId();
  const [status, setStatus] = useState<CaStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [stranded, setStranded] = useState<readonly string[]>([]);
  const load = useCallback(async (): Promise<void> => {
    try {
      setStatus(await client.environmentsCaStatus());
      setError(null);
    } catch (err: unknown) {
      setError(toAppError(err).message);
    }
  }, [client]);
  useEffect(() => {
    void load();
  }, [load]);
  /** Runs a rotation step; returns ws's message when it failed, or null. */
  const rotate = async (finish: boolean): Promise<string | null> => {
    setBusy(true);
    const result = await dispatch(rotateCa({ finish, force: finish && force }));
    setBusy(false);
    let failure: string | null = null;
    if (rotateCa.fulfilled.match(result)) {
      setError(null);
      setStranded(result.payload.stranded);
      setForce(false);
    } else {
      failure = result.payload?.message ?? result.error.message ?? "rotating the CA failed";
      setError(failure);
    }
    await load();
    return failure;
  };
  if (status === null) {
    return (
      <div className={styles.card} aria-label="Certificate authority">
        {error === null ? <CircularProgress size={18} aria-label="Loading the CA" /> : <Alert severity="error">{error}</Alert>}
      </div>
    );
  }
  const onOld = status.environmentsOnOld;
  const oldNames = items.filter((env) => env.certCa === "old").map((env) => env.name);
  const finishBlocked = onOld > 0 && !force;
  const rotateReason = status.old !== null ? "A rotation is already running. Finish it first." : null;
  const finishReason = finishBlocked ? `Move the ${onOld} environments to the new CA, or tick Force.` : null;
  return (
    <div className={styles.card} role="group" aria-label="Certificate authority">
      <h2 className={styles.subtitle}>Certificate authority</h2>
      {error !== null && <Alert severity="error">{error}</Alert>}
      {status.warnings.map((warning) => (
        <Alert key={warning} severity="warning">
          {warning}
        </Alert>
      ))}
      {status.current === null ? <p className={styles.muted}>No CA yet; adding the first environment creates it.</p> : <CaLine label="Current CA" ca={status.current} />}
      {status.old !== null && (
        <>
          <CaLine label="Old CA" ca={status.old} />
          <p className={styles.muted}>{onOld} environments still on the old CA</p>
        </>
      )}
      {stranded.length > 0 && <Alert severity="warning">Stranded, enroll again: {stranded.join(", ")}</Alert>}
      <div className={styles.buttons}>
        <Button
          size="small"
          variant="outlined"
          disabled={busy || rotateReason !== null}
          aria-describedby={rotateReason !== null ? `${reasonId}-rotate` : undefined}
          onClick={() => setConfirming(true)}
        >
          Rotate CA…
        </Button>
        {rotateReason !== null && <DisabledReason id={`${reasonId}-rotate`}>{rotateReason}</DisabledReason>}
      </div>
      {status.old !== null && (
        <div className={styles.buttons}>
          <Button
            size="small"
            variant="outlined"
            disabled={busy || finishBlocked}
            aria-describedby={finishReason !== null ? `${reasonId}-finish` : undefined}
            onClick={() => void rotate(true)}
          >
            Finish rotation
          </Button>
          {finishReason !== null && <DisabledReason id={`${reasonId}-finish`}>{finishReason}</DisabledReason>}
        </div>
      )}
      {status.old !== null && onOld > 0 && (
        <>
          <p className={styles.muted}>{onOld} environments still use the old CA</p>
          <FormControlLabel
            control={<Checkbox size="small" checked={force} onChange={(e) => setForce(e.target.checked)} />}
            label={`Force${oldNames.length > 0 ? `: ${oldNames.join(", ")} will stop connecting` : ""}`}
          />
        </>
      )}
      <ConfirmDialog
        open={confirming}
        title="Rotate the CA?"
        confirmLabel="Rotate CA"
        tone="danger"
        onClose={() => setConfirming(false)}
        onConfirm={async () => {
          const failure = await rotate(false);
          if (failure !== null) {
            throw new Error(failure);
          }
        }}
      >
        <p>A new CA signs new certificates. Environments renew onto it on their own; finish the rotation once none use the old one.</p>
      </ConfirmDialog>
    </div>
  );
};
