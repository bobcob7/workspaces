/*
 * Mockup kit runtime (docs/ui/mockups). No dependencies.
 *
 * Load it in <head>, after the stylesheets, without defer:
 *   <script src="kit.js"></script>
 *
 * URL parameters (all optional):
 *   theme  = dark | light                       (default dark)
 *   scheme = default | contrast | graphite      (default default)
 *   width  = desktop | phone                    (browse mode only; default desktop)
 *   shot   = <screen id>                        shot mode: only that screen, filling the viewport
 *
 * Browse mode (no shot): a toolbar switches theme, scheme and width; every
 * <section class="screen" id="…"> shows its header and a live frame. The
 * frame is an <iframe> of this page in shot mode, 1440 × 900 (scaled to fit)
 * or 390 × 844, so the real media queries in tokens.css and kit.css apply.
 * page.html#screen-id scrolls to a screen.
 *
 * Shot mode: page.html?shot=<id>&theme=light&scheme=default, rendered in a
 * 1440 × 900 or 390 × 844 viewport. shoot.mjs and the TS task use it.
 *
 * Shell parts: <nav class="rail" data-kit="rail" data-current="agents">,
 * <nav class="bottom-nav" data-kit="bottom-nav" data-current="agents"> and
 * <footer class="statusbar" data-kit="statusbar"> are filled in by kit.js, so
 * pages don't repeat them (see fillShell below).
 *
 * Icons: <span class="icon" data-icon="close"></span> becomes an inline SVG
 * from the sprite below (outline, 24 × 24 viewBox, stroke 1.8, currentColor;
 * docs/ui/iconography.md). Add data-size="20" for 20 px. An unknown name logs
 * a console error, so typos fail the "no console errors" check.
 */
(() => {
  "use strict";

  const THEMES = ["dark", "light"];
  const SCHEMES = ["default", "contrast", "graphite"];
  const WIDTHS = ["desktop", "phone"];
  const FRAME = { desktop: { w: 1440, h: 900 }, phone: { w: 390, h: 844 } };

  const params = new URLSearchParams(location.search);
  const pick = (key, allowed, fallback) => {
    const value = params.get(key);
    return allowed.includes(value) ? value : fallback;
  };
  const state = {
    theme: pick("theme", THEMES, "dark"),
    scheme: pick("scheme", SCHEMES, "default"),
    width: pick("width", WIDTHS, "desktop"),
    shot: params.get("shot"),
  };

  const root = document.documentElement;
  root.dataset.theme = state.theme;
  root.dataset.scheme = state.scheme;
  root.dataset.mode = state.shot ? "shot" : "browse";
  root.dataset.width = state.width;

  /* ---------- Icon sprite (paths drawn for this kit; outline style) ---------- */
  const ICONS = {
    // Disclosure and menus
    "chevron-right": '<path d="m9 6 6 6-6 6"/>',
    "chevron-down": '<path d="m6 9 6 6 6-6"/>',
    more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
    close: '<path d="M6 6l12 12M18 6 6 18"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
    "arrow-left": '<path d="M19 12H5M11 6l-6 6 6 6"/>',
    "arrow-return": '<path d="M6 4v9a3 3 0 0 0 3 3h10"/><path d="m15 12 4 4-4 4"/>',
    // Actions
    plus: '<path d="M12 5v14M5 12h14"/>',
    search: '<circle cx="11" cy="11" r="6.5"/><path d="m20 20-4.4-4.4"/>',
    filter: '<path d="M4 5h16l-6 7.5V19l-4 1.5v-8Z"/>',
    refresh: '<path d="M20 12a8 8 0 1 1-2.3-5.6"/><path d="M20 4v4h-4"/>',
    copy: '<rect x="8.5" y="8.5" width="11" height="11" rx="2"/><path d="M15.5 8.5V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7.5a2 2 0 0 0 2 2h2.5"/>',
    "external-link": '<path d="M14 4h6v6"/><path d="M20 4 11 13"/><path d="M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/>',
    upload: '<path d="M12 15V4M7 9l5-5 5 5"/><path d="M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>',
    attach: '<path d="m20 11.5-8.1 8.1a5 5 0 0 1-7.1-7.1l8.5-8.5a3.3 3.3 0 0 1 4.7 4.7l-8.5 8.5a1.7 1.7 0 0 1-2.4-2.4l7.8-7.8"/>',
    edit: '<path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16Z"/><path d="m13.5 6.5 4 4"/>',
    trash: '<path d="M4 7h16M9 7V4.5h6V7M6.5 7l1 13h9l1-13"/><path d="M10 11v5.5M14 11v5.5"/>',
    play: '<path d="M7 4.5v15l12.5-7.5Z"/>',
    pause: '<path d="M8 5v14M16 5v14"/>',
    stop: '<rect x="6" y="6" width="12" height="12" rx="1.5"/>',
    terminal: '<rect x="3" y="4.5" width="18" height="15" rx="2"/><path d="m7 9.5 3 2.5-3 2.5M12.5 15H17"/>',
    chat: '<path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12Z"/>',
    eye: '<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="2.8"/>',
    "eye-off": '<path d="M4 4l16 16"/><path d="M10.6 6.1A9 9 0 0 1 12 6c6 0 9.5 6 9.5 6a16 16 0 0 1-2.6 3.3M6.6 7.6C4 9.4 2.5 12 2.5 12S6 18 12 18c1.6 0 3-.4 4.3-1"/><path d="M9.9 10a2.8 2.8 0 0 0 4 4"/>',
    bolt: '<path d="M13 3 5 13.5h6l-1 7.5 8-10.5h-6Z"/>',
    sidebar: '<rect x="3" y="4.5" width="18" height="15" rx="2"/><path d="M9.5 4.5v15"/>',
    keyboard: '<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6.5 10h.01M10 10h.01M14 10h.01M17.5 10h.01M8 14h8"/>',
    logout: '<path d="M14 4h4a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-4"/><path d="M10 16l-4-4 4-4M6 12h10"/>',
    // Sections (from Rail.tsx, unchanged, plus inbox)
    inbox: '<path d="M4 13 6.5 5h11L20 13v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1Z"/><path d="M4 13h4.5a3.5 3.5 0 0 0 7 0H20"/>',
    agents: '<path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12Z"/><path d="M8.5 12h.01M12 12h.01M15.5 12h.01"/>',
    repos: '<circle cx="6" cy="5" r="2.2"/><circle cx="6" cy="19" r="2.2"/><circle cx="18" cy="8" r="2.2"/><path d="M6 7.2v9.6"/><path d="M18 10.2c0 4-6 3.5-11.2 7"/>',
    reviews: '<circle cx="6" cy="5" r="2.2"/><circle cx="6" cy="19" r="2.2"/><circle cx="18" cy="19" r="2.2"/><path d="M6 7.2v9.6"/><path d="M18 16.8V9a3 3 0 0 0-3-3h-4"/><path d="M13 3.5 10.5 6 13 8.5"/>',
    loops: '<path d="M20 12a8 8 0 1 1-2.3-5.6"/><path d="M20 4v4h-4"/>',
    artifacts: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z"/><path d="M14 3v5h5"/>',
    wiki: '<path d="M4 4.5A2.5 2.5 0 0 1 6.5 2H20v15H6.5A2.5 2.5 0 0 0 4 19.5Z"/><path d="M4 19.5V21h16"/>',
    stats: '<path d="M4 20V11M10 20V5M16 20v-6M21 20H3"/>',
    settings: '<circle cx="12" cy="12" r="3"/><path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M5.3 18.7l2.1-2.1M16.6 7.4l2.1-2.1"/>',
    "more-sections": '<rect x="4" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5"/>',
    // Severity
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5.5M12 7.5h.01"/>',
    success: '<circle cx="12" cy="12" r="9"/><path d="m8 12.3 2.8 2.8L16.2 9.5"/>',
    warning: '<path d="M10.3 4.3 2.8 17.5A2 2 0 0 0 4.5 20.5h15a2 2 0 0 0 1.7-3L13.7 4.3a2 2 0 0 0-3.4 0Z"/><path d="M12 9.5v4.5M12 17h.01"/>',
    error: '<circle cx="12" cy="12" r="9"/><path d="M12 7.5V13M12 16.5h.01"/>',
    // Environments, wiki scopes, artifact kinds
    environment: '<rect x="3" y="4.5" width="18" height="11" rx="2"/><path d="M8 20h8M12 15.5V20"/>',
    "environment-offline": '<rect x="3" y="4.5" width="18" height="11" rx="2" stroke-dasharray="3 2.5"/><path d="M8 20h8M12 15.5V20"/>',
    repo: '<path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5Z"/><path d="M5 19.5A1.5 1.5 0 0 0 6.5 21H19v-3"/>',
    project: '<path d="M3 7.5A1.5 1.5 0 0 1 4.5 6H9l2 2h8.5A1.5 1.5 0 0 1 21 9.5v8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5Z"/>',
    local: '<path d="M4 11 12 4.5l8 6.5"/><path d="M6 9.5V20h12V9.5"/>',
    global: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
    image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="9.5" r="1.8"/><path d="m21 16-5-5-9 9"/>',
    document: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z"/><path d="M14 3v5h5M9 13h6M9 17h6"/>',
    text: '<path d="M5 6h14M5 10h14M5 14h10M5 18h7"/>',
  };

  const injectSprite = () => {
    const symbols = Object.entries(ICONS)
      .map(([name, body]) => `<symbol id="i-${name}" viewBox="0 0 24 24">${body}</symbol>`)
      .join("");
    const holder = document.createElement("div");
    holder.hidden = true;
    holder.innerHTML = `<svg xmlns="http://www.w3.org/2000/svg" aria-hidden="true">${symbols}</svg>`;
    document.body.prepend(holder);
  };

  const renderIcons = (scope) => {
    for (const el of scope.querySelectorAll("[data-icon]")) {
      const name = el.dataset.icon;
      if (!(name in ICONS)) {
        console.error(`kit.js: unknown icon "${name}"`);
        continue;
      }
      if (el.firstElementChild) continue;
      el.innerHTML = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><use href="#i-${name}"/></svg>`;
      if (!el.hasAttribute("aria-label")) el.setAttribute("aria-hidden", "true");
    }
  };

  /* ---------- Shared shell parts ----------
   * <nav class="rail" data-kit="rail" data-current="agents"></nav>
   * <nav class="bottom-nav" data-kit="bottom-nav" data-current="repos"></nav>
   * <footer class="statusbar" data-kit="statusbar"></footer>
   * Badges: Inbox 3 open, Agents 3 need input, Reviews 5 to review (override
   * with data-inbox="0" data-agents="0" data-reviews="0" on the element).
   */
  const SECTIONS = [
    ["inbox", "Inbox"],
    ["agents", "Agents"],
    ["repos", "Repos"],
    ["reviews", "Reviews"],
    ["loops", "Loops"],
    ["artifacts", "Artifacts"],
    ["wiki", "Wiki"],
    ["stats", "Stats"],
    ["settings", "Settings"],
  ];
  const PHONE_SLOTS = ["inbox", "agents", "reviews", "loops"];
  const badgeFor = (el, id) => {
    const fallback = { inbox: 3, agents: 3, reviews: 5 }[id] ?? 0;
    const value = Number(el.dataset[id] ?? fallback);
    if (!value) return { html: "", label: "" };
    const attention = id === "agents";
    const open = `${value} open item${value === 1 ? "" : "s"}`;
    const review = id === "inbox" ? open : `${value} to review`;
    const words = attention ? `${value} need${value === 1 ? "s" : ""} input` : review;
    return {
      html: `<span class="count${attention ? " count--attention" : ""}" aria-hidden="true">${value}</span>`,
      label: `, ${words}`,
    };
  };

  const fillRail = (el) => {
    const current = el.dataset.current;
    el.setAttribute("aria-label", "Sections");
    el.innerHTML = SECTIONS.map(([id, label], i) => {
      const badge = badgeFor(el, id);
      const spacer = id === "settings" ? '<span class="rail__spacer"></span>' : "";
      return `${spacer}<button type="button" class="rail__item" data-section="${id}"${id === current ? ' aria-current="page"' : ""} aria-label="${label}${badge.label}" data-shortcut="${id === "inbox" ? 9 : i}"><span class="icon" data-icon="${id}" data-size="20"></span><span>${label}</span>${badge.html}</button>`;
    }).join("");
  };

  const fillBottomNav = (el) => {
    const current = el.dataset.current;
    el.setAttribute("aria-label", "Sections");
    const inMore = current && !PHONE_SLOTS.includes(current);
    const slots = PHONE_SLOTS.map((id) => {
      const label = SECTIONS.find(([s]) => s === id)[1];
      const badge = badgeFor(el, id);
      return `<button type="button" class="bottom-nav__item"${id === current ? ' aria-current="page"' : ""} aria-label="${label}${badge.label}"><span class="icon" data-icon="${id}" data-size="20"></span><span>${label}</span>${badge.html}</button>`;
    });
    const moreIcon = inMore ? current : "more-sections";
    slots.push(`<button type="button" class="bottom-nav__item"${inMore ? ' aria-current="page"' : ""} aria-haspopup="dialog" aria-label="More sections"><span class="icon" data-icon="${moreIcon}" data-size="20"></span><span>More</span></button>`);
    el.innerHTML = slots.join("");
  };

  const fillStatusbar = (el) => {
    el.setAttribute("aria-label", "Stats");
    el.innerHTML = [
      "<span>5 / 12 agents</span>",
      "<span>1.24M tokens</span>",
      "<span>cache 92 %</span>",
      '<span>$4.18 <span class="sr-only">estimated at API rates</span></span>',
      "<span>CPU 23 %</span>",
      "<span>RAM 61 %</span>",
      "<span>disk 48 %</span>",
      '<button type="button" class="btn">Open stats</button>',
    ].join("");
  };

  const fillShell = (scope) => {
    scope.querySelectorAll('[data-kit="rail"]').forEach(fillRail);
    scope.querySelectorAll('[data-kit="bottom-nav"]').forEach(fillBottomNav);
    scope.querySelectorAll('[data-kit="statusbar"]').forEach(fillStatusbar);
  };

  /* ---------- URL helpers ---------- */
  const urlFor = (overrides) => {
    const next = new URLSearchParams();
    const merged = { ...state, ...overrides };
    next.set("theme", merged.theme);
    next.set("scheme", merged.scheme);
    if (merged.shot) next.set("shot", merged.shot);
    else next.set("width", merged.width);
    return `${location.pathname}?${next.toString()}`;
  };

  /* ---------- Shot mode ---------- */
  const shotMode = () => {
    const target = document.getElementById(state.shot);
    if (!target || !target.classList.contains("screen")) {
      console.error(`kit.js: no <section class="screen" id="${state.shot}">`);
      return;
    }
    target.classList.add("is-shot");
  };

  /* ---------- Browse mode ---------- */
  const select = (label, key, values, names) => {
    const options = values
      .map((v, i) => `<option value="${v}"${state[key] === v ? " selected" : ""}>${names[i]}</option>`)
      .join("");
    return `<label class="kit-toolbar__field"><span>${label}</span><select data-key="${key}">${options}</select></label>`;
  };

  const buildToolbar = () => {
    const bar = document.createElement("nav");
    bar.className = "kit-toolbar";
    bar.setAttribute("aria-label", "Mockup controls");
    const isIndex = /(^|\/)index\.html$/.test(location.pathname) || location.pathname.endsWith("/");
    bar.innerHTML = [
      isIndex ? '<strong class="kit-toolbar__title">UI mockups</strong>' : `<a class="kit-toolbar__title" href="index.html?theme=${state.theme}&amp;scheme=${state.scheme}&amp;width=${state.width}">UI mockups</a>`,
      select("Theme", "theme", THEMES, ["Dark", "Light"]),
      select("Scheme", "scheme", SCHEMES, ["Default", "High contrast", "Graphite"]),
      isIndex ? "" : select("Width", "width", WIDTHS, ["Desktop 1440 × 900", "Phone 390 × 844"]),
    ].join("");
    bar.addEventListener("change", (event) => {
      const key = event.target.dataset.key;
      if (!key) return;
      location.href = urlFor({ [key]: event.target.value }) + location.hash;
    });
    document.body.prepend(bar);
  };

  const fit = (viewport) => {
    const { w, h } = FRAME[state.width];
    const available = viewport.parentElement.clientWidth;
    const scale = Math.min(1, available / w);
    viewport.style.width = `${w * scale}px`;
    viewport.style.height = `${h * scale}px`;
    viewport.firstElementChild.style.transform = `scale(${scale})`;
  };

  const browseMode = () => {
    buildToolbar();
    const viewports = [];
    for (const screen of document.querySelectorAll("section.screen")) {
      if (!screen.id) {
        console.error("kit.js: a .screen has no id", screen);
        continue;
      }
      const head = screen.querySelector(".screen__head");
      if (head) {
        const links = document.createElement("p");
        links.className = "screen__links";
        links.innerHTML = `<a href="#${screen.id}">#${screen.id}</a> · <a href="${urlFor({ shot: screen.id })}">Open as shot</a>`;
        head.append(links);
      }
      if (!screen.querySelector(":scope > .frame")) continue;
      const { w, h } = FRAME[state.width];
      const viewport = document.createElement("div");
      viewport.className = "kit-viewport";
      viewport.dataset.width = state.width;
      const frame = document.createElement("iframe");
      frame.title = `${screen.id} (${state.width})`;
      frame.width = String(w);
      frame.height = String(h);
      frame.loading = "lazy";
      frame.src = urlFor({ shot: screen.id });
      viewport.append(frame);
      screen.append(viewport);
      viewports.push(viewport);
    }
    const refit = () => viewports.forEach(fit);
    refit();
    window.addEventListener("resize", refit);
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView();
  };

  document.addEventListener("DOMContentLoaded", () => {
    injectSprite();
    fillShell(document);
    renderIcons(document);
    if (state.shot) shotMode();
    else browseMode();
    /* shoot.mjs waits for this: ?shot, theme and scheme are applied and the icons are drawn. */
    root.dataset.kitReady = "1";
  });
})();
