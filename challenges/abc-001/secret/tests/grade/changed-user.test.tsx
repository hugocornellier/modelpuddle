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

it("requests a changed user once and displays the new profile", async () => {
  const profiles: Record<string, Profile> = {
    "grade-switch-from": {
      id: "grade-switch-from",
      name: "Ada Lovelace",
      email: "ada@example.test",
    },
    "grade-switch-to": {
      id: "grade-switch-to",
      name: "Grace Hopper",
      email: "grace@example.test",
    },
  };
  const served = new Set<string>();
  const fetchMock = vi.fn<typeof fetch>().mockImplementation((input) => {
    const match = String(input).match(/\/api\/users\/([^?]+)/);
    const userId = decodeURIComponent(match?.[1] ?? "");
    if (!profiles[userId] || served.has(userId)) {
      return pendingResponse();
    }
    served.add(userId);
    return Promise.resolve(response(profiles[userId]));
  });
  vi.stubGlobal("fetch", fetchMock);

  const view = render(<SettingsPage userId="grade-switch-from" />);
  await screen.findByText("Ada Lovelace");

  view.rerender(<SettingsPage userId="grade-switch-to" />);
  await screen.findByText("Grace Hopper");
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30));
  });

  expect(screen.getByText("grace@example.test").textContent).toBe("grace@example.test");
  expect(fetchMock).toHaveBeenCalledTimes(2);
});
