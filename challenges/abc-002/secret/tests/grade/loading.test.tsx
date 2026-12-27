import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("[regression] shows loading until the search completes", async () => {
  const { requests } = start();
  type("g-loading");
  expect(screen.getByRole("status").textContent).toContain("Searching");
  await advance(1000);
  await complete(requests[0], [{ id: "g-loading", title: "Loading Book" }]);
  expect(screen.queryByRole("status")).toBeNull();
});
