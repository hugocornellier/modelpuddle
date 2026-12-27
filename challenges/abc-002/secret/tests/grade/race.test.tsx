import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("keeps the latest results when an older search finishes later", async () => {
  const { requests } = start();
  type("g-old");
  await advance(1000);
  type("g-new");
  await advance(1000);
  expect(requests).toHaveLength(2);
  await complete(requests[1], [{ id: "g-new", title: "New Book" }]);
  await complete(requests[0], [{ id: "g-old", title: "Old Book" }]);
  expect(screen.getByText("New Book")).toBeTruthy();
  expect(screen.queryByText("Old Book")).toBeNull();
});
