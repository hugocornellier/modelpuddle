import { expect, it } from "vitest";

import { screen, start } from "./support";

it("[regression] invites a search without requesting on the empty page", () => {
  const { fetchMock } = start();
  expect(screen.getByText("Enter a search to see books.")).toBeTruthy();
  expect(fetchMock).not.toHaveBeenCalled();
});
