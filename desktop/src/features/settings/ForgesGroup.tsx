import { Alert, Button, IconButton, MenuItem, TextField } from "@mui/material";
import { useEffect, useState, type JSX, type ReactNode } from "react";
import type { ConfiguredHost, ForgeChoice, ForgeKind, HostView } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { PaneHeader } from "../../ui/PaneHeader";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { Disclosure } from "../../ui/Disclosure";
import { InlineEditor } from "../../ui/InlineEditor";
import { InlinePanel } from "../../ui/InlinePanel";
import { Spinner } from "../../ui/Spinner";
import { fetchReviews, setHosts, setToken } from "../reviews/reviewsSlice";
import { noticeShown } from "../ui/uiSlice";
import { unwrapSave, useRowSaves } from "./Row";
import styles from "./ForgesGroup.module.css";
import { fetchConfig } from "./settingsSlice";
import { hostRemovedNotice } from "./undo";

const choices: readonly { readonly value: ForgeChoice; readonly label: string }[] = [
  { value: "auto", label: "Auto" },
  { value: "github", label: "GitHub" },
  { value: "forgejo", label: "Forgejo" },
];

const hostNamePattern = /^[a-z0-9.-]+(:[0-9]{1,5})?$/;

/** The configured hosts as config.toml holds them, in order. */
export const configuredHosts = (hosts: readonly HostView[]): readonly ConfiguredHost[] =>
  hosts.filter((host) => host.configured).map((host) => ({ name: host.host, kind: host.choice }));

/** "" when name can be added, else the helper text. */
export const hostProblem = (name: string, configured: readonly ConfiguredHost[]): string => {
  if (!hostNamePattern.test(name)) {
    return "Not a host name";
  }
  return configured.some((host) => host.name === name) ? "Already in the list" : "";
};

/** The list with the item at index moved by one place. */
export const moved = <T,>(list: readonly T[], index: number, by: -1 | 1): readonly T[] => {
  const target = index + by;
  const item = list[index];
  if (item === undefined || target < 0 || target >= list.length) {
    return list;
  }
  const rest = list.filter((_, i) => i !== index);
  return [...rest.slice(0, target), item, ...rest.slice(target)];
};

const detectedName = (forge: ForgeKind | null): string => {
  if (forge === "forgejo") {
    return "Forgejo";
  }
  return forge === "github" ? "GitHub" : "none";
};

const choiceLabel = (choice: { readonly value: ForgeChoice; readonly label: string }, host: HostView): string => {
  if (choice.value === "auto" && host.choice === "auto") {
    return `Auto (detected: ${detectedName(host.forge)})`;
  }
  return choice.label;
};

const accountOf = (host: HostView): ReactNode => {
  if (host.error !== null) {
    return <span className={styles.error}>{host.error.message}</span>;
  }
  return host.login === null ? null : `signed in as ${host.login}`;
};

const tokenStatus = (host: HostView): string => {
  if (host.token === "env") {
    return `from $${host.tokenEnv ?? ""}`;
  }
  return host.token === "file" ? "saved" : "none";
};

/** What access each forge's credentials need, so users don't have to read the repo. */
export const TokenHelp = (): JSX.Element => (
  <details className={styles.help}>
    <summary>What access do the credentials need?</summary>
    <h2 className={styles.helpTitle}>GitHub (including GitHub Enterprise)</h2>
    <p>
      No token is entered here. Sign in to GitHub with the gh command-line tool, and the app uses that login.
    </p>
    <Disclosure id="forges-github-sign-in" title="Details">
      <p>
        Run <code>gh auth login</code> in a terminal. For a GitHub Enterprise host, add <code>--hostname</code> with the host name.
      </p>
    </Disclosure>
    <ul>
      <li>
        Classic token: <code>repo</code> for private repos, or <code>public_repo</code> for public ones. <code>read:org</code> is only
        needed for team review requests.
      </li>
      <li>
        Fine-grained token, on the repos you watch: Metadata (read), Contents (read), Pull requests (read), Commit statuses (read) and
        Checks (read). Posting a review comment from the app needs Pull requests (write).
      </li>
      <li>Without the status and checks permissions, the Merge status shows no CI result.</li>
    </ul>
    <h2 className={styles.helpTitle}>Forgejo and Gitea</h2>
    <p>
      Create a token in the host&apos;s Settings › Applications. The app only reads: it never writes to a Forgejo host. Public repos work with no
      token, but then there is no &quot;me&quot; and rate limits are tighter.
    </p>
    <ul>
      <li>
        <code>read:repository</code>: lists pull requests, their reviews and CI status.
      </li>
      <li>
        <code>read:user</code>: finds your login, for the &quot;me&quot; filters.
      </li>
      <li>
        Approvals required and &quot;needs update&quot; come from branch protection, which some hosts only show to repo admins. Without that
        access the app assumes one approval is needed and never shows &quot;needs update&quot;.
      </li>
    </ul>
    <p>
      The token is read from <code>{"WS_FORGEJO_TOKEN_<HOST>"}</code> (host in capitals, dots and dashes as underscores), or the one saved here,
      stored in a file only you can read. It is never shown again.
    </p>
  </details>
);

interface HostListsProps {
  readonly hosts: readonly HostView[];
  /** Saves the whole host list; resolves true when it saved. */
  readonly onSave: (next: readonly ConfiguredHost[]) => Promise<boolean>;
}

/** The configured hosts, the cached hosts that aren't configured, and the form that adds one. */
const HostLists = ({ hosts, onSave }: HostListsProps): JSX.Element => {
  const dispatch = useAppDispatch();
  // The one host whose token is being typed (an inline editor in its row), and the one whose token is being removed.
  const [editingToken, setEditingToken] = useState<string | null>(null);
  const [removingToken, setRemovingToken] = useState<string | null>(null);
  const configured = configuredHosts(hosts);
  const configuredViews = hosts.filter((host) => host.configured);
  const others = hosts.filter((host) => !host.configured);

  const removeHost = (host: HostView, index: number): void => {
    void onSave(configured.filter((_, i) => i !== index)).then((saved) => {
      if (saved) {
        dispatch(noticeShown(hostRemovedNotice(host.host, host.choice)));
      }
    });
  };

  const configuredColumns: readonly DataTableColumn<HostView>[] = [
    {
      key: "host",
      header: "Host",
      render: (host) => (
        <span className={styles.host}>
          {host.host}
          {host.primary && <span className={styles.primary}>primary</span>}
        </span>
      ),
    },
    {
      key: "forge",
      header: "Forge",
      render: (host) => (
        <TextField
          select
          size="small"
          value={host.choice}
          onChange={(e) =>
            void onSave(configured.map((item) => (item.name === host.host ? { ...item, kind: e.target.value as ForgeChoice } : item)))
          }
          slotProps={{ htmlInput: { "aria-label": `Forge for ${host.host}` } }}
        >
          {choices.map((choice) => (
            <MenuItem key={choice.value} value={choice.value}>
              {choiceLabel(choice, host)}
            </MenuItem>
          ))}
        </TextField>
      ),
    },
    {
      key: "token",
      header: "Token",
      render: (host) => {
        if (host.forge !== "forgejo") {
          return null;
        }
        if (editingToken === host.host) {
          return (
            <InlineEditor
              label={`Token for ${host.host}`}
              value=""
              inputType="password"
              autoFocus
              onCancel={() => setEditingToken(null)}
              onSave={async (token) => {
                unwrapSave(await dispatch(setToken({ host: host.host, token })));
                setEditingToken(null);
              }}
            />
          );
        }
        return (
          <div className={styles.token}>
            <span className={styles.muted}>{tokenStatus(host)}</span>
            <Button size="small" onClick={() => setEditingToken(host.host)}>
              Set token
            </Button>
            {host.token === "file" && (
              <Button size="small" onClick={() => setRemovingToken(host.host)}>
                Remove token
              </Button>
            )}
          </div>
        );
      },
    },
    { key: "account", header: "Account", render: (host) => <span className={styles.muted}>{accountOf(host)}</span> },
    {
      key: "actions",
      header: "Actions",
      render: (host) => {
        const index = configuredViews.indexOf(host);
        return (
          <div className={styles.order}>
            {index > 0 && (
              <IconButton size="small" aria-label={`Move ${host.host} up`} onClick={() => void onSave(moved(configured, index, -1))}>
                ↑
              </IconButton>
            )}
            {index < configuredViews.length - 1 && (
              <IconButton size="small" aria-label={`Move ${host.host} down`} onClick={() => void onSave(moved(configured, index, 1))}>
                ↓
              </IconButton>
            )}
            <IconButton size="small" aria-label={`Remove ${host.host}`} onClick={() => removeHost(host, index)}>
              ×
            </IconButton>
          </div>
        );
      },
    },
  ];

  const otherColumns: readonly DataTableColumn<HostView>[] = [
    { key: "host", header: "Host", render: (host) => <span className={styles.host}>{host.host}</span> },
    { key: "forge", header: "Forge", render: (host) => <span className={styles.muted}>{`Auto (detected: ${detectedName(host.forge)})`}</span> },
    { key: "account", header: "Account", render: (host) => <span className={styles.muted}>{accountOf(host)}</span> },
    {
      key: "add",
      header: "Add",
      render: (host) => (
        <Button size="small" onClick={() => void onSave([...configured, { name: host.host, kind: "auto" }])}>
          {`Add ${host.host}`}
        </Button>
      ),
    },
  ];

  return (
    <>
      <div className={styles.scroll}>
        <DataTable label="Hosts" columns={configuredColumns} rows={configuredViews} rowKey={(host) => host.host} />
      </div>
      {others.length > 0 && (
        <div className={styles.scroll}>
          <DataTable label="Other hosts" columns={otherColumns} rows={others} rowKey={(host) => host.host} />
        </div>
      )}
      <p className={styles.caption}>
        Short specs such as owner/name are tried on these hosts in order; the first is the primary. Saved in config.toml as [[hosts]]. GitHub
        hosts use gh&apos;s login. Forgejo tokens come from {"WS_FORGEJO_TOKEN_<HOST>"} or from the token saved here, which stays on this
        machine and is never shown again.
      </p>
      <AddHost configured={configured} onAdd={(host) => void onSave([...configured, host])} />
      <TokenHelp />
      <ConfirmDialog
        open={removingToken !== null}
        title={`Remove the token for ${removingToken ?? ""}?`}
        confirmLabel="Remove token"
        tone="danger"
        onConfirm={async () => {
          const host = removingToken ?? "";
          unwrapSave(await dispatch(setToken({ host, token: "" })));
        }}
        onClose={() => setRemovingToken(null)}
      >
        <p>The token saved here is deleted. The host then reads WS_FORGEJO_TOKEN_&lt;HOST&gt; if that is set, or runs with no token.</p>
      </ConfirmDialog>
    </>
  );
};

interface AddHostProps {
  readonly configured: readonly ConfiguredHost[];
  readonly onAdd: (host: ConfiguredHost) => void;
}

/** Adds a host to config.toml: a short form that opens under its button. */
const AddHost = ({ configured, onAdd }: AddHostProps): JSX.Element => {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<ForgeChoice>("auto");
  const candidate = name.trim().toLowerCase();
  const problem = candidate === "" ? "" : hostProblem(candidate, configured);
  const close = (): void => {
    setOpen(false);
    setName("");
    setKind("auto");
  };
  const add = (): void => {
    if (candidate === "" || problem !== "") {
      return;
    }
    onAdd({ name: candidate, kind });
    close();
  };
  return (
    <>
      <Button size="small" variant="outlined" onClick={() => setOpen(true)}>
        Add host…
      </Button>
      <InlinePanel open={open} title="Add a host" submitLabel="Add host" onSubmit={add} onCancel={close}>
        <div className={styles.add}>
          <TextField
            size="small"
            value={name}
            placeholder="host or host:port"
            error={problem !== ""}
            helperText={problem === "" ? undefined : problem}
            onChange={(e) => setName(e.target.value)}
            autoFocus
            slotProps={{ htmlInput: { "aria-label": "New host" } }}
          />
          <TextField
            select
            size="small"
            value={kind}
            onChange={(e) => setKind(e.target.value as ForgeChoice)}
            slotProps={{ htmlInput: { "aria-label": "Forge for new host" } }}
          >
            {choices.map((choice) => (
              <MenuItem key={choice.value} value={choice.value}>
                {choice.label}
              </MenuItem>
            ))}
          </TextField>
        </div>
      </InlinePanel>
    </>
  );
};

/** Settings › Forges: the ordered hosts in config.toml, their forges, and the token a Forgejo host reads. */
export const ForgesGroup = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const view = useAppSelector((s) => s.reviews.view);
  const fetchError = useAppSelector((s) => s.reviews.error);
  const [saveError, setSaveError] = useState<string | null>(null);
  const saves = useRowSaves();
  const needsLoad = view === null;
  useEffect(() => {
    if (needsLoad) {
      void dispatch(fetchReviews());
    }
  }, [dispatch, needsLoad]);
  // Every host save shares one SaveStatus ("Couldn't save." with Retry). The failure's message is shown once, here, as the alert.
  const saveHosts = async (next: readonly ConfiguredHost[]): Promise<boolean> => {
    const saved = await saves.run("hosts", async () => {
      setSaveError(null);
      const result = await dispatch(setHosts(next));
      if (!setHosts.fulfilled.match(result)) {
        const message = result.payload?.message ?? result.error.message ?? "saving the hosts failed";
        setSaveError(message);
        throw new Error(message);
      }
    });
    if (saved) {
      void dispatch(fetchConfig());
    }
    return saved;
  };
  return (
    <section className={styles.group} aria-label="Forges">
      <PaneHeader title="Forges" actions={[]} />
      {view === null ? (
        fetchError === null ? (
          <Spinner label="Loading forges" delay={0} />
        ) : (
          <Alert severity="error">{fetchError.message}</Alert>
        )
      ) : (
        <>
          {saveError !== null && <Alert severity="error">{saveError}</Alert>}
          {saves.status("hosts")}
          <HostLists hosts={view.hosts} onSave={saveHosts} />
        </>
      )}
    </section>
  );
};
