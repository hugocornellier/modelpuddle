import { cleanup, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { SettingsPage } from "../src/SettingsPage";

function pendingResponse(): Promise<Response> {
  return new Promise(() => undefined);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("[regression] requests the profile for the supplied user", async () => {
  const fetchMock = vi.fn<typeof fetch>().mockImplementation(() => pendingResponse());
  vi.stubGlobal("fetch", fetchMock);

  render(<SettingsPage userId="public-target" />);

  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled());
  expect(String(fetchMock.mock.calls[0][0])).toMatch(/^\/api\/users\/public-target\?/);
});
