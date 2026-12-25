import { combineReducers, configureStore } from "@reduxjs/toolkit";
import { useDispatch, useSelector, useStore } from "react-redux";
import type { Api } from "./api";
import { agentsReducer } from "./features/agents/agentsSlice";
import { artifactsReducer } from "./features/artifacts/artifactsSlice";
import { askReducer } from "./features/reviews/askSlice";
import { bulkReducer } from "./features/agents/bulkSlice";
import { actionsReducer } from "./features/reviews/actionsSlice";
import { environmentsReducer } from "./features/environments/environmentsSlice";
import { conversationsReducer } from "./features/conversation/conversationSlice";
import { loopDataReducer } from "./features/loops/loopDataSlice";
import { mailReducer } from "./features/mail/mailSlice";
import { inboxReducer } from "./features/inbox/inboxSlice";
import { loopsReducer } from "./features/loops/loopsSlice";
import { reposReducer } from "./features/repos/reposSlice";
import { reportsReducer } from "./features/reviews/reportsSlice";
import { reviewsListener } from "./features/reviews/reviewsListener";
import { reviewsReducer } from "./features/reviews/reviewsSlice";
import { selectionReducer } from "./features/agents/selectionSlice";
import { settingsReducer } from "./features/settings/settingsSlice";
import { statsReducer } from "./features/stats/statsSlice";
import type { TerminalHost } from "./features/terminals/host";
import { shellLinkListener } from "./features/terminals/shellLinks";
import { terminalsReducer } from "./features/terminals/terminalsSlice";
import { uiReducer } from "./features/ui/uiSlice";
import { wikiNavigationGuard } from "./features/wiki/wikiNavigationGuard";
import { wikiReducer } from "./features/wiki/wikiSlice";

export interface ThunkExtra {
  readonly api: Api;
  readonly terminals: TerminalHost;
}

export const rootReducer = combineReducers({
  actions: actionsReducer,
  agents: agentsReducer,
  artifacts: artifactsReducer,
  ask: askReducer,
  bulk: bulkReducer,
  conversations: conversationsReducer,
  environments: environmentsReducer,
  inbox: inboxReducer,
  loopData: loopDataReducer,
  loops: loopsReducer,
  mail: mailReducer,
  repos: reposReducer,
  reports: reportsReducer,
  reviews: reviewsReducer,
  selection: selectionReducer,
  settings: settingsReducer,
  stats: statsReducer,
  terminals: terminalsReducer,
  ui: uiReducer,
  wiki: wikiReducer,
});

export type RootState = ReturnType<typeof rootReducer>;

export const createStore = (extra: ThunkExtra, preloadedState?: Partial<RootState>) =>
  configureStore({
    reducer: rootReducer,
    preloadedState,
    middleware: (getDefault) => getDefault({ thunk: { extraArgument: extra } }).prepend(wikiNavigationGuard, reviewsListener.middleware, shellLinkListener.middleware),
  });

export type AppStore = ReturnType<typeof createStore>;
export type AppDispatch = AppStore["dispatch"];

export const useAppDispatch = useDispatch.withTypes<AppDispatch>();
export const useAppSelector = useSelector.withTypes<RootState>();
export const useAppStore = useStore.withTypes<AppStore>();
