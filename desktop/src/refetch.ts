/** The most follow-up fetches one thunk runs after its first, however many requests were skipped meanwhile. */
export const MAX_FOLLOW_UP_FETCHES = 3;

/**
 * Runs `fetchOnce`, then again while `isQueued` says a request was skipped
 * during the fetch (a change made meanwhile may be missing from its result).
 * `markStarted` clears the queued flag before each follow-up. Skipped requests
 * collapse into one follow-up per round, and rounds stop after
 * MAX_FOLLOW_UP_FETCHES so a source that keeps changing can't loop forever:
 * a request still queued then stays queued, and the next fetch starts clean.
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
