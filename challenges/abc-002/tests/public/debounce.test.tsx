import { expect, it } from "vitest";

import { advance, start, type } from "./support";

it("requests once for the settled search", async () => {
  const { requests } = start();
  type("p-c");
  type("p-ca");
  type("p-cat");
  await advance(1000);
  expect(requests.map((request) => request.url)).toEqual(["/api/books?q=p-cat"]);
});
