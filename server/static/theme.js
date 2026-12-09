(function () {
  if (window.__modelpuddleThemeInstalled) return;
  window.__modelpuddleThemeInstalled = true;
  var key = "modelpuddle-theme";
  var root = document.documentElement;
  root.classList.add("js");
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

  // The server names the current sections on <body data-nav>. The header is permanent across
  // Turbo visits, so copy the new page's marks onto it instead of working them out here.
  function updateHeader() {
    var header = document.getElementById("site-header");
    if (!header || !document.body) return;
    var current = (document.body.getAttribute("data-nav") || "").split(" ");
    var sections = { "/": "challenges", "/bench": "bench", "/about": "about", "/settings": "settings" };
    header.querySelectorAll("nav a, .account-dropdown a").forEach(function (link) {
      var href = link.getAttribute("href") || "";
      var section = sections[href] || (href.indexOf("/u/") === 0 ? "profile" : "");
      if (section && current.indexOf(section) >= 0) link.setAttribute("aria-current", "page");
      else link.removeAttribute("aria-current");
    });
    var menu = header.querySelector("details.account-menu");
    if (menu) menu.open = false;
  }

  function syncLeaderboard() {
    if (!/^\/c\/[^/]+$/.test(location.pathname)) return;
    var frame = document.getElementById("leaderboard");
    var selected = frame && frame.querySelector('nav.sort-tabs a[aria-current="page"]');
    if (!selected) return;
    var shown = new URL(selected.href);
    var wanted = new URL(location.href);
    var keys = ["sort", "model", "size"];
    var defaults = { sort: "time", model: "", size: "" };
    var stale = shown.pathname !== wanted.pathname || keys.some(function (key) {
      return (shown.searchParams.get(key) || defaults[key]) !== (wanted.searchParams.get(key) || defaults[key]);
    });
    if (!stale || frame.dataset.syncing === wanted.href) return;
    frame.dataset.syncing = wanted.href;
    fetch(wanted.href, { headers: { "Turbo-Frame": "leaderboard" }, credentials: "same-origin" })
      .then(function (response) {
        if (!response.ok) throw new Error("leaderboard refresh failed");
        return response.text();
      })
      .then(function (html) {
        if (location.href !== wanted.href || !frame.isConnected) return;
        var replacement = new DOMParser().parseFromString(html, "text/html").getElementById("leaderboard");
        if (!replacement) throw new Error("leaderboard frame missing");
        frame.innerHTML = replacement.innerHTML;
      })
      .catch(function () {
        if (location.href === wanted.href) location.reload();
      })
      .finally(function () { delete frame.dataset.syncing; });
  }

  // markScrollers fades a scrolling table's right edge while more columns are off screen,
  // and drops the "scroll sideways" hint from tables that fit.
  function markScroller(box) {
    var hidden = box.scrollWidth - box.clientWidth;
    box.classList.toggle("fits", hidden <= 1);
    box.classList.toggle("more", hidden - box.scrollLeft > 1);
  }

  function markScrollers() {
    document.querySelectorAll(".table-scroll").forEach(markScroller);
  }

  // Challenge filters (challenge_filters.go): the server sends the table filtered by the URL;
  // a checkbox filters the rows at once and keeps the URL in step, so a link shares the view.
  function filterSummary(names, total) {
    if (names.length === total) return "All";
    if (!names.length) return "None";
    if (names.length <= 2) return names.join(", ");
    return names[0] + " +" + (names.length - 1);
  }

  function applyFilters(form) {
    var section = form.closest("section") || document;
    var groups = [];
    var active = false;
    form.querySelectorAll("details[data-filter-group]").forEach(function (menu) {
      var boxes = Array.prototype.slice.call(menu.querySelectorAll('input[type="checkbox"]'));
      var picked = boxes.filter(function (box) { return box.checked; });
      var all = picked.length === boxes.length;
      var summary = menu.querySelector(".filter-summary");
      if (summary) {
        summary.textContent = filterSummary(picked.map(function (box) { return box.dataset.name; }), boxes.length);
        summary.classList.toggle("active", !all);
      }
      active = active || !all;
      groups.push({ key: menu.dataset.filterGroup, all: all, values: picked.map(function (box) { return box.value; }) });
    });
    var rows = section.querySelectorAll("tr[data-facets]");
    var shown = 0;
    rows.forEach(function (row) {
      var facets = (row.dataset.facets || "").split(" ");
      var match = groups.every(function (group) {
        return group.all || group.values.some(function (value) { return facets.indexOf(group.key + ":" + value) >= 0; });
      });
      row.classList.toggle("filtered-out", !match);
      if (match) shown++;
    });
    var empty = section.querySelector("[data-filter-empty]");
    if (empty) empty.classList.toggle("filtered-out", shown > 0);
    var count = form.querySelector("[data-filter-count]");
    if (count) {
      count.textContent = shown + " of " + rows.length;
      count.classList.toggle("filtered-out", !active);
    }
    var reset = form.querySelector("[data-filter-reset]");
    if (reset) reset.classList.toggle("filtered-out", !active);
    var url = new URL(location.href);
    url.searchParams.delete("tag");
    groups.forEach(function (group) {
      url.searchParams.delete(group.key);
      if (group.all) return;
      if (!group.values.length) url.searchParams.append(group.key, "none");
      group.values.forEach(function (value) { url.searchParams.append(group.key, value); });
    });
    if (url.href !== location.href) history.replaceState(history.state, "", url.href);
    markScrollers();
  }

  function closeFilterMenus(except) {
    document.querySelectorAll("details.filter-menu[open]").forEach(function (menu) {
      if (menu !== except) menu.open = false;
    });
  }

  document.addEventListener("change", function (event) {
    var form = event.target.closest && event.target.closest("form[data-filter-form]");
    if (form) applyFilters(form);
  });
  document.addEventListener("submit", function (event) {
    if (!event.target.matches("form[data-filter-form]")) return;
    event.preventDefault();
    applyFilters(event.target);
  });
  document.addEventListener("click", function (event) {
    var set = event.target.closest("[data-filter-set]");
    if (set) {
      set.closest("details").querySelectorAll('input[type="checkbox"]').forEach(function (box) {
        box.checked = set.dataset.filterSet === "all";
      });
      applyFilters(set.closest("form"));
      return;
    }
    var reset = event.target.closest("[data-filter-reset]");
    if (reset) {
      event.preventDefault();
      var form = reset.closest("form");
      form.querySelectorAll('input[type="checkbox"]').forEach(function (box) { box.checked = true; });
      closeFilterMenus(null);
      applyFilters(form);
      return;
    }
    closeFilterMenus(event.target.closest("details.filter-menu"));
  });
  document.addEventListener("keydown", function (event) {
    if (event.key !== "Escape") return;
    document.querySelectorAll("details.filter-menu[open]").forEach(function (menu) {
      var focused = menu.contains(document.activeElement);
      menu.open = false;
      if (focused) menu.querySelector("summary").focus();
    });
  });

  function updateShell() {
    updateButton();
    updateHeader();
    syncLeaderboard();
    markScrollers();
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
  // DOMContentLoaded waits for the deferred Turbo script, which can take seconds on a slow link;
  // mark the page as soon as it is parsed instead.
  document.addEventListener("readystatechange", function () {
    if (document.readyState === "interactive") updateShell();
  });
  document.addEventListener("turbo:load", updateShell);
  document.addEventListener("turbo:frame-load", markScrollers);
  document.addEventListener("scroll", function (event) {
    if (event.target.classList && event.target.classList.contains("table-scroll")) markScroller(event.target);
  }, true);
  addEventListener("resize", markScrollers);
  matchMedia("(prefers-color-scheme: light)").addEventListener("change", updateButton);
})();
