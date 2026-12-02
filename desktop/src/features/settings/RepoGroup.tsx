import { Alert, Button, TextField } from "@mui/material";
import { IconButton } from "../../ui/IconButton";
import { ArrowDownIcon, ArrowUpIcon } from "../../ui/icons";
import { useEffect, useRef, useState, type JSX } from "react";
import type { AppError, ConfiguredHost, ConfigListing, ConfigSetting, ConfigValue, Resolution, ResolveSource } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { PaneHeader } from "../../ui/PaneHeader";
import { ChipButton } from "../../ui/ChipButton";
import { Spinner } from "../../ui/Spinner";
import { noticeShown } from "../ui/uiSlice";
import { ConfigSource } from "./ConfigSource";
import { ownerRemovedNotice } from "./undo";
import { Row, unwrapSave, useRowSaves } from "./Row";
import { fetchConfig, groupChosen, resolveSpec, searchCleared, searchSpecs, setConfig, settingOf } from "./settingsSlice";
import settingsStyles from "./SettingsPane.module.css";
import styles from "./RepoGroup.module.css";

const matchedBy: Readonly<Record<ResolveSource, string>> = {
  spec: "The spec names its host.",
  cache: "Found by name in the cache.",
  default: "Not cached: taken to be on the only host.",
  probe: "Found upstream on a configured host.",
};

const isStringList = (value: unknown): value is readonly string[] => Array.isArray(value) && value.every((item) => typeof item === "string");

const isConfiguredHost = (item: unknown): item is ConfiguredHost =>
  typeof item === "object" && item !== null && "name" in item && typeof item.name === "string";

const isHostList = (value: unknown): value is readonly ConfiguredHost[] => Array.isArray(value) && value.every(isConfiguredHost);

const hostsOf = (setting: ConfigSetting | undefined): readonly ConfiguredHost[] => {
  const value: unknown = setting?.value;
  return isHostList(value) ? value : [];
};

const candidatesOf = (error: AppError): readonly string[] => {
  const found: unknown = error.details?.candidates;
  return isStringList(found) ? found : [];
};

/** The list with the item at index swapped with its neighbour. */
const swapped = (list: readonly string[], index: number, by: -1 | 1): readonly string[] => {
  const target = index + by;
  const item = list[index];
  const neighbour = list[target];
  if (item === undefined || neighbour === undefined) {
    return list;
  }
  return list.map((owner, i) => (i === index ? neighbour : i === target ? item : owner));
};

interface HostsRowProps {
  readonly setting: ConfigSetting | undefined;
  readonly path: string;
}

const HostsRow = ({ setting, path }: HostsRowProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const hosts = hostsOf(setting);
  return (
    <Row
      label="Hosts"
      wide
      help={
        <>
          Short specs are tried on these hosts in order. <ConfigSource setting={setting} path={path} />
        </>
      }
      errors={[]}
    >
      <ul className={styles.owners} aria-label="Hosts">
        {hosts.map((host, index) => (
          <li key={host.name} className={styles.owner}>
            <span className={settingsStyles.mono}>{host.name}</span>
            {index === 0 && <span className={settingsStyles.help}>primary</span>}
          </li>
        ))}
      </ul>
      <Button size="small" onClick={() => dispatch(groupChosen("forges"))}>
        Edit in Forges
      </Button>
    </Row>
  );
};

interface OwnersRowProps {
  readonly setting: ConfigSetting | undefined;
  readonly path: string;
  readonly error: string | undefined;
}

const OwnersRow = ({ setting, path, error }: OwnersRowProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const value: ConfigValue | undefined = setting?.value;
  const owners = isStringList(value) ? value : [];
  const [newOwner, setNewOwner] = useState("");
  const saves = useRowSaves();
  const addField = useRef<HTMLInputElement>(null);
  const save = (next: readonly string[]): Promise<boolean> =>
    saves.run("owners", () => dispatch(setConfig({ key: "defaults.owners", values: [...next] })).then(unwrapSave));
  const add = (): void => {
    const owner = newOwner.trim().toLowerCase();
    if (owner === "" || owners.includes(owner)) {
      return;
    }
    void save([...owners, owner]);
    setNewOwner("");
  };
  // A removed owner is one undo away: the toast puts it back at the end of the list.
  const remove = (owner: string): void => {
    void save(owners.filter((o) => o !== owner)).then((saved) => {
      if (saved) {
        dispatch(noticeShown(ownerRemovedNotice(owner)));
      }
    });
  };
  return (
    <Row
      label="Default owners"
      wide
      help={
        <>
          Tried in order for a bare repo name that isn't cached. <ConfigSource setting={setting} path={path} />
        </>
      }
      errors={[error]}
      status={saves.status("owners")}
    >
      <ul className={styles.owners} aria-label="Default owners">
        {owners.map((owner, index) => (
          <li key={owner} className={styles.owner}>
            <ChipButton onClick={() => addField.current?.focus()} onRemove={() => remove(owner)} removeLabel={`Remove ${owner}`}>
              <span className={settingsStyles.mono}>{owner}</span>
            </ChipButton>
            {index > 0 && (
              <IconButton label={`Move ${owner} up`} icon={<ArrowUpIcon />} onClick={() => void save(swapped(owners, index, -1))} />
            )}
            {index < owners.length - 1 && (
              <IconButton label={`Move ${owner} down`} icon={<ArrowDownIcon />} onClick={() => void save(swapped(owners, index, 1))} />
            )}
          </li>
        ))}
      </ul>
      <div className={styles.add}>
        <TextField
          size="small"
          inputRef={addField}
          value={newOwner}
          placeholder="owner"
          onChange={(e) => setNewOwner(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              add();
            }
          }}
          slotProps={{ htmlInput: { "aria-label": "Add owner" } }}
        />
        <Button size="small" onClick={add}>
          Add
        </Button>
      </div>
    </Row>
  );
};

const ResolutionView = ({ resolution }: { readonly resolution: Resolution }): JSX.Element => (
  <dl className={styles.facts} role="status" aria-label="Resolution">
    <dt>Repo</dt>
    <dd className={settingsStyles.mono}>{resolution.id}</dd>
    <dt>Ref</dt>
    <dd>{resolution.ref ?? "default branch"}</dd>
    <dt>Upstream</dt>
    <dd className={settingsStyles.mono}>{resolution.upstream}</dd>
    <dt>Cached</dt>
    <dd>{resolution.cached ? "Yes" : "No"}</dd>
    <dt>Matched by</dt>
    <dd>{matchedBy[resolution.source]}</dd>
  </dl>
);

const SpecRow = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const resolve = useAppSelector((s) => s.settings.resolve);
  const matches = useAppSelector((s) => s.settings.searchMatches);
  const [text, setText] = useState("");
  const query = text.trim();
  useEffect(() => {
    if (query.length < 2) {
      dispatch(searchCleared());
      return;
    }
    const timer = setTimeout(() => void dispatch(searchSpecs(query)), 250);
    return () => clearTimeout(timer);
  }, [dispatch, query]);
  const resolveText = (spec: string): void => {
    setText(spec);
    void dispatch(resolveSpec(spec));
  };
  const submit = (): void => {
    if (query !== "") {
      resolveText(query);
    }
  };
  const current = resolve.spec === query ? resolve : null;
  const error = current?.error ?? null;
  return (
    <Row
      label="Try a spec"
      wide
      help="Shows what a spec resolves to with the settings above, without cloning. Uses ws cache resolve and ws cache search."
      errors={[]}
      controlId="repo-spec"
    >
      <div className={settingsStyles.inline}>
        <TextField
          id="repo-spec"
          size="small"
          className={settingsStyles.mono}
          value={text}
          placeholder="owner/name, name@branch or a URL"
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              submit();
            }
          }}
        />
        <Button size="small" disabled={query === ""} onClick={submit}>
          Resolve
        </Button>
      </div>
      {query.length >= 2 && matches.length > 0 && (
        <ul className={styles.matches} aria-label="Cached matches">
          {matches.map((match) => {
            const label = match.ref === null ? match.id : `${match.id}@${match.ref}`;
            return (
              <li key={label}>
                <Button size="small" onClick={() => resolveText(label)}>
                  {label}
                </Button>
              </li>
            );
          })}
        </ul>
      )}
      {current?.resolution && <ResolutionView resolution={current.resolution} />}
      {error?.code === "repo_ambiguous" && (
        <>
          <span>Matches more than one cached repo:</span>
          <ul className={styles.candidates}>
            {candidatesOf(error).map((candidate) => (
              <li key={candidate}>
                <Button size="small" onClick={() => resolveText(candidate)}>
                  {candidate}
                </Button>
              </li>
            ))}
          </ul>
        </>
      )}
      {error !== null && error.code !== "repo_ambiguous" && <Alert severity="warning">{error.message}</Alert>}
    </Row>
  );
};

/** The Repos group: the default owners and the hosts in config.toml (edited in Forges), and a box that resolves a spec. */
export const RepoGroup = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const config: ConfigListing | null = useAppSelector((s) => s.settings.config);
  const configError = useAppSelector((s) => s.settings.configError);
  const configErrors = useAppSelector((s) => s.settings.configErrors);
  useEffect(() => {
    if (config === null) {
      void dispatch(fetchConfig());
    }
  }, [dispatch, config]);
  return (
    <section className={settingsStyles.group} aria-label="Repos">
      <PaneHeader title="Repos" actions={[]} />
      {configError !== null && <Alert severity="error">{configError.message}</Alert>}
      {configError === null && config === null && <Spinner label="Loading repos settings" delay={0} />}
      {configError === null && config !== null && (
        <>
          <HostsRow setting={settingOf(config, "hosts")} path={config.path} />
          <OwnersRow setting={settingOf(config, "defaults.owners")} path={config.path} error={configErrors["defaults.owners"]} />
          <SpecRow />
        </>
      )}
    </section>
  );
};
