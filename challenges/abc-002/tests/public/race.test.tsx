import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("keeps the latest results when an older search finishes later", async () => {
  const { requests } = start();
  type("p-old");
  await advance(1000);
  type("p-new");
  await advance(1000);
  expect(requests).toHaveLength(2);
  await complete(requests[1], [{ id: "p-new", title: "New Book" }]);
  await complete(requests[0], [{ id: "p-old", title: "Old Book" }]);
  expect(screen.getByText("New Book")).toBeTruthy();
  expect(screen.queryByText("Old Book")).toBeNull();
});
