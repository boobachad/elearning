(() => {
  try {
    const raw = window.localStorage.getItem("elearn-theme");
    let preference = "system";
    if (raw === "light" || raw === "dark" || raw === "system") {
      preference = raw;
    } else if (raw) {
      const parsed = JSON.parse(raw);
      const saved = parsed?.state?.preference;
      if (saved === "light" || saved === "dark" || saved === "system") {
        preference = saved;
      }
    }
    const prefersDark =
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-color-scheme: dark)").matches;
    const resolved =
      preference === "system" ? (prefersDark ? "dark" : "light") : preference;

    const root = document.documentElement;
    root.dataset.theme = resolved;
    root.style.colorScheme = resolved;

    const themeColor = resolved === "dark" ? "#0a0a0a" : "#f7f6f2";
    for (const metaTheme of document.querySelectorAll(
      'meta[name="theme-color"]',
    )) {
      metaTheme.setAttribute("content", themeColor);
    }
  } catch {
    // Fallback gracefully to default light theme if storage is unavailable.
  }
})();
