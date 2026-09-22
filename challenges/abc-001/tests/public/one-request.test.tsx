import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import type { Profile } from "../src/api";
import { SettingsPage } from "../src/SettingsPage";

function response(profile: Profile): Response {
  return { ok: true, status: 200, json: async () => profile } as Response;
}

function pendingResponse(): Promise<Response> {
  return new Promise(() => undefined);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("makes exactly one request after the page settles", async () => {
  const fetchMock = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      response({
        id: "public-once",
        name: "Katherine Johnson",
        email: "katherine@example.test",
      }),
    )
    .mockImplementation(() => pendingResponse());
  vi.stubGlobal("fetch", fetchMock);

  render(<SettingsPage userId="public-once" />);

  await screen.findByText("Katherine Johnson");
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30));
  });

  expect(fetchMock).toHaveBeenCalledTimes(1);
});
