// Server-safe constants for the theme (imported by the root layout, which is a
// server component, and by the client ThemeProvider).

export const THEME_KEY = "observepilot.theme";

/** Inline script for <head>: applies the saved theme before first paint. */
export const themeBootScript = `(function(){try{var c=localStorage.getItem("${THEME_KEY}")||"dark";var r=c==="system"?(matchMedia("(prefers-color-scheme: light)").matches?"light":"dark"):c;document.documentElement.setAttribute("data-theme",r);}catch(e){document.documentElement.setAttribute("data-theme","dark");}})();`;
