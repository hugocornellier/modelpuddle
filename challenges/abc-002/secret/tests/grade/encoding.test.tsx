import { expect, it } from "vitest";

import { advance, start, type } from "./support";

it("[regression] encodes the search text in the request", async () => {
  const { requests } = start();
  type("g-space & sea");
  await advance(1000);
  expect(requests.map((request) => request.url)).toEqual([
    "/api/books?q=g-space%20%26%20sea",
  ]);
});
