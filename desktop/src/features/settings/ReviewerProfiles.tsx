import { Alert, Button, Chip, MenuItem, TextField } from "@mui/material";
import { useId, useState, type JSX } from "react";
import type { ConfigListing, ListedProfile, ProfileSource, Runs } from "../../api";
import { models } from "../create/NewAgentDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { DisabledReason } from "../../ui/DisabledReason";
import { Spinner } from "../../ui/Spinner";
import { ProfileEditor, runsLabels } from "./ProfileEditor";
import { RemoveProfileDialog } from "./RemoveProfileDialog";
import { settingOf } from "./settingsSlice";
import styles from "./ReviewerProfiles.module.css";

/** The badge after a profile's name: none for a built-in (ADR 0042). */
const badges: Readonly<Record<ProfileSource, { readonly label: string; readonly className: string } | null>> = {
  builtin: null,
  user: { label: "custom", className: styles.custom ?? "" },
  override: { label: "edited", className: styles.edited ?? "" },
};

type Editing = { readonly kind: "new" } | { readonly kind: "edit"; readonly profile: ListedProfile };

/** The choice in the Model menu that switches to typing a model id. */
const typeModel = "\u0000type";

/** The config.toml keys behind a profile's Runs and Model. */
export const profileKeys = (name: string): { readonly when: string; readonly model: string } => ({
  when: `review.profiles.${name}.when`,
  model: `review.profiles.${name}.model`,
});

/** Every review.profiles.* key that config.toml sets. */
export const setProfileKeys = (config: ConfigListing | null): readonly string[] =>
  config?.settings.filter((setting) => setting.key.startsWith("review.profiles.") && setting.set).map((setting) => setting.key) ?? [];

const isSet = (config: ConfigListing | null, key: string): boolean => settingOf(config, key)?.set === true;

interface ModelFieldProps {
  readonly profile: string;
  readonly value: string;
  readonly disabled: boolean;
  readonly onChange: (model: string) => void;
}

const ModelField = ({ profile, value, disabled, onChange }: ModelFieldProps): JSX.Element => {
  const [typing, setTyping] = useState(false);
  const [draft, setDraft] = useState("");
  if (typing) {
    const done = (): void => {
      setTyping(false);
      if (draft.trim() !== "") {
        onChange(draft.trim());
      }
    };
    return (
      <TextField
        size="small"
        autoFocus
        placeholder="claude-opus-5-5"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={done}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            done();
          } else if (e.key === "Escape") {
            setTyping(false);
          }
        }}
        slotProps={{ htmlInput: { "aria-label": `Model id for ${profile}`, className: styles.modelId } }}
      />
    );
  }
  const options: readonly string[] = models.includes(value as (typeof models)[number]) ? models : [...models, value];
  return (
    <TextField
      select
      size="small"
      value={value}
      disabled={disabled}
      onChange={(e) => {
        if (e.target.value === typeModel) {
          setDraft(value);
          setTyping(true);
          return;
        }
        onChange(e.target.value);
      }}
      slotProps={{ select: { displayEmpty: true }, htmlInput: { "aria-label": `Model for ${profile}` } }}
    >
      {options.map((m) => (
        <MenuItem key={m} value={m}>
          {m === "" ? "Default" : m}
        </MenuItem>
      ))}
      <MenuItem value={typeModel}>Model id…</MenuItem>
    </TextField>
  );
};

export interface ReviewerProfilesProps {
  readonly profiles: readonly ListedProfile[] | null;
  readonly error: string | null;
  /** config.toml's review.profiles.* settings, to know which rows are set. */
  readonly config: ConfigListing | null;
  /** Called with the row's new Runs or Model. */
  readonly onRowChange: (profile: ListedProfile, change: { readonly runs?: Runs; readonly model?: string }) => void;
  /** Called by a row's Reset: unset both keys. */
  readonly onRowReset: (profile: ListedProfile) => void;
  /** Called by Reset to defaults: unset every set review.profiles.* key. */
  readonly onResetAll: () => void;
}

/**
 * The Reviewer profiles table: every profile `ws review profiles` lists,
 * with when it runs and on which model. Changes are passed to every review
 * as --profile and --auto (ADR 0038). Profiles are added, edited, and
 * removed from here too (ADR 0042). Editing replaces the table with the
 * profile's pane view.
 */
export const ReviewerProfiles = ({
  profiles,
  error,
  config,
  onRowChange,
  onRowReset,
  onResetAll,
}: ReviewerProfilesProps): JSX.Element => {
  const [editing, setEditing] = useState<Editing | null>(null);
  const [removing, setRemoving] = useState<ListedProfile | null>(null);
  const resetReasonId = useId();
  if (profiles === null) {
    return error === null ? <Spinner label="Loading profiles" delay={0} /> : <Alert severity="error">{error}</Alert>;
  }
  if (editing !== null) {
    return <ProfileEditor profile={editing.kind === "edit" ? editing.profile : null} onClose={() => setEditing(null)} />;
  }
  const columns: readonly DataTableColumn<ListedProfile>[] = [
    {
      key: "profile",
      header: "Profile",
      render: (profile) => {
        const badge = badges[profile.source];
        return (
          <>
            <span className={styles.name}>
              {profile.name}
              {badge !== null && <Chip size="small" label={badge.label} className={`${styles.badge} ${badge.className}`} />}
            </span>
            <span className={styles.description}>{profile.description}</span>
          </>
        );
      },
    },
    {
      key: "runs",
      header: "Runs",
      render: (profile) => (
        <TextField
          select
          size="small"
          value={profile.when}
          onChange={(e) => onRowChange(profile, { runs: e.target.value as Runs })}
          slotProps={{ htmlInput: { "aria-label": `Runs for ${profile.name}` } }}
        >
          {(["always", "auto", "off"] as const).map((runs) => (
            <MenuItem key={runs} value={runs} disabled={runs === "auto" && profile.patterns.length === 0}>
              {runsLabels[runs]}
            </MenuItem>
          ))}
        </TextField>
      ),
    },
    {
      key: "model",
      header: "Model",
      render: (profile) => (
        <ModelField
          profile={profile.name}
          value={profile.model}
          disabled={profile.when === "off"}
          onChange={(model) => onRowChange(profile, { model })}
        />
      ),
    },
    {
      key: "files",
      header: "Files",
      render: (profile) => <span className={styles.files}>{profile.patterns.join(", ")}</span>,
    },
    {
      key: "actions",
      header: "Actions",
      render: (profile) => {
        const keys = profileKeys(profile.name);
        const resettable = isSet(config, keys.when) || isSet(config, keys.model);
        return (
          <span className={styles.actions}>
            <Button size="small" aria-label={`Edit ${profile.name}`} onClick={() => setEditing({ kind: "edit", profile })}>
              Edit
            </Button>
            {resettable && (
              <Button size="small" aria-label={`Reset ${profile.name}`} onClick={() => onRowReset(profile)}>
                Reset
              </Button>
            )}
            {profile.source === "user" && (
              <Button size="small" color="error" aria-label={`Delete ${profile.name}`} onClick={() => setRemoving(profile)}>
                Delete
              </Button>
            )}
            {profile.source === "override" && (
              <Button size="small" aria-label={`Reset ${profile.name} to built-in`} onClick={() => setRemoving(profile)}>
                Reset to built-in
              </Button>
            )}
          </span>
        );
      },
    },
  ];
  const nothingToReset = setProfileKeys(config).length === 0;
  return (
    <div className={styles.root}>
      <DataTable label="Profiles" columns={columns} rows={profiles} rowKey={(profile) => profile.name} />
      <div className={styles.buttons}>
        <Button size="small" variant="outlined" onClick={() => setEditing({ kind: "new" })}>
          Add profile…
        </Button>
        <Button size="small" disabled={nothingToReset} aria-describedby={nothingToReset ? resetReasonId : undefined} onClick={onResetAll}>
          Reset to defaults
        </Button>
        {nothingToReset && <DisabledReason id={resetReasonId}>Every profile is already at its default.</DisabledReason>}
      </div>
      {removing !== null && <RemoveProfileDialog profile={removing} onClose={() => setRemoving(null)} />}
    </div>
  );
};
