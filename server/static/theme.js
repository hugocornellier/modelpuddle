(function () {
  if (window.__modelpuddleThemeInstalled) return;
  window.__modelpuddleThemeInstalled = true;
  var key = "modelpuddle-theme";
  var root = document.documentElement;
  var choice = "";
  try {
    choice = localStorage.getItem(key) || "";
  } catch (_) {}
  if (choice === "light" || choice === "dark") root.dataset.theme = choice;

  function currentTheme() {
    return root.dataset.theme || (matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark");
  }

  function updateButton() {
    var button = document.getElementById("theme-toggle");
    if (!button) return;
    var next = currentTheme() === "dark" ? "light" : "dark";
    button.textContent = next === "light" ? "☀" : "☾";
    button.setAttribute("aria-label", "Switch to " + next + " theme");
    button.setAttribute("title", "Switch to " + next + " theme");
  }

  function updateHeader() {
    var path = location.pathname;
    var header = document.getElementById("site-header");
    if (!header) return;
    var links = header.querySelectorAll('a[aria-current="page"], nav a, .account-dropdown a');
    links.forEach(function (link) {
      var href = link.getAttribute("href") || "";
      var current = href === "/" ? path === "/" || path.startsWith("/c/") || path.startsWith("/r/")
        : href === "/settings" ? path.startsWith("/settings")
        : href.startsWith("/u/") && path.startsWith("/u/");
      if (current) link.setAttribute("aria-current", "page");
      else link.removeAttribute("aria-current");
    });
    var menu = header.querySelector("details.account-menu");
    if (menu) menu.open = false;
  }

  function updateShell() {
    updateButton();
    updateHeader();
  }

  document.addEventListener("click", function (event) {
    var button = event.target.closest("#theme-toggle");
    if (!button) return;
    var next = currentTheme() === "dark" ? "light" : "dark";
    root.dataset.theme = next;
    try {
      localStorage.setItem(key, next);
    } catch (_) {}
    updateButton();
  });
  document.addEventListener("DOMContentLoaded", updateShell);
  document.addEventListener("turbo:load", updateShell);
  matchMedia("(prefers-color-scheme: light)").addEventListener("change", updateButton);
})();
