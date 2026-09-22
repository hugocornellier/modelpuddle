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

it("does not request again when a parent rerenders the same user", async () => {
  const fetchMock = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      response({
        id: "grade-rerender",
        name: "Dorothy Vaughan",
        email: "dorothy@example.test",
      }),
    )
    .mockImplementation(() => pendingResponse());
  vi.stubGlobal("fetch", fetchMock);

  const view = render(<SettingsPage userId="grade-rerender" />);
  await screen.findByText("Dorothy Vaughan");

  view.rerender(<SettingsPage userId="grade-rerender" />);
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30));
  });

  expect(fetchMock).toHaveBeenCalledTimes(1);
});
