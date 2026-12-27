import { expect, it } from "vitest";

import { advance, start, type } from "./support";

it("requests once for the settled search", async () => {
  const { requests } = start();
  type("g-c");
  type("g-ca");
  type("g-cat");
  await advance(1000);
  expect(requests.map((request) => request.url)).toEqual(["/api/books?q=g-cat"]);
});
