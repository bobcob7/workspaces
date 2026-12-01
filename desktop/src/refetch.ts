import { createAction, type ActionReducerMapBuilder, type UnknownAction } from "@reduxjs/toolkit";

/** The most follow-up fetches one thunk runs after its first, however many requests were skipped meanwhile. */
export const MAX_FOLLOW_UP_FETCHES = 3;

/** The state every list slice that refreshes through a queue must have. */
export interface RefreshQueueState {
  /** A fetch was asked for while another was in flight: the fetch in flight, or a scheduled one, covers it. */
  refreshQueued: boolean;
}

/** The parts of a guarded fetch thunk the reducer cases need. */
interface QueuedThunk {
  readonly pending: { readonly type: string };
  readonly rejected: { readonly type: string };
}

/**
 * Runs `fetchOnce`, then again while `isQueued` says a request was skipped
 * during the fetch (a change made meanwhile may be missing from its result).
 * `markStarted` clears the queued flag before each follow-up. Skipped requests
 * collapse into one follow-up per round, and rounds stop after
 * MAX_FOLLOW_UP_FETCHES so a source that keeps changing can't loop forever.
 * A request still queued at that point is left queued and not served here:
 * the caller must start a fresh fetch for it (see createRefreshQueue).
 * A rejection, from the first fetch or a follow-up, ends the run.
 */
export const fetchWithFollowUps = async <T>(
  fetchOnce: () => Promise<T>,
  isQueued: () => boolean,
  markStarted: () => void,
): Promise<T> => {
  let result = await fetchOnce();
  for (let followUps = 0; followUps < MAX_FOLLOW_UP_FETCHES && isQueued(); followUps += 1) {
    markStarted();
    result = await fetchOnce();
  }
  return result;
};

interface RefreshContext {
  readonly getState: () => unknown;
  readonly dispatch: (action: never) => unknown;
}

/**
 * The queue protocol for a list slice, in one place. A slice with a
 * `refreshQueued` flag and a guarded fetch thunk (skipped while one is in
 * flight, dispatchConditionRejection on) does three things with it:
 *   const queue = createRefreshQueue("agents", (state) => state.agents.refreshQueued);
 *   1. in the thunk: `return queue.run(fetchOnce, { getState, dispatch }, () => void dispatch(thunk()))`;
 *   2. in extraReducers: `queue.addCases(builder, thunk)`;
 *   3. keep a `refreshQueued: false` field in the state.
 */
export const createRefreshQueue = <Root>(sliceKey: string, selectQueued: (state: Root) => boolean) => {
  const refreshStarted = createAction(`${sliceKey}/refreshStarted`);

  /**
   * Fetches with bounded follow-ups. When the cap is hit with a request still
   * queued, one more fetch is scheduled on the next tick (not run inline, so
   * the loop is never synchronous): `refreshQueued` stays set until then, and
   * that fetch's start clears it. If another fetch cleared it meanwhile, or is
   * in flight, nothing more is started.
   */
  const run = async <T>(
    fetchOnce: () => Promise<T>,
    { getState, dispatch }: RefreshContext,
    startAgain: () => void,
  ): Promise<T> => {
    const isQueued = (): boolean => selectQueued(getState() as Root);
    const result = await fetchWithFollowUps(fetchOnce, isQueued, () => void dispatch(refreshStarted() as never));
    if (isQueued()) {
      setTimeout(() => {
        if (isQueued()) {
          startAgain();
        }
      }, 0);
    }
    return result;
  };

  /**
   * Reducer matchers for the queue flag (call it after the slice's own addCase calls): a fetch starting, or being skipped
   * (`meta.condition`), or failing clears or sets it, and `refreshStarted` clears it.
   */
  const addCases = <S extends RefreshQueueState>(
    builder: ActionReducerMapBuilder<S>,
    thunk: QueuedThunk,
  ): void => {
    builder
      .addMatcher(refreshStarted.match, (state) => {
        (state as RefreshQueueState).refreshQueued = false;
      })
      .addMatcher(
        (action: UnknownAction): action is UnknownAction => action.type === thunk.pending.type,
        (state) => {
          (state as RefreshQueueState).refreshQueued = false;
        },
      )
      .addMatcher(
        (action: UnknownAction): action is UnknownAction => action.type === thunk.rejected.type,
        (state, action) => {
          const meta = (action as { meta?: { condition?: boolean } }).meta;
          (state as RefreshQueueState).refreshQueued = meta?.condition === true;
        },
      );
  };

  return { refreshStarted, run, addCases };
};
