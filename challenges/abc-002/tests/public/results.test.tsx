import { expect, it } from "vitest";

import { advance, complete, screen, start, type } from "./support";

it("[regression] displays the books returned for one search", async () => {
  const { requests } = start();
  type("p-orbit");
  await advance(1000);
  await complete(requests[0], [{ id: "p-1", title: "Orbit Atlas" }]);
  expect(screen.getByText("Orbit Atlas")).toBeTruthy();
});
