import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("does not show a late result after the search is cleared", async () => {
  const { requests } = start();
  type("g-clear");
  await advance(1000);
  type("");
  await complete(requests[0], [{ id: "g-clear", title: "Cleared Book" }]);
  expect(screen.getByText("Enter a search to see books.")).toBeTruthy();
  expect(screen.queryByText("Cleared Book")).toBeNull();
});
