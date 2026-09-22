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

it("[regression] shows loading, then the user's name and email", async () => {
  let resolveRequest!: (value: Response) => void;
  const firstRequest = new Promise<Response>((resolve) => {
    resolveRequest = resolve;
  });
  const fetchMock = vi
    .fn<typeof fetch>()
    .mockImplementationOnce(() => firstRequest)
    .mockImplementation(() => pendingResponse());
  vi.stubGlobal("fetch", fetchMock);

  render(<SettingsPage userId="public-loading" />);

  expect(screen.getByRole("status").textContent).toContain("Loading");

  await act(async () => {
    resolveRequest(
      response({
        id: "public-loading",
        name: "Ada Lovelace",
        email: "ada@example.test",
      }),
    );
    await firstRequest;
  });

  expect((await screen.findByText("Ada Lovelace")).textContent).toBe("Ada Lovelace");
  expect(screen.getByText("ada@example.test").textContent).toBe("ada@example.test");
});
