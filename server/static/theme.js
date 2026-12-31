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
    return root.dataset.theme || "light"; // light unless chosen, like pirateface.co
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
    var sections = { "/": "home", "/leaderboard": "bench", "/challenges": "challenges", "/about": "about" };
    header.querySelectorAll("nav a").forEach(function (link) {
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

  // Run history (model_profile.go): Load more fetches the next page of runs as an HTML fragment
  // (?part=runs) and appends its rows, skipping any already shown; it also loads by itself as
  // it nears the screen. Without JavaScript it is a plain link to the next page.
  var runsObserver = null;
  function loadMoreRuns(link) {
    var more = link.closest("[data-history-more]");
    var rows = document.querySelector("[data-history-rows]");
    if (!more || !rows || link.dataset.loading) return;
    link.dataset.loading = "1";
    link.setAttribute("aria-busy", "true");
    fetch(link.dataset.fragment, { credentials: "same-origin" })
      .then(function (response) {
        if (!response.ok) throw new Error("run history page failed");
        return response.text();
      })
      .then(function (html) {
        if (!more.isConnected) return;
        var page = new DOMParser().parseFromString(html, "text/html");
        page.querySelectorAll("tbody > tr").forEach(function (row) {
          var id = row.getAttribute("data-run");
          if (id && rows.querySelector('tr[data-run="' + id + '"]')) return;
          rows.appendChild(document.importNode(row, true));
        });
        var next = page.querySelector("[data-history-more]");
        if (next) more.replaceWith(document.importNode(next, true));
        else more.remove();
        watchRuns();
        markScrollers();
      })
      .catch(function () {
        delete link.dataset.loading;
        link.removeAttribute("aria-busy");
      });
  }

  function watchRuns() {
    if (runsObserver) runsObserver.disconnect();
    runsObserver = null;
    var link = document.querySelector("[data-history-more] a[data-fragment]");
    if (!link) return;
    delete link.dataset.loading;
    link.removeAttribute("aria-busy");
    if (!("IntersectionObserver" in window)) return;
    runsObserver = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (entry.isIntersecting) loadMoreRuns(entry.target);
      });
    }, { rootMargin: "0px 0px 600px 0px" });
    runsObserver.observe(link);
  }

  document.addEventListener("click", function (event) {
    var link = event.target.closest && event.target.closest("[data-history-more] a[data-fragment]");
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    loadMoreRuns(link);
  });

  function updateShell() {
    updateButton();
    updateHeader();
    syncLeaderboard();
    markScrollers();
    watchRuns();
    initCodeDialog();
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
  // Header search: as you type, ask /search.json and show the hits grouped by category
  // (models, challenges, players). Arrows move, Enter opens, Escape closes. No search page.
  var searchTimer = 0, searchSeq = 0;
  function searchParts() {
    var input = document.querySelector("#site-header .site-search input[name=q]");
    return input ? { input: input, pop: document.getElementById("search-pop") } : null;
  }
  function closeSearch() {
    var p = searchParts();
    if (!p || !p.pop) return;
    p.pop.classList.remove("open");
    p.input.setAttribute("aria-expanded", "false");
  }
  function renderSearch(p, data) {
    var pop = p.pop;
    pop.textContent = "";
    var n = 0;
    (data.groups || []).forEach(function (g) {
      var group = document.createElement("div");
      group.className = "search-group";
      group.setAttribute("role", "group");
      group.setAttribute("aria-label", g.label);
      var label = document.createElement("div");
      label.className = "search-label";
      label.textContent = g.label;
      if (g.more) {
        var more = document.createElement("span");
        more.textContent = "+" + g.more + " more";
        label.appendChild(more);
      }
      group.appendChild(label);
      g.items.forEach(function (it) {
        var a = document.createElement("a");
        a.className = "search-item" + (g.label === "Models" ? " is-model" : "");
        a.href = it.url;
        a.id = "search-hit-" + n++;
        a.setAttribute("role", "option");
        a.setAttribute("aria-selected", "false");
        var t = document.createElement("span");
        t.className = "search-title";
        t.textContent = it.title;
        a.appendChild(t);
        if (it.sub) {
          var sub = document.createElement("small");
          sub.textContent = it.sub;
          a.appendChild(sub);
        }
        group.appendChild(a);
      });
      pop.appendChild(group);
    });
    if (!n) {
      var empty = document.createElement("div");
      empty.className = "search-empty";
      empty.textContent = "Nothing matches “" + data.q + "”";
      pop.appendChild(empty);
    }
    pop.classList.add("open");
    p.input.setAttribute("aria-expanded", "true");
  }
  function runSearch() {
    var p = searchParts();
    if (!p || !p.pop) return;
    var q = p.input.value.trim();
    var seq = ++searchSeq;
    if (!q) { closeSearch(); return; }
    fetch("/search.json?q=" + encodeURIComponent(q), { credentials: "same-origin" })
      .then(function (r) { if (!r.ok) throw new Error("search"); return r.json(); })
      .then(function (data) { if (seq === searchSeq && p.input.value.trim() === q) renderSearch(p, data); })
      .catch(function () {});
  }
  document.addEventListener("input", function (event) {
    if (!event.target.matches || !event.target.matches(".site-search input[name=q]")) return;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, 120);
  });
  document.addEventListener("focusin", function (event) {
    if (event.target.matches && event.target.matches(".site-search input[name=q]") && event.target.value.trim()) runSearch();
  });
  document.addEventListener("keydown", function (event) {
    var p = searchParts();
    if (!p || event.target !== p.input) return;
    var items = p.pop && p.pop.classList.contains("open") ? Array.prototype.slice.call(p.pop.querySelectorAll(".search-item")) : [];
    var at = items.findIndex(function (a) { return a.getAttribute("aria-selected") === "true"; });
    if (event.key === "Escape") { closeSearch(); return; }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      if (!items.length) return;
      event.preventDefault();
      var next = event.key === "ArrowDown" ? (at + 1) % items.length : (at <= 0 ? items.length - 1 : at - 1);
      items.forEach(function (a, i) { a.setAttribute("aria-selected", i === next ? "true" : "false"); });
      p.input.setAttribute("aria-activedescendant", items[next].id);
      items[next].scrollIntoView({ block: "nearest" });
      return;
    }
    if (event.key === "Enter" && items.length) {
      event.preventDefault();
      var go = items[at >= 0 ? at : 0];
      closeSearch();
      p.input.blur();
      if (window.Turbo) window.Turbo.visit(go.href); else location.href = go.href;
    }
  });
  document.addEventListener("click", function (event) {
    if (event.target.closest && event.target.closest(".search-item")) { closeSearch(); return; }
    if (!event.target.closest || !event.target.closest(".site-search")) closeSearch();
  });
  // Help dialogs (help_dialog.go): a section's "(i) How ... works" link opens its <dialog> as a
  // modal. Esc closes it natively; the close button and a click on the backdrop (which lands on
  // the dialog itself, since its box fills it) close it too, and focus goes back to the link.
  // Without JS, or with a modified click, the link goes to the /about section instead.
  document.addEventListener("click", function (event) {
    if (!event.target.closest) return;
    var trigger = event.target.closest("a[data-help]");
    if (trigger) {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      var dialog = document.getElementById(trigger.getAttribute("data-help"));
      if (!dialog || typeof dialog.showModal !== "function") return;
      event.preventDefault();
      if (!dialog.open) dialog.showModal();
      return;
    }
    var closer = event.target.closest("[data-help-close]");
    if (closer) {
      closer.closest("dialog").close();
      return;
    }
    if (event.target === helpPressed && event.target.matches("dialog.info-dialog[open]")) event.target.close();
  });
  // A backdrop click both starts and ends on the dialog, so a text selection dragged out of the
  // box does not close it.
  var helpPressed = null;
  document.addEventListener("pointerdown", function (event) { helpPressed = event.target; }, true);
  document.addEventListener("close", function (event) {
    var dialog = event.target;
    if (!dialog.matches || !dialog.matches("dialog.info-dialog")) return;
    var trigger = document.querySelector('a[data-help="' + dialog.id + '"]');
    if (trigger) trigger.focus();
  }, true);
  // Never keep an open dialog in Turbo's page snapshot: back would show it inline.
  document.addEventListener("turbo:before-cache", function () {
    document.querySelectorAll("dialog.info-dialog[open]").forEach(function (dialog) { dialog.close(); });
  });

  // Codebase and details dialog (challenge_code.go): the button opens it as a modal, the tabs
  // switch in place, and the address follows with replaceState (?view=details, ?view=code&file=)
  // so it can be shared; closing puts the plain address back. Without JS all of them are links.
  function codeDialogAddress(view, file) {
    var url = new URL(location.href);
    url.searchParams.delete("view");
    url.searchParams.delete("file");
    if (view) url.searchParams.set("view", view);
    if (view === "code" && file) url.searchParams.set("file", file);
    if (url.href !== location.href) history.replaceState(history.state, "", url.href);
  }
  function showCodeTab(dialog, view) {
    dialog.querySelectorAll("[data-code-tab]").forEach(function (tab) {
      if (tab.getAttribute("data-code-tab") === view) tab.setAttribute("aria-current", "page");
      else tab.removeAttribute("aria-current");
    });
    dialog.querySelectorAll("[data-code-panel]").forEach(function (panel) {
      panel.classList.toggle("off", panel.getAttribute("data-code-panel") !== view);
    });
    var shown = dialog.querySelector("[data-code-file]");
    if (location.pathname === dialog.getAttribute("data-path")) codeDialogAddress(view, shown && shown.getAttribute("data-code-file"));
  }
  function openCodeDialog(dialog, view) {
    if (typeof dialog.showModal !== "function") return;
    if (dialog.open && !dialog.matches(":modal")) dialog.close(); // rendered open by the server
    if (!dialog.open) dialog.showModal();
    showCodeTab(dialog, view);
  }
  function initCodeDialog() {
    var dialog = document.getElementById("code-dialog");
    var view = new URL(location.href).searchParams.get("view");
    if (dialog && (view === "details" || view === "code")) openCodeDialog(dialog, view);
  }
  document.addEventListener("click", function (event) {
    if (!event.target.closest) return;
    var link = event.target.closest("a[data-code-open], a[data-code-tab], a[data-code-close], [data-code-files]");
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    var dialog = document.getElementById("code-dialog");
    if (!dialog || typeof dialog.showModal !== "function") return;
    event.preventDefault();
    if (link.hasAttribute("data-code-open")) openCodeDialog(dialog, "details");
    else if (link.hasAttribute("data-code-tab")) showCodeTab(dialog, link.getAttribute("data-code-tab"));
    else if (link.hasAttribute("data-code-close")) dialog.close();
    else link.setAttribute("aria-expanded", link.parentNode.classList.toggle("open") ? "true" : "false");
  });
  document.addEventListener("close", function (event) {
    var dialog = event.target;
    if (dialog.id !== "code-dialog" || dialog.open) return;
    if (location.pathname === dialog.getAttribute("data-path")) codeDialogAddress("", "");
    var button = document.querySelector("a[data-code-open]");
    if (button) button.focus();
  }, true);
  // A file chosen in the tree loads into the frame; the tree itself stays (data-turbo-permanent),
  // so move its mark here, and on a phone fold it away to show the file.
  document.addEventListener("turbo:frame-load", function (event) {
    if (event.target.id !== "challenge-code") return;
    var dialog = event.target.closest("dialog");
    var shown = event.target.querySelector("[data-code-file]");
    if (!dialog || !shown) return;
    var file = shown.getAttribute("data-code-file");
    event.target.querySelectorAll(".code-tree a[data-file]").forEach(function (link) {
      if (link.getAttribute("data-file") === file) link.setAttribute("aria-current", "page");
      else link.removeAttribute("aria-current");
    });
    var side = event.target.querySelector(".code-side.open");
    if (side) {
      side.classList.remove("open");
      side.querySelector("[data-code-files]").setAttribute("aria-expanded", "false");
    }
    var tab = dialog.querySelector('[data-code-tab="code"][aria-current]');
    if (dialog.open && tab && location.pathname === dialog.getAttribute("data-path")) codeDialogAddress("code", file);
  });

  // The leaderboard's size, page and rows-per-page links are loaded ahead (data-turbo-preload), so
  // a click shows the new view at once and Turbo then reads it again behind it. Turbo keeps ten
  // pages; one board has more views than that, and a view dropped would be loaded again.
  document.addEventListener("turbo:load", function () {
    var view = window.Turbo && window.Turbo.session && window.Turbo.session.view;
    if (view && view.snapshotCache && view.snapshotCache.size < 40) view.snapshotCache.size = 40;
  });
  document.addEventListener("turbo:before-visit", closeSearch);
  document.addEventListener("turbo:load", updateShell);
  document.addEventListener("turbo:frame-load", markScrollers);
  document.addEventListener("scroll", function (event) {
    if (event.target.classList && event.target.classList.contains("table-scroll")) markScroller(event.target);
  }, true);
  addEventListener("resize", markScrollers);
  matchMedia("(prefers-color-scheme: light)").addEventListener("change", updateButton);
})();
