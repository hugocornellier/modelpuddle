import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("keeps loading while a newer search is pending after an older response", async () => {
  const { requests } = start();
  type("g-loading-before");
  await advance(1000);
  type("g-loading-after");
  await advance(1000);
  expect(requests).toHaveLength(2);
  expect(screen.getByRole("status").textContent).toContain("Searching");

  await complete(requests[0], [{ id: "g-loading-before", title: "Earlier Book" }]);
  expect(screen.getByRole("status").textContent).toContain("Searching");

  await complete(requests[1], [{ id: "g-loading-after", title: "Current Book" }]);
  expect(screen.queryByRole("status")).toBeNull();
  expect(screen.getByText("Current Book")).toBeTruthy();
});
