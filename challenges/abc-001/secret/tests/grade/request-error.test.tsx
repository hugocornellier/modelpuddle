import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { SettingsPage } from "../src/SettingsPage";

function pendingResponse(): Promise<Response> {
  return new Promise(() => undefined);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("[regression] displays an error when the profile request fails", async () => {
  const fetchMock = vi
    .fn<typeof fetch>()
    .mockRejectedValueOnce(new Error("Service unavailable"))
    .mockImplementation(() => pendingResponse());
  vi.stubGlobal("fetch", fetchMock);

  render(<SettingsPage userId="grade-error" />);

  expect((await screen.findByRole("alert")).textContent).toBe("Could not load profile.");
});
