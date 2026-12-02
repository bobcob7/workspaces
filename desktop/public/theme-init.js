(() => {
  const read = (key, allowed, fallback) => {
    try {
      const value = localStorage.getItem(key);
      return allowed.includes(value) ? value : fallback;
    } catch {
      return fallback;
    }
  };
  const pref = read("ws.theme", ["system", "light", "dark"], "system");
  const scheme = read("ws.scheme", ["default", "contrast", "graphite"], "default");
  const dark = pref === "dark" || (pref === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  const root = document.documentElement;
  root.dataset.theme = dark ? "dark" : "light";
  root.dataset.scheme = scheme;
  root.style.colorScheme = dark ? "dark" : "light";
})();
