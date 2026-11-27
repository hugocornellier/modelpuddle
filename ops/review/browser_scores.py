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
            # Tied rows carry the bar and "=" place in the first column, which stays in view.
            tied = driver.execute_script("""
                const rows = [...document.querySelectorAll('.table-scroll tr.tied')];
                return rows.length && rows.every(tr => getComputedStyle(tr.cells[0]).boxShadow !== 'none' && tr.cells[0].textContent.startsWith('='))""")
            assert tied, path + ": tied rows lack their marks"
            if os.environ.get("PUDDLE_SHOTS"):
                driver.save_screenshot(os.path.join(os.environ["PUDDLE_SHOTS"], "phone" + path.replace("/", "-") + ".png"))
        print("phone scores: PASS")
    finally:
        driver.quit()


if __name__ == "__main__":
    main(*sys.argv[1:3])
