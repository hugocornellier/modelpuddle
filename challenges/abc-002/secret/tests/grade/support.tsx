import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";

import type { Book } from "../src/api";
import { SearchPage } from "../src/SearchPage";

type Request = {
  url: string;
  resolve: (response: Response) => void;
  reject: (reason: unknown) => void;
};

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

export function start() {
  const requests: Request[] = [];
  const fetchMock = vi.fn<typeof fetch>().mockImplementation((input, init) =>
    new Promise<Response>((resolve, reject) => {
      requests.push({ url: String(input), resolve, reject });
      init?.signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")));
    }),
  );
  vi.stubGlobal("fetch", fetchMock);
  render(<SearchPage />);
  return { requests, fetchMock };
}

export function type(query: string) {
  fireEvent.change(screen.getByRole("textbox", { name: "Search books" }), {
    target: { value: query },
  });
}

export async function advance(milliseconds: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(milliseconds);
  });
}

export async function complete(request: Request, books: Book[]) {
  await act(async () => {
    request.resolve({ ok: true, json: async () => books } as Response);
    await Promise.resolve();
  });
}

export { screen };
