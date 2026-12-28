(() => {
  const isEn = document.documentElement.lang.startsWith("en");
  const FALLBACK_VERSION = "0.12.2";
  const REPO = "2fa0/xylring";
  const THEME_KEY = "xylring-theme";

  // 0. Theme toggle (follows system by default, persists explicit choice)
  const themeMeta = document.querySelector('meta[name="theme-color"]');
  const heroImg = document.querySelector("[data-light-src][data-dark-src]");
  const mqDark = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  const themeBtns = [...document.querySelectorAll("[data-theme-toggle]")];

  function resolveTheme() {
    const saved = document.documentElement.getAttribute("data-theme");
    if (saved === "light" || saved === "dark") return saved;
    return mqDark && mqDark.matches ? "dark" : "light";
  }

  function syncThemeUI(mode) {
    if (themeMeta) {
      themeMeta.setAttribute("content", mode === "dark" ? "#15120f" : "#faf7f2");
    }
    if (heroImg) {
      const nextSrc = heroImg.getAttribute(mode === "dark" ? "data-dark-src" : "data-light-src");
      if (nextSrc && heroImg.getAttribute("src") !== nextSrc) {
        heroImg.setAttribute("src", nextSrc);
      }
    }
    themeBtns.forEach((btn) => {
      const isDark = mode === "dark";
      btn.setAttribute("aria-pressed", String(isDark));
      btn.setAttribute(
        "aria-label",
        isEn
          ? isDark
            ? "Switch to light mode"
            : "Switch to dark mode"
          : isDark
            ? "切换到浅色模式"
            : "切换到深色模式"
      );
    });
  }

  themeBtns.forEach((btn) => {
    btn.addEventListener("click", () => {
      const next = resolveTheme() === "dark" ? "light" : "dark";
      document.documentElement.setAttribute("data-theme", next);
      try {
        localStorage.setItem(THEME_KEY, next);
      } catch {
        // Storage unavailable (private mode); apply for current session only
      }
      syncThemeUI(next);
    });
  });

  if (mqDark) {
    const handleSystemChange = () => {
      let saved = null;
      try {
        saved = localStorage.getItem(THEME_KEY);
      } catch {
        saved = null;
      }
      if (!saved) {
        syncThemeUI(mqDark.matches ? "dark" : "light");
      }
    };
    if (mqDark.addEventListener) mqDark.addEventListener("change", handleSystemChange);
    else if (mqDark.addListener) mqDark.addListener(handleSystemChange);
  }

  syncThemeUI(resolveTheme());

  // 1. Mobile drawer toggle
  const navToggle = document.querySelector("[data-nav-toggle]");
  const navDrawer = document.querySelector("[data-nav-drawer]");
  if (navToggle && navDrawer) {
    const closeDrawer = () => {
      navDrawer.classList.remove("is-open");
      navToggle.setAttribute("aria-expanded", "false");
    };
    navToggle.addEventListener("click", () => {
      const open = navDrawer.classList.toggle("is-open");
      navToggle.setAttribute("aria-expanded", String(open));
    });
    navDrawer.querySelectorAll("a").forEach((a) => {
      a.addEventListener("click", closeDrawer);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && navDrawer.classList.contains("is-open")) {
        closeDrawer();
        navToggle.focus();
      }
    });
  }

  // 2. Accessible click tabs (showcase & CLI)
  function initTabs(groupEl) {
    const tabs = [...groupEl.querySelectorAll("[role='tab']")];
    const panels = tabs
      .map((t) => document.getElementById(t.getAttribute("aria-controls")))
      .filter(Boolean);

    function activate(tab) {
      tabs.forEach((t) => {
        const active = t === tab;
        t.setAttribute("aria-selected", String(active));
        t.tabIndex = active ? 0 : -1;
      });
      panels.forEach((p) => {
        p.hidden = p.id !== tab.getAttribute("aria-controls");
      });
    }

    tabs.forEach((tab, idx) => {
      tab.addEventListener("click", () => activate(tab));
      tab.addEventListener("keydown", (e) => {
        let next = idx;
        if (e.key === "ArrowRight") next = (idx + 1) % tabs.length;
        else if (e.key === "ArrowLeft") next = (idx - 1 + tabs.length) % tabs.length;
        else if (e.key === "Home") next = 0;
        else if (e.key === "End") next = tabs.length - 1;
        else return;
        e.preventDefault();
        tabs[next].focus();
        activate(tabs[next]);
      });
    });
  }

  document.querySelectorAll("[data-tabs]").forEach(initTabs);

  // 3. Copy buttons with fallback & explicit error feedback
  const copiedLabel = isEn ? "Copied" : "已复制";
  const failedLabel = isEn ? "Failed" : "复制失败";
  let liveRegion = document.querySelector("[data-live-status]");
  if (!liveRegion) {
    liveRegion = document.createElement("span");
    liveRegion.className = "sr-only";
    liveRegion.setAttribute("role", "status");
    liveRegion.setAttribute("aria-live", "polite");
    liveRegion.setAttribute("data-live-status", "");
    document.body.appendChild(liveRegion);
  }

  function fallbackCopy(text) {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.top = "-9999px";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {
      ok = false;
    }
    ta.remove();
    return ok;
  }

  document.querySelectorAll("[data-copy-target], [data-copy-text]").forEach((btn) => {
    const origText = btn.textContent;
    let timer = 0;
    btn.addEventListener("click", async () => {
      let text = btn.getAttribute("data-copy-text") || "";
      const targetId = btn.getAttribute("data-copy-target");
      if (targetId) {
        const container = document.getElementById(targetId);
        if (container) {
          const visiblePre = [...container.querySelectorAll("pre")].find((p) => !p.hidden);
          text = (visiblePre || container).innerText.trim();
        }
      }
      if (!text) return;

      let ok = false;
      try {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(text);
          ok = true;
        } else {
          ok = fallbackCopy(text);
        }
      } catch {
        ok = fallbackCopy(text);
      }

      clearTimeout(timer);
      btn.classList.remove("is-copied", "is-error");
      if (ok) {
        btn.textContent = copiedLabel;
        btn.classList.add("is-copied");
        liveRegion.textContent = copiedLabel;
      } else {
        btn.textContent = failedLabel;
        btn.classList.add("is-error");
        liveRegion.textContent = isEn
          ? "Copy failed. Please select and copy the text manually."
          : "复制失败，请手动选中命令复制。";
      }
      timer = window.setTimeout(() => {
        btn.textContent = origText;
        btn.classList.remove("is-copied", "is-error");
      }, 1800);
    });
  });

  // 4. Platform recommendation + live GitHub latest stable release sync
  async function detectPlatformKey() {
    const ua = navigator.userAgent.toLowerCase();
    if (ua.includes("win")) return "win";
    if (ua.includes("mac")) {
      if (navigator.userAgentData && typeof navigator.userAgentData.getHighEntropyValues === "function") {
        try {
          const hints = await navigator.userAgentData.getHighEntropyValues(["architecture"]);
          const arch = String(hints.architecture || "").toLowerCase();
          if (arch.includes("arm")) return "mac-arm64";
          if (arch.includes("x86")) return "mac-amd64";
        } catch {
          return "";
        }
      }
      return "";
    }
    return "";
  }

  function applyPlatformRecommendation(platformKey) {
    document.querySelectorAll("[data-platform]").forEach((card) => {
      const isMatch = Boolean(platformKey) && card.getAttribute("data-platform") === platformKey;
      card.classList.toggle("is-recommended", isMatch);
      const slot = card.querySelector("[data-rec-badge]");
      if (slot) slot.hidden = !isMatch;
      const primaryLink = card.querySelector(".dl-card__actions .btn");
      if (primaryLink) {
        primaryLink.classList.toggle("btn--primary", isMatch);
        primaryLink.classList.toggle("btn--secondary", !isMatch);
      }
    });
  }

  detectPlatformKey().then(applyPlatformRecommendation);

  async function syncLatestRelease() {
    try {
      const res = await fetch(`https://api.github.com/repos/${REPO}/releases/latest`, {
        headers: { Accept: "application/vnd.github+json" },
      });
      if (!res.ok) return;
      const data = await res.json();
      const tag = String(data.tag_name || "").replace(/^v/, "") || FALLBACK_VERSION;
      document.querySelectorAll("[data-release-version]").forEach((el) => {
        el.textContent = `v${tag}`;
      });
      const assets = Array.isArray(data.assets) ? data.assets : [];
      const findAsset = (suffix) => assets.find((a) => String(a.name || "").endsWith(suffix));

      const map = [
        ["dl-mac-arm64", "-arm64.dmg"],
        ["dl-mac-amd64", "-amd64.dmg"],
        ["dl-win-setup", "-amd64.exe"],
        ["dl-win-zip", "-windows-x64.zip"],
      ];
      map.forEach(([id, suffix]) => {
        const asset = findAsset(suffix);
        if (!asset || !asset.browser_download_url) return;
        const link = document.getElementById(id);
        if (link) link.href = asset.browser_download_url;
        const nameEl = document.getElementById(`${id}-name`);
        if (nameEl) nameEl.textContent = asset.name;
      });
    } catch {
      // Offline / rate-limited: keep static release links
    }
  }

  syncLatestRelease();
})();
