#!/usr/bin/env python3
"""Exercise Turbo navigation and theme persistence against the opt-in Go test server."""

import sys
import subprocess
import statistics
from pathlib import Path
from selenium import webdriver
from selenium.common.exceptions import WebDriverException
from selenium.webdriver.common.by import By
from selenium.webdriver.chrome.service import Service as ChromeService
from selenium.webdriver.support.ui import WebDriverWait


def active_board(driver, expected):
    return driver.execute_script("return document.querySelector('#leaderboard nav[aria-label=\"Boards\"] a[aria-current=\"page\"]')?.textContent.trim() === arguments[0]", expected)


def measure_navigation(driver, base):
    driver.set_window_size(1280, 900)
    driver.get(base + "/c/abc-001?board=blind")
    driver.set_script_timeout(15)
    partial = []
    for target in ("Informed", "Blind", "Informed", "Blind"):
        elapsed = driver.execute_async_script("""
            const target = arguments[0], done = arguments[arguments.length - 1];
            const frame = document.getElementById('leaderboard');
            const link = [...frame.querySelectorAll('nav[aria-label="Boards"] a')].find(a => a.textContent.trim() === target);
            const start = performance.now();
            const observer = new MutationObserver(() => {
                const active = frame.querySelector('nav[aria-label="Boards"] a[aria-current="page"]');
                if (active && active.textContent.trim() === target) {
                    observer.disconnect();
                    done(performance.now() - start);
                }
            });
            observer.observe(frame, {childList: true, attributes: true, subtree: true});
            link.click();
            setTimeout(() => { observer.disconnect(); done(-1); }, 10000);
        """, target)
        assert elapsed >= 0, "timed partial navigation did not finish"
        partial.append(elapsed)

    full = []
    for target in ("Informed", "Blind", "Informed", "Blind"):
        driver.execute_script("""
            const target = arguments[0];
            const link = [...document.querySelectorAll('#leaderboard nav[aria-label="Boards"] a')].find(a => a.textContent.trim() === target);
            sessionStorage.setItem('mp-benchmark-start', String(performance.timeOrigin + performance.now()));
            link.setAttribute('data-turbo', 'false');
            link.click();
        """, target)
        WebDriverWait(driver, 12).until(lambda d: active_board(d, target))
        elapsed = driver.execute_script("return performance.timeOrigin + performance.getEntriesByType('navigation')[0].domContentLoadedEventEnd - Number(sessionStorage.getItem('mp-benchmark-start'))")
        assert elapsed >= 0, "timed full navigation did not finish"
        full.append(elapsed)
    setting = "live" if base.startswith("https://") else "local"
    print(f"{driver.capabilities['browserName']} {setting} median, partial: {statistics.median(partial):.0f} ms; full: {statistics.median(full):.0f} ms")


def check(name, driver, base, live=False):
    try:
        driver.set_window_size(1280, 900)
        wait = WebDriverWait(driver, 12)
        driver.get(base + "/")
        wait.until(lambda d: d.execute_script("return !!window.Turbo && window.Turbo.session.started"))
        driver.execute_script("window.__navigationMarker = 1")
        driver.execute_script("window.__header = document.getElementById('site-header')")
        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, 'a[href="/c/abc-001"]'))
        wait.until(lambda d: "/c/abc-001" in d.current_url)
        assert driver.execute_script("return window.__navigationMarker") == 1, "page navigation reloaded document"
        assert driver.execute_script("return window.__header === document.getElementById('site-header')"), "header replaced on page navigation"
        assert driver.find_element(By.CSS_SELECTOR, 'turbo-frame#leaderboard a[aria-current="page"]').text == "Blind"
        assert driver.execute_script("return [...document.querySelectorAll('#leaderboard th')].every(el => el.textContent.trim() !== 'Date') && !document.querySelector('#leaderboard .tag.demo')"), "leaderboard still shows date or demo labels"
        assert driver.execute_script("return document.querySelector('#leaderboard table tbody tr td:nth-child(3)')?.querySelectorAll('.token-value, .token-split').length === 3"), "tokens cell should have three lines"

        driver.execute_script("window.__aside = document.querySelector('.challenge-layout aside')")
        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, 'turbo-frame#leaderboard a[href*="board=informed"]'))
        wait.until(lambda d: "board=informed" in d.current_url and active_board(d, "Informed"))
        assert driver.execute_script("return window.__aside === document.querySelector('.challenge-layout aside')"), "sidebar replaced on tab switch"
        assert driver.execute_script("return window.__navigationMarker") == 1, "tab switch reloaded document"
        driver.back()
        wait.until(lambda d: active_board(d, "Blind"))
        driver.forward()
        wait.until(lambda d: active_board(d, "Informed"))

        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, 'turbo-frame#leaderboard a[href^="/r/"]'))
        wait.until(lambda d: "/r/" in d.current_url)
        assert driver.execute_script("return window.__navigationMarker === 1 && window.__header === document.getElementById('site-header')"), "run page reloaded document or header"
        assert driver.execute_script("return !![...document.querySelectorAll('dt')].find(el => el.textContent.trim() === 'Submitted')"), "run page lost submitted date"
        driver.back()
        wait.until(lambda d: len(d.find_elements(By.CSS_SELECTOR, "turbo-frame#leaderboard")) == 1)
        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, 'turbo-frame#leaderboard a[href^="/u/"]'))
        wait.until(lambda d: "/u/" in d.current_url)
        assert driver.execute_script("return window.__navigationMarker === 1 && window.__header === document.getElementById('site-header')"), "profile page reloaded document or header"

        before = driver.execute_script("return getComputedStyle(document.documentElement).colorScheme")
        driver.find_element(By.ID, "theme-toggle").click()
        after = driver.execute_script("return getComputedStyle(document.documentElement).colorScheme")
        assert before != after, "theme button did not change color scheme"
        chosen = driver.execute_script("return document.documentElement.dataset.theme")
        assert chosen in ("light", "dark")
        driver.refresh()
        wait.until(lambda d: d.execute_script("return document.documentElement.dataset.theme") == chosen)
        assert driver.execute_script("return getComputedStyle(document.documentElement).colorScheme") == chosen, "theme choice did not persist"
        if live:
            measure_navigation(driver, base)
            print(name + " live: PASS")
            return
        driver.get(base + "/dev/login?as=alice")
        wait.until(lambda d: len(d.find_elements(By.CSS_SELECTOR, "#site-header .account-menu")) == 1)
        assert driver.find_element(By.ID, "theme-toggle").rect["x"] < driver.find_element(By.CSS_SELECTOR, "#site-header .account-menu").rect["x"], "theme toggle is not left of profile"
        assert driver.execute_script("return document.documentElement.dataset.theme") == chosen, "theme choice was lost on sign-in"
        driver.execute_script("window.__signedHeader = document.getElementById('site-header')")
        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, '#site-header .account-dropdown a[href^="/u/"]'))
        wait.until(lambda d: "/u/" in d.current_url)
        assert driver.execute_script('''return window.__signedHeader === document.getElementById('site-header') && !!document.querySelector('#site-header .account-dropdown a[href^="/u/"][aria-current="page"]')'''), "signed profile navigation lost header or active link"
        driver.execute_script("arguments[0].click()", driver.find_element(By.CSS_SELECTOR, '#site-header .account-dropdown a[href="/settings"]'))
        wait.until(lambda d: "/settings" in d.current_url)
        assert driver.execute_script('''return window.__signedHeader === document.getElementById('site-header') && !!document.querySelector('#site-header .account-dropdown a[href="/settings"][aria-current="page"]')'''), "settings navigation lost header or active link"
        screenshots = Path("bin/codex-tmp")
        screenshots.mkdir(parents=True, exist_ok=True)
        driver.save_screenshot(str(screenshots / (name.lower() + "-theme.png")))
        driver.set_window_size(390, 844)
        driver.get(base + "/c/abc-001?board=informed")
        wait.until(lambda d: active_board(d, "Informed"))
        assert driver.execute_script("return document.documentElement.scrollWidth <= window.innerWidth + 1"), "mobile page overflows horizontally"
        driver.save_screenshot(str(screenshots / (name.lower() + "-mobile.png")))
        measure_navigation(driver, base)
        print(name + ": PASS")
    finally:
        driver.quit()


def main(base):
    live = "--live" in sys.argv[2:]
    chrome = webdriver.ChromeOptions()
    chrome.binary_location = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    chrome.add_argument("--headless=new")
    chrome.add_argument("--no-first-run")
    check("Chrome", webdriver.Chrome(options=chrome, service=ChromeService("bin/codex-tmp/chromedriver-mac-arm64/chromedriver")), base, live)

    firefox = webdriver.FirefoxOptions()
    firefox.binary_location = "/Applications/Firefox.app/Contents/MacOS/firefox"
    firefox.add_argument("-headless")
    check("Firefox", webdriver.Firefox(options=firefox), base, live)

    try:
        safari = webdriver.Safari()
    except WebDriverException as error:
        print("Safari: unavailable for automation (" + str(error).splitlines()[0] + ")")
    else:
        check("Safari", safari, base, live)
    if Path("bin/codex-tmp/playwright/node_modules/playwright").exists():
        subprocess.run(["node", "../ops/review/browser_webkit.cjs", base] + (["--live"] if live else []), check=True)


if __name__ == "__main__":
    main(sys.argv[1])
