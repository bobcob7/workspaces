import type { ForgeChoice, HostView } from "../../api";
import type { Notice } from "../ui/uiSlice";
import type { UndoHandler } from "../../undo";
import { setHosts } from "../reviews/reviewsSlice";
import { setConfig, settingOf } from "./settingsSlice";

/** The default owners saved in config.toml, or none. */
const ownersOf = (state: { readonly settings: { readonly config: Parameters<typeof settingOf>[0] } }): string[] => {
  const value = settingOf(state.settings.config, "defaults.owners")?.value;
  return Array.isArray(value) ? value.filter((owner): owner is string => typeof owner === "string") : [];
};

/** The configured hosts, as config.toml holds them. */
const configuredOf = (hosts: readonly HostView[]): { readonly name: string; readonly kind: ForgeChoice }[] =>
  hosts.filter((host) => host.configured).map((host) => ({ name: host.host, kind: host.choice }));

// Undo for a removed owner or host: put it back at the end of its list, unless it is already there.
export const undoRestoreOwner: UndoHandler = (undo) => (dispatch, getState) => {
  const owners = ownersOf(getState());
  if (owners.includes(undo.target)) {
    return Promise.resolve();
  }
  return dispatch(setConfig({ key: "defaults.owners", values: [...owners, undo.target] }));
};

export const undoRestoreHost: UndoHandler = (undo) => (dispatch, getState) => {
  const hosts = configuredOf(getState().reviews.view?.hosts ?? []);
  if (hosts.some((host) => host.name === undo.target)) {
    return Promise.resolve();
  }
  const kind: ForgeChoice = undo.value === "github" || undo.value === "forgejo" ? undo.value : "auto";
  return dispatch(setHosts([...hosts, { name: undo.target, kind }]));
};

/** The toast after an owner is removed, with Undo. */
export const ownerRemovedNotice = (owner: string): Notice => ({
  severity: "info",
  message: `Removed ${owner} from the default owners.`,
  undo: { kind: "restoreOwner", target: owner },
});

/** The toast after a host is removed, with Undo. Its forge choice comes back with it. */
export const hostRemovedNotice = (host: string, kind: ForgeChoice): Notice => ({
  severity: "info",
  message: `Removed ${host} from the hosts.`,
  undo: { kind: "restoreHost", target: host, value: kind },
});
