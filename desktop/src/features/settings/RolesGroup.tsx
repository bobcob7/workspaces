import { Alert, Button, CircularProgress } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { ListedRole, RoleSource } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { PaneHeader } from "../../ui/PaneHeader";
import { Tag } from "../../ui/Tag";
import { RoleEditor } from "./RoleEditor";
import { fetchRoles, removeRole } from "./settingsSlice";
import styles from "./RolesGroup.module.css";

/** The badge after a role's name: none for a built-in (ADR 0050). */
const badges: Readonly<Record<RoleSource, { readonly label: string; readonly tone: "accent" | "info" } | null>> = {
  builtin: null,
  user: { label: "custom", tone: "accent" },
  override: { label: "edited", tone: "info" },
};

/** The role being edited, or null for a new one. */
interface Editing {
  readonly role: ListedRole | null;
}

interface RemoveRoleDialogProps {
  readonly role: ListedRole;
  readonly onClose: () => void;
}

/**
 * Confirms `ws machine roles rm`: Remove for a custom role, which is gone
 * for good (danger), or Reset to built-in for an edited one, whose built-in
 * comes back (not red: nothing is lost that the built-in can't bring back).
 */
const RemoveRoleDialog = ({ role, onClose }: RemoveRoleDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const reset = role.source === "override";
  const confirm = async (): Promise<void> => {
    const result = await dispatch(removeRole(role.name));
    if (!removeRole.fulfilled.match(result)) {
      throw new Error(result.payload?.message ?? result.error.message ?? "removing the role failed");
    }
  };
  return (
    <ConfirmDialog
      open
      title={reset ? `Reset ${role.name} to built-in?` : `Remove ${role.name}?`}
      confirmLabel={reset ? "Reset to built-in" : "Remove"}
      tone={reset ? "default" : "danger"}
      onConfirm={confirm}
      onClose={onClose}
    >
      {reset ? (
        <p>
          Deletes your edited copy. The built-in <b>{role.name}</b> comes back, with ws&apos;s description, model, and prompt.
        </p>
      ) : (
        <p>
          Deletes the <b>{role.name}</b> role. It isn&apos;t built in, so nothing comes back.
        </p>
      )}
      <p className={styles.muted}>Agents already started from this role keep the prompt they started with.</p>
    </ConfirmDialog>
  );
};

const columns = (
  onEdit: (role: ListedRole) => void,
  onRemove: (role: ListedRole) => void,
): readonly DataTableColumn<ListedRole>[] => [
  {
    key: "role",
    header: "Role",
    render: (role) => {
      const badge = badges[role.source];
      return (
        <>
          <span className={styles.name}>{role.name}</span>
          {badge !== null && <Tag tone={badge.tone}>{badge.label}</Tag>}
        </>
      );
    },
  },
  { key: "description", header: "Description", render: (role) => role.description },
  { key: "model", header: "Model", render: (role) => (role.model === "" ? "Default" : role.model) },
  {
    key: "verdicts",
    header: "Verdicts",
    render: (role) => (
      <div className={styles.chips}>
        {role.pass.map((verdict) => (
          <Tag key={`pass-${verdict}`} tone="success">
            {verdict}
          </Tag>
        ))}
        {role.fail.map((verdict) => (
          <Tag key={`fail-${verdict}`} tone="danger">
            {verdict}
          </Tag>
        ))}
      </div>
    ),
  },
  {
    key: "actions",
    header: "Actions",
    render: (role) => (
      <span className={styles.actions}>
        <Button size="small" aria-label={`Edit ${role.name}`} onClick={() => onEdit(role)}>
          Edit…
        </Button>
        {role.source === "override" && (
          <Button size="small" color="error" aria-label={`Reset ${role.name}`} onClick={() => onRemove(role)}>
            Reset…
          </Button>
        )}
        {role.source === "user" && (
          <Button size="small" color="error" aria-label={`Remove ${role.name}`} onClick={() => onRemove(role)}>
            Remove…
          </Button>
        )}
      </span>
    ),
  },
];

/** Agent roles, from `ws machine roles`: the table, and the editor pane and the remove or reset confirm (ADR 0050). */
export const RolesGroup = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const roles = useAppSelector((s) => s.settings.roles);
  const error = useAppSelector((s) => s.settings.rolesError);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [removing, setRemoving] = useState<ListedRole | null>(null);
  useEffect(() => {
    void dispatch(fetchRoles());
  }, [dispatch]);
  if (editing !== null) {
    return <RoleEditor role={editing.role} onClose={() => setEditing(null)} />;
  }
  return (
    <section className={styles.group} aria-label="Agent roles">
      <PaneHeader
        title="Agent roles"
        actions={[{ id: "add", label: "Add role…", onSelect: () => setEditing({ role: null }) }]}
      />
      <p className={styles.help}>What a child agent starts as when it is spawned with a role. Stored under the ws config folder in machine/roles/.</p>
      {roles === null ? (
        error === null ? (
          <CircularProgress size={20} aria-label="Loading roles" />
        ) : (
          <Alert severity="error">{error.message}</Alert>
        )
      ) : (
        <DataTable
          label="Roles"
          columns={columns((role) => setEditing({ role }), setRemoving)}
          rows={roles}
          rowKey={(role) => role.name}
        />
      )}
      {removing !== null && <RemoveRoleDialog role={removing} onClose={() => setRemoving(null)} />}
    </section>
  );
};
