import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("does not display an older response while the new search is pending", async () => {
  const { requests } = start();
  type("g-before");
  await advance(1000);
  type("g-after");
  await advance(1000);
  await complete(requests[0], [{ id: "g-before", title: "Before Book" }]);
  expect(screen.queryByText("Before Book")).toBeNull();
  await complete(requests[1], [{ id: "g-after", title: "After Book" }]);
  expect(screen.getByText("After Book")).toBeTruthy();
});
