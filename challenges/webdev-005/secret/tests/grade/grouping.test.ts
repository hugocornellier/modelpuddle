import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("[regression] undoes consecutive typing as one step, and typing after a click or a pause as a new one", () => {
  const { session, type, keys, wait } = openNote("Shopping");
  session.click(8);
  type(" list");
  session.click(0);
  type("My ");
  wait(5_000);
  type("big ");
  expect(session.text).toBe("My big Shopping list");

  keys("Mod-z");
  expect(session.text).toBe("My Shopping list");
  expect(carets(session)).toEqual([3]);

  keys("Mod-z");
  expect(session.text).toBe("Shopping list");
  expect(carets(session)).toEqual([0]);

  keys("Mod-z");
  expect(session.text).toBe("Shopping");
  expect(carets(session)).toEqual([8]);

  expect(session.undo()).toBe(false);
  expect(session.text).toBe("Shopping");
});
