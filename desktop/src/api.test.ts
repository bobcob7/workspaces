import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";

const invoke = vi.hoisted(() => vi.fn(async () => ({})));
const channel = vi.hoisted(() => vi.fn((_onMessage: (message: unknown) => void) => ({ arg: "chan" })));

const listen = vi.hoisted(() => vi.fn(async (_event: string, _handler: () => void) => vi.fn()));
vi.mock("./transport", () => ({ transport: () => ({ invoke, channel, listen }) }));

beforeEach(() => {
  invoke.mockClear();
  channel.mockClear();
});

describe("api environment commands", () => {
  it("environmentsList invokes environments_list without arguments", async () => {
    await api.environmentsList();
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environments_list", undefined);
  });

  it("environmentAdd passes the name", async () => {
    await api.environmentAdd("win-rig");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environment_add", { name: "win-rig" });
  });

  it("environmentRotate passes the name", async () => {
    await api.environmentRotate("win-rig");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environment_rotate", { name: "win-rig" });
  });

  it("environmentRemove passes the name", async () => {
    await api.environmentRemove("win-rig");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environment_remove", { name: "win-rig" });
  });

  it("environmentsCaStatus invokes environments_ca_status without arguments", async () => {
    await api.environmentsCaStatus();
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environments_ca_status", undefined);
  });

  it("environmentsCaRotate passes finish and force", async () => {
    await api.environmentsCaRotate(true, false);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("environments_ca_rotate", { finish: true, force: false });
  });
});

describe("api commands that gained an environment argument", () => {
  it("removeEntry defaults the environment to local", async () => {
    await api.removeEntry("w1", "s1");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("remove_entry", {
      workspaceId: "w1",
      sessionId: "s1",
      keepChildren: false,
      environment: "local",
    });
  });

  it("removeEntry passes a given environment", async () => {
    await api.removeEntry("w1", null, true, "win-rig");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("remove_entry", {
      workspaceId: "w1",
      sessionId: null,
      keepChildren: true,
      environment: "win-rig",
    });
  });

  it("renameWorkspace passes the environment, local by default", async () => {
    await api.renameWorkspace("w1", "new");
    expect(invoke).toHaveBeenLastCalledWith("rename_workspace", { workspaceId: "w1", name: "new", environment: "local" });
    await api.renameWorkspace("w1", "new", "win-rig");
    expect(invoke).toHaveBeenLastCalledWith("rename_workspace", { workspaceId: "w1", name: "new", environment: "win-rig" });
  });

  it("setWorkspaceHidden passes the environment, local by default", async () => {
    await api.setWorkspaceHidden("w1", true);
    expect(invoke).toHaveBeenLastCalledWith("set_workspace_hidden", { workspaceId: "w1", hidden: true, environment: "local" });
    await api.setWorkspaceHidden("w1", false, "win-rig");
    expect(invoke).toHaveBeenLastCalledWith("set_workspace_hidden", { workspaceId: "w1", hidden: false, environment: "win-rig" });
  });

  it("stopAgent passes the environment, local by default", async () => {
    await api.stopAgent("s1");
    expect(invoke).toHaveBeenLastCalledWith("stop_agent", { sessionId: "s1", workspaceId: null, environment: "local" });
    await api.stopAgent("s1", "w1", "win-rig");
    expect(invoke).toHaveBeenLastCalledWith("stop_agent", { sessionId: "s1", workspaceId: "w1", environment: "win-rig" });
  });
});

describe("api review commands with an environment", () => {
  const decide = { findings: ["a:1"], decision: "skip" as const, suggestion: null, note: "" };

  it("reviewsSetWatch sends the environment, local by default", async () => {
    await api.reviewsSetWatch("r", true, false);
    expect(invoke).toHaveBeenLastCalledWith("reviews_set_watch", { repo: "r", watch: true, autoReview: false, environment: "local" });
    await api.reviewsSetWatch("r", true, false, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("reviews_set_watch", { repo: "r", watch: true, autoReview: false, environment: "linux-server" });
  });

  it("reviewsPlan leaves the environment out unless given", async () => {
    await api.reviewsPlan("r", 4);
    expect(invoke).toHaveBeenLastCalledWith("reviews_plan", { repo: "r", number: 4, environment: undefined });
    await api.reviewsPlan("r", 4, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("reviews_plan", { repo: "r", number: 4, environment: "linux-server" });
  });

  it("reviewsAddUrl sends the URL and environment, local by default", async () => {
    await api.reviewsAddUrl("https://github.com/o/r/pull/7");
    expect(invoke).toHaveBeenLastCalledWith("reviews_add_url", { url: "https://github.com/o/r/pull/7", environment: "local" });
    await api.reviewsAddUrl("https://github.com/o/r/pull/7", "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("reviews_add_url", { url: "https://github.com/o/r/pull/7", environment: "linux-server" });
  });

  it("reviewsProfiles sends the environment, local by default", async () => {
    await api.reviewsProfiles();
    expect(invoke).toHaveBeenLastCalledWith("reviews_profiles", { environment: "local" });
    await api.reviewsProfiles("linux-server");
    expect(invoke).toHaveBeenLastCalledWith("reviews_profiles", { environment: "linux-server" });
  });

  it("reviewReport and reviewDecide send the environment and review id", async () => {
    await api.reviewReport("r", "abc", true);
    expect(invoke).toHaveBeenLastCalledWith("review_report", { repo: "r", gitRef: "abc", refresh: true, environment: "local", reviewId: undefined });
    await api.reviewReport("r", "abc", false, "linux-server", "review-1");
    expect(invoke).toHaveBeenLastCalledWith("review_report", { repo: "r", gitRef: "abc", refresh: false, environment: "linux-server", reviewId: "review-1" });
    await api.reviewDecide("r", "abc", decide, "linux-server", "review-1");
    expect(invoke).toHaveBeenLastCalledWith("review_decide", { repo: "r", gitRef: "abc", request: decide, environment: "linux-server", reviewId: "review-1" });
  });

  it("the other review wrappers send the same two trailing arguments", async () => {
    await api.reviewCommentPlan("r", "abc", 4, "linux-server", "review-1");
    expect(invoke).toHaveBeenLastCalledWith("review_comment_plan", { repo: "r", gitRef: "abc", number: 4, environment: "linux-server", reviewId: "review-1" });
    await api.reviewFixPlan("r", "abc", "review-1", [], "linux-server", "review-1");
    expect(invoke).toHaveBeenLastCalledWith("review_fix_plan", { repo: "r", gitRef: "abc", review: "review-1", findings: [], environment: "linux-server", reviewId: "review-1" });
    await api.reviewFixSent("r", "abc", ["a:1"], "fix-1", "linux-server", "review-1");
    expect(invoke).toHaveBeenLastCalledWith("review_fix_sent", { repo: "r", gitRef: "abc", findings: ["a:1"], agent: "fix-1", environment: "linux-server", reviewId: "review-1" });
  });
});

describe("api loop commands with an environment", () => {
  it("loopsList sends the environment, local by default", async () => {
    await api.loopsList();
    expect(invoke).toHaveBeenLastCalledWith("loops_list", { environment: "local" });
    await api.loopsList("linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_list", { environment: "linux-server" });
  });

  it("loopsRemove and the clear commands send confirmed before the environment", async () => {
    await api.loopsRemove("deps");
    expect(invoke).toHaveBeenLastCalledWith("loops_remove", { name: "deps", confirmed: false, environment: "local" });
    await api.loopsRemove("deps", true, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_remove", { name: "deps", confirmed: true, environment: "linux-server" });
    await api.loopsHistoryClear("deps", true, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_history_clear", { name: "deps", confirmed: true, environment: "linux-server" });
    await api.loopsMemoryClear("deps", true, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_memory_clear", { name: "deps", confirmed: true, environment: "linux-server" });
  });

  it("the other loop wrappers take a trailing environment", async () => {
    await api.loopsSetPaused("deps", true, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_set_paused", { name: "deps", paused: true, environment: "linux-server" });
    await api.loopsRunNow("deps", "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_run_now", { name: "deps", environment: "linux-server" });
    await api.loopsHistory("deps", 200, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_history", { name: "deps", limit: 200, environment: "linux-server" });
    await api.loopsHistoryRun("deps", 3, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_history_run", { name: "deps", seq: 3, environment: "linux-server" });
    await api.loopsMemory("deps", "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_memory", { name: "deps", environment: "linux-server" });
    await api.loopsMemorySet("deps", "k", "v", 2, "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_memory_set", { name: "deps", key: "k", value: "v", expectRev: 2, environment: "linux-server" });
    await api.loopsMemoryRemove("deps", "k", "linux-server");
    expect(invoke).toHaveBeenLastCalledWith("loops_memory_remove", { name: "deps", key: "k", environment: "linux-server" });
  });
});

describe("api wiki commands", () => {
  const page = { scope: "local", id: null, path: "notes/a", title: "A", tags: [], frontmatter: null, body: "# A", baseEtag: null, createOnly: true };

  it("wikiPut sends the page and the workspace", async () => {
    await api.wikiPut(page, null);
    expect(invoke).toHaveBeenLastCalledWith("wiki_put", { page, workspace: null });
  });

  it("wikiMove passes the etag, the rewrite flag and the workspace", async () => {
    await api.wikiMove("local/a", "b", "sha256:1", false, "w-1");
    expect(invoke).toHaveBeenLastCalledWith("wiki_move", {
      reference: "local/a",
      newPath: "b",
      baseEtag: "sha256:1",
      rewrite: false,
      workspace: "w-1",
    });
  });

  it("resumeAgent invokes resume_agent with the workspace and environment", async () => {
    await api.resumeAgent("fix-1");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("resume_agent", { workspaceId: "fix-1", environment: "local" });
  });

  it("wikiSearch sends the scopes, limit and sort", async () => {
    await api.wikiSearch("deploy", ["local", "project:infra"], 20, "title", null);
    expect(invoke).toHaveBeenLastCalledWith("wiki_search", {
      query: "deploy",
      scopes: ["local", "project:infra"],
      limit: 20,
      sort: "title",
      workspace: null,
    });
  });
});

describe("api mail commands", () => {
  it("mailSend passes the workspace, environment, kind, text and reply target", async () => {
    await api.mailSend("w1", "win-rig", "instruction", "go on", null);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_send", {
      workspaceId: "w1",
      environment: "win-rig",
      kind: "instruction",
      text: "go on",
      replyTo: null,
    });
  });

  it("mailSend defaults the environment to local", async () => {
    await api.mailSend("w1", undefined, "note", "fyi", "m-1");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_send", {
      workspaceId: "w1",
      environment: "local",
      kind: "note",
      text: "fyi",
      replyTo: "m-1",
    });
  });

  it("mailList passes the workspace, environment and openOnly", async () => {
    await api.mailList("w1", "local", true);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_list", { workspaceId: "w1", environment: "local", openOnly: true });
  });

  it("mailList passes a non-local environment through", async () => {
    await api.mailList("w1", "edge", false);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_list", { workspaceId: "w1", environment: "edge", openOnly: false });
  });

  it("mailList defaults the environment to local", async () => {
    await api.mailList("w1", undefined, true);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_list", { workspaceId: "w1", environment: "local", openOnly: true });
  });

  it("mailWatch passes the workspace, environment, after_seq and a channel for the batches", async () => {
    const onBatch = vi.fn();
    await api.mailWatch("w1", undefined, 7, onBatch);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_watch", {
      workspaceId: "w1",
      environment: "local",
      afterSeq: 7,
      onBatch: "chan",
    });
    const deliver = channel.mock.calls[0]?.[0];
    deliver?.({ workspace: "w1", environment: "", messages: [], nextSeq: 7 });
    expect(onBatch).toHaveBeenCalledWith({ workspace: "w1", environment: "", messages: [], nextSeq: 7 });
  });

  it("mailReply passes the id, text and decision", async () => {
    await api.mailReply("m-1", "yes", true);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_reply", { id: "m-1", text: "yes", allow: true });
  });

  it("mailReply sends a null decision for a plain answer", async () => {
    await api.mailReply("m-1", "because", undefined);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("mail_reply", { id: "m-1", text: "because", allow: null });
  });
});

describe("api links in the web app", () => {
  // The test setup makes the app look like the Tauri shell; these run as a browser.
  const internals: unknown = Reflect.get(window, "__TAURI_INTERNALS__");
  beforeEach(() => void Reflect.deleteProperty(window, "__TAURI_INTERNALS__"));
  afterEach(() => void Reflect.set(window, "__TAURI_INTERNALS__", internals));

  const ID = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";

  const follow = async (path: string) => {
    history.replaceState(null, "", path);
    const onKey = vi.fn();
    const onItem = vi.fn();
    const stop = await api.onTraySelect(onKey, onItem);
    return { onKey, onItem, stop };
  };

  it("reads ?item= once and removes it from the address", async () => {
    const first = await follow(`/?item=${ID}&x=1`);
    expect(first.onItem).toHaveBeenCalledExactlyOnceWith(ID);
    expect(location.search).toBe("?x=1");
    const onItem = vi.fn();
    await api.onTraySelect(vi.fn(), onItem);
    expect(onItem).not.toHaveBeenCalled();
  });

  it("ignores an ?item= that is not an id", async () => {
    for (const bad of ["--file", "../x", "", ID.toLowerCase(), `${ID}X`]) {
      const { onItem } = await follow(`/?item=${encodeURIComponent(bad)}`);
      expect(onItem).not.toHaveBeenCalled();
      expect(location.search).toBe("");
    }
  });

  it("opens the item of a service worker's message, or the agent of one without", async () => {
    const worker = new EventTarget();
    Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: worker });
    const { onKey, onItem, stop } = await follow("/");
    const say = (data: unknown) => worker.dispatchEvent(new MessageEvent("message", { data }));
    say({ type: "select", item: ID });
    say({ type: "select", item: "../x" });
    say({ type: "select", key: "fix-login" });
    expect(onItem).toHaveBeenCalledExactlyOnceWith(ID);
    expect(onKey).toHaveBeenCalledExactlyOnceWith("fix-login");
    stop();
    say({ type: "select", key: "later" });
    expect(onKey).toHaveBeenCalledTimes(1);
    Reflect.deleteProperty(navigator, "serviceWorker");
  });
});

describe("feed", () => {
  beforeEach(() => {
    invoke.mockClear();
    listen.mockClear();
  });

  it.each([
    ["feed_get", () => api.feedGet(), undefined],
    ["feed_item", () => api.feedItem("m-1"), { id: "m-1" }],
    ["feed_answer", () => api.feedAnswer("m-1", "yes"), { id: "m-1", text: "yes" }],
    ["feed_allow", () => api.feedAllow("m-1", "ab"), { id: "m-1", sha256: "ab" }],
    ["feed_read", () => api.feedRead(["m-1", "m-2"]), { ids: ["m-1", "m-2"] }],
  ])("calls %s with its arguments", async (command, run, args) => {
    await run();
    expect(invoke).toHaveBeenCalledExactlyOnceWith(command, args);
  });

  it("listens for the feed event only, in the desktop app", async () => {
    Reflect.set(window, "__TAURI_INTERNALS__", {});
    await api.onFeed(vi.fn());
    Reflect.deleteProperty(window, "__TAURI_INTERNALS__");
    expect(listen.mock.calls.map(([event]) => event)).toEqual(["feed"]);
  });

  it("in the web app also calls the handler when the socket connects, and stops both", async () => {
    const before: unknown = Reflect.get(window, "__TAURI_INTERNALS__");
    Reflect.deleteProperty(window, "__TAURI_INTERNALS__");
    const handler = vi.fn();
    const stop = await api.onFeed(handler);
    expect(listen.mock.calls.map(([event]) => event)).toEqual(["feed", "connected"]);
    listen.mock.calls.forEach(([, call]) => call());
    expect(handler).toHaveBeenCalledTimes(2);
    stop();
    const stops = await Promise.all(listen.mock.results.map((result) => result.value as Promise<ReturnType<typeof vi.fn>>));
    stops.forEach((unlisten) => expect(unlisten).toHaveBeenCalledTimes(1));
    if (before !== undefined) {
      Reflect.set(window, "__TAURI_INTERNALS__", before);
    }
  });
});
