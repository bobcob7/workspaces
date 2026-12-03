// The screenshots that desktop/README.md links (desktop/docs/*.png), shot from the running app with the
// mock backends, in the dark theme. Each entry: the file name, how to reach the state, and its size.
// Sizes follow the rule in docs/ui/screenshots/README.md: desktop 1440 x 900 (a few are taller or are
// a crop), phone 390 wide (x 844 at scale 2 when the file is a full phone screen).
// `h` is the helper from shoot-app.mjs: h.section(name), h.pick(name), h.click(role, name), h.settle(ms), h.reveal(text).
const D = [1440, 900, 1];
const D11 = [1440, 1100, 1];
const P = [390, 844, 2];     // phone, full screen
const P1 = [390, 844, 1];    // phone, scale 1
const crop = (sel) => ({ crop: sel });

const agent = (name) => async (p, h) => { await h.pick(name); };
const reviewsPr = (n, then) => async (p, h) => { await h.section("reviews"); await h.pick(new RegExp(`#${n} `)); if (then) await then(p, h); };
const loop = (name, then) => async (p, h) => { await h.section("loops"); await h.pick(name); if (then) await then(p, h); };
const settings = (group, then) => async (p, h) => { await h.section("settings"); await h.click("option", new RegExp(`^${group}`)); await h.settle(500); if (then) await then(p, h); };
const repo = (then) => async (p, h) => { await h.section("repos"); await h.pick(/^api/); if (then) await then(p, h); };
const artifact = (name, then) => async (p, h) => { await h.section("artifacts"); await h.pick(name); await h.settle(600); if (then) await then(p, h); };
const press = (text) => async (p, h) => { await h.click("button", text); await h.settle(600); };

export const README_SHOTS = [
  // --- Agents, conversation, create
  { file: "needs-input.png", size: D, run: agent(/^fix-login-d8efb24f/) },
  { file: "done.png", size: D, run: agent(/ask-buff-bear/) },
  { file: "new-agent.png", size: D, run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("Start agent"); } },
  { file: "new-agent-environment.png", size: D, run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("Start agent"); await p.getByRole("combobox", { name: /Environment/ }).first().click(); await h.settle(500); } },
  { file: "artifacts-new-agent.png", size: D, run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("Start agent"); } },
  { file: "scope-new-agent-default.png", size: [1100, 750, 1], run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("May start children on"); } },
  { file: "scope-new-agent-remote.png", size: [1100, 750, 1], run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("May start children on"); await p.getByRole("combobox", { name: /Environment/ }).first().click(); await h.settle(300); await p.getByRole("option", { name: /linux-server/ }).first().click(); await h.settle(500); } },
  { file: "scope-new-agent-offline.png", size: [1100, 750, 1], run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("May start children on"); await p.getByRole("checkbox", { name: /win-rig/ }).check(); await h.settle(400); } },
  { file: "scope-new-agent-error.png", size: [1100, 750, 1], run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("May start children on"); await h.settle(400); } },
  { file: "scope-new-agent-mobile.png", size: [390, 844, 1], run: async (p, h) => { await h.click("button", "New agent…"); await h.reveal("May start children on"); } },
  { file: "agents-environments.png", size: D, run: async () => {} },
  { file: "agents-environments-mobile.png", size: [390, 844, 1], web: true, run: async () => {} },
  { file: "remote-terminal.png", size: D, run: async (p, h) => { await h.pick(/api-fix-1a2b3c4d/); await h.settle(800); } },
  { file: "workspace-open.png", size: D, run: async (p, h) => { await h.pick("docs-sweep"); await h.click("button", "More actions"); await h.settle(300); } },
  { file: "open-menu-closed.png", size: D, run: async (p, h) => { await h.pick("docs-sweep"); } },
  { file: "open-menu-expanded.png", size: D, run: async (p, h) => { await h.pick("docs-sweep"); await h.click("button", /^Open/); await h.settle(400); } },
  { file: "open-menu-phone.png", size: P1, run: async (p, h) => { await h.pick("docs-sweep"); await h.click("button", "More actions"); await h.settle(400); } },
  { file: "rename.png", size: D, run: async (p, h) => { await h.pick("docs-sweep"); await h.click("button", "More actions"); await h.click("menuitem", /^Rename/); await h.settle(500); } },
  { file: "review-agent.png", size: D, run: async (p, h) => { await h.pick(/ask-buff-bear/); } },
  { file: "scope-tree.png", size: [1100, 800, 1], run: async (p, h) => { await p.getByRole("button", { name: /Expand|expand/ }).first().click().catch(() => {}); await h.settle(400); } },
  { file: "scope-tree-mobile.png", size: [390, 900, 1], run: async () => {} },
  { file: "scope-pane.png", size: [1100, 800, 1], run: agent(/^plan-scope-/) },
  { file: "scope-pane-mobile.png", size: [390, 900, 1], run: agent(/^plan-scope-/) },
  { file: "scope-child-pane.png", size: [1100, 800, 1], run: agent(/^rate-limit-tests/) },
  { file: "scope-child-pane-mobile.png", size: [390, 900, 1], run: agent(/^rate-limit-tests/) },
  { file: "scope-remove.png", size: [1100, 800, 1], run: async (p, h) => { await h.pick(/^plan-scope-/); await h.click("button", "More actions"); await h.click("menuitem", /^Remove/); await h.settle(500); } },
  { file: "scope-remove-mobile.png", size: [390, 900, 1], run: async (p, h) => { await h.pick(/^plan-scope-/); await h.click("button", "More actions"); await h.click("menuitem", /^Remove/); await h.settle(500); } },
  { file: "rollup-plan-scope.png", size: [1100, 750, 1], run: agent(/^plan-scope-/) },
  { file: "rollup-plan-scope-mobile.png", size: [390, 780, 1], run: agent(/^plan-scope-/) },
  { file: "progress-list.png", size: D, run: async () => {} },
  { file: "progress-pane.png", size: D, run: agent(/^plan-scope-/) },
  { file: "progress-children.png", size: [1440, 900, 1], run: agent(/^plan-scope-/) },
  { file: "progress-phone.png", size: [390, 780, 1], run: agent(/^plan-scope-/) },
  { file: "tree-list.png", size: [1100, 800, 1], run: async () => {} },
  { file: "tree-list-search.png", size: [1100, 800, 1], run: async (p, h) => { await p.getByLabel(/Search agents/).first().fill("lint"); await h.settle(500); } },
  { file: "tree-list-hidden.png", size: [1100, 800, 1], run: async (p, h) => { await h.click("button", /Show hidden/); await h.settle(400); } },
  { file: "tree-list-status.png", size: [1100, 800, 1], run: async (p, h) => { await p.getByRole("combobox", { name: /Status/ }).first().click(); await h.settle(300); await p.getByRole("option", { name: /Working/ }).first().click(); await h.settle(400); } },
  { file: "tree-list-mobile.png", size: [390, 800, 1], run: async () => {} },
  { file: "mobile-agents-loop-blocked.png", size: P, run: async (p, h) => { await h.pick(/loop-deps-bump/); } },
  { file: "agents-loop-blocked.png", size: D, run: async (p, h) => { await h.pick(/loop-deps-bump/); } },

  // --- Repos
  { file: "repos.png", size: D, run: repo() },
  { file: "repos-add.png", size: D, run: async (p, h) => { await h.section("repos"); await h.click("button", "Add repo…"); await h.settle(500); } },
  { file: "repos-remove.png", size: D, run: repo(async (p, h) => { await h.click("button", "More actions"); await h.click("menuitem", /^Remove/); await h.settle(500); }) },
  { file: "repos-reviews.png", size: D, run: repo(async (p, h) => { await p.getByText("Pull request reviews").first().scrollIntoViewIfNeeded().catch(() => {}); }) },

  // --- Reviews
  { file: "reviews.png", size: D, run: reviewsPr(42) },
  { file: "reviews-filters.png", size: D, run: async (p, h) => { await h.section("reviews"); await h.settle(300); } },
  { file: "reviews-filters-merge.png", size: D, run: async (p, h) => { await h.section("reviews"); await p.getByRole("button", { name: /Conflict|Blocked|Mergeable|merge/i }).first().click().catch(() => {}); await h.settle(300); } },
  { file: "mobile-reviews-filters.png", size: [375, 812, 1], run: async (p, h) => { await h.section("reviews"); } },
  { file: "reviews-forges-settings.png", size: D, run: settings("Forges") },
  { file: "settings-forges-add.png", size: D, run: settings("Forges", async (p, h) => { await p.getByRole("button", { name: /Add (host|forge)/ }).first().click().catch(() => {}); await h.settle(400); }) },
  { file: "mobile-settings-forges.png", size: [375, 812, 1], run: settings("Forges") },
  { file: "reviews-reviewed.png", size: D, run: reviewsPr(7) },
  { file: "reviews-start.png", size: D, run: reviewsPr(42, async (p, h) => { await h.click("button", "Edit before starting"); await h.settle(600); }) },
  { file: "reviews-start-environment.png", size: D, run: reviewsPr(42, async (p, h) => { await h.click("button", "Review"); await h.settle(600); }) },
  { file: "reviews-watched.png", size: D, run: async (p, h) => { await h.section("reviews"); await h.click("button", "More actions"); await p.getByRole("menuitem", { name: /Choose|Watch/ }).first().click().catch(() => {}); await h.settle(500); } },
  { file: "reviews-empty.png", size: D, run: async (p, h) => { await h.section("reviews"); } },
  { file: "reviews-ask.png", size: [1440, 900, 1], run: reviewsPr(42, async (p, h) => { await h.click("button", "Ask Claude"); await h.settle(600); }) },
  { file: "reviews-ask-started.png", size: [1440, 900, 1], run: reviewsPr(42, async (p, h) => { await h.click("button", "Ask Claude"); await h.settle(1200); }) },
  { file: "reviews-remote-runs.png", size: D, run: async (p, h) => { await h.section("reviews"); await h.pick(/#15262 /); } },
  { file: "reviews-remote-report.png", size: D, run: reviewsPr(7) },

  // --- Loops
  { file: "loops.png", size: D, run: loop(/Dependency bumps/) },
  { file: "loops-environments.png", size: D, run: async (p, h) => { await h.section("loops"); } },
  { file: "loop-new-environment.png", size: D, run: async (p, h) => { await h.section("loops"); await h.click("button", "New loop…"); await h.settle(600); } },
  { file: "loop-confirm-script.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit"); await h.settle(500); }) },
  { file: "loops-new.png", size: D, run: async (p, h) => { await h.section("loops"); await h.click("button", "New loop…"); await h.settle(600); } },
  { file: "loops-new-repos.png", size: D, run: async (p, h) => { await h.section("loops"); await h.click("button", "New loop…"); await h.settle(600); await p.getByLabel(/Repos/).first().click().catch(() => {}); await h.settle(300); } },
  { file: "loops-edit.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit"); await h.settle(600); }) },
  { file: "loops-edit-period.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit"); await h.settle(500); await p.getByLabel(/Period|Every/).first().click().catch(() => {}); await h.settle(300); }) },
  { file: "loops-edit-script.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit"); await h.settle(500); await p.getByText(/Gate script/).first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "loops-edit-hidden.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit"); await h.settle(500); await p.getByText(/Hide/).first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "loops-script.png", size: D, run: loop(/Dependency bumps/, async (p) => { await p.getByText(/Gate script/).first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "loops-paused.png", size: D, run: loop(/triage[\s\S]*every 1h/) },
  { file: "loops-history.png", size: [1440, 900, 1], run: loop(/Dependency bumps/, async (p) => { await p.getByText("History").first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "loops-history-run.png", size: D11, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", /Run details: Run 59/); await h.settle(600); }) },
  { file: "loops-history-blocked.png", size: D, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", /Run details: Run 58/); await h.settle(600); }) },
  { file: "loops-memory.png", size: D11, run: loop(/Dependency bumps/, async (p) => { await p.getByText("Memory").first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "loops-memory-edit.png", size: D11, run: loop(/Dependency bumps/, async (p, h) => { await h.click("button", "Edit last_pr"); await h.settle(500); }) },
  { file: "mobile-loops-history.png", size: P, run: loop(/Dependency bumps/, async (p) => { await p.getByText("History").first().scrollIntoViewIfNeeded().catch(() => {}); }) },
  { file: "mobile-loops-memory.png", size: P, run: loop(/Dependency bumps/, async (p) => { await p.getByText("Memory").first().scrollIntoViewIfNeeded().catch(() => {}); }) },

  // --- Artifacts
  { file: "artifacts-list.png", size: D, run: async (p, h) => { await h.section("artifacts"); } },
  { file: "artifacts-image.png", size: D, run: artifact(/login-error\.png/) },
  { file: "artifacts-markdown-threads.png", size: D, run: artifact(/Pitch: cache sharing/) },
  { file: "artifacts-markdown-threads-resolved.png", size: D, run: artifact(/Pitch: cache sharing/) },
  { file: "artifacts-phone.png", size: P, run: artifact(/Pitch: cache sharing/) },
  { file: "artifact-links-conversation.png", size: D, run: agent(/^fix-login-d8efb24f/) },
  { file: "artifact-links-artifact-page.png", size: D, run: artifact(/Pitch: cache sharing/) },
  { file: "artifact-links-conversation-phone.png", size: P1, run: agent(/^fix-login-d8efb24f/) },
  { file: "artifact-links-artifact-page-phone.png", size: P1, run: artifact(/Pitch: cache sharing/) },

  // --- Settings
  { file: "settings.png", size: D, run: settings("Reviews") },
  { file: "settings-reviews-config.png", size: D, run: settings("Reviews") },
  { file: "settings-repos.png", size: D, run: settings("Repos") },
  { file: "settings-repos-ambiguous.png", size: D, run: settings("Repos") },
  { file: "settings-workspaces.png", size: [1440, 900, 1], run: settings("Workspaces") },
  { file: "settings-notifications.png", size: D, run: settings("Notifications") },
  { file: "settings-notifications-off.png", size: D, run: settings("Notifications", async (p, h) => { await p.getByRole("switch").first().click().catch(() => {}); await h.settle(500); }) },
  { file: "settings-roles.png", size: D, run: settings("Agent roles") },
  { file: "settings-role-edit.png", size: D, run: settings("Agent roles", async (p, h) => { await h.click("button", "Edit implementer"); await h.settle(600); }) },
  { file: "settings-about-locations.png", size: D, run: settings("About") },
  { file: "settings-environments.png", size: D, run: settings("Environments") },
  { file: "settings-environments-add.png", size: D, run: settings("Environments", async (p, h) => { await h.click("button", /Add environment/); await h.settle(700); }) },
  { file: "online-settings-repos-mobile.png", size: P1, web: true, run: settings("Repos") },
  { file: "online-settings-roles-mobile.png", size: P1, web: true, run: settings("Agent roles") },
  { file: "online-settings-about-mobile.png", size: P1, web: true, run: settings("About") },
];
