#!/usr/bin/env python3
"""Phone check of the score cells: run by TestBrowserPhoneScores against its Go test server."""

import os
import sys
from selenium import webdriver
from selenium.webdriver.chrome.service import Service as ChromeService


def main(base, driver_path=""):
    options = webdriver.ChromeOptions()
    options.binary_location = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    options.add_argument("--headless=new")
    options.add_argument("--no-first-run")
    # With no driver path, Selenium Manager fetches the chromedriver matching the installed Chrome.
    driver = webdriver.Chrome(options=options, service=ChromeService(driver_path) if driver_path else None)
    try:
        driver.set_window_size(390, 844)
        for path in ("/", "/bench", "/model/weak"):
            driver.get(base + path)
            assert driver.execute_script("return document.documentElement.scrollWidth <= window.innerWidth + 1"), path + ": the page overflows sideways"
            # Every interval and rank range stays inside its own Score cell, on one line.
            bad = driver.execute_script("""
                return [...document.querySelectorAll('.table-scroll .score-interval, .table-scroll .rank-range')].filter(el => {
                    const cell = el.closest('td').getBoundingClientRect(), r = el.getBoundingClientRect();
                    return r.left < cell.left - 1 || r.right > cell.right + 1 || r.height > 2 * parseFloat(getComputedStyle(el).fontSize);
                }).map(el => el.textContent)""")
            assert not bad, path + ": score lines leave their cell: " + ", ".join(bad)
            # A long model name stays inside its column instead of running over the score.
            long = driver.execute_script("""
                return [...document.querySelectorAll('.table-scroll td.model-name .model-line')].filter(l =>
                    l.getBoundingClientRect().right > l.closest('td').getBoundingClientRect().right + 1).map(l => l.textContent)""")
            assert not long, path + ": model names leave their column: " + ", ".join(long)
            # Shared places show "=N" in the first column, which stays in view.
            tied = driver.execute_script("""
                const marks = [...document.querySelectorAll('.table-scroll td:first-child .tie-place')];
                return marks.length && marks.every(el => el.textContent.startsWith('=') && el.getBoundingClientRect().left >= 0 && el.getBoundingClientRect().right <= window.innerWidth)""")
            assert tied, path + ": shared places lack their marks"
        if os.environ.get("PUDDLE_SHOTS"):
            # Screenshots of each page at phone and desktop width, tall enough to show its board.
            for width, height in ((390, 2400), (1280, 2000)):
                driver.set_window_size(width, height)
                for path in ("/", "/bench", "/model/weak"):
                    driver.get(base + path)
                    driver.save_screenshot(os.path.join(os.environ["PUDDLE_SHOTS"], f"{width}{path.replace('/', '-')}.png"))
        print("phone scores: PASS")
    finally:
        driver.quit()


if __name__ == "__main__":
    main(*sys.argv[1:3])
