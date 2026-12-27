import { it } from "vitest";

import { boxAt, expectShortestPush, randomSource } from "./support";

it("pushes overlapping boxes apart by the shortest move, checked on 400 random pairs", () => {
  const random = randomSource(0x5eed04);
  for (let index = 0; index < 400; index++) {
    const bigWidth = 4 + random() * 200;
    const bigHeight = 4 + random() * 200;
    const big = boxAt(random() * 100 - 50, random() * 100 - 50, bigWidth, bigHeight);
    const width = 2 + random() * (random() < 0.5 ? 40 : 200);
    const height = 2 + random() * (random() < 0.5 ? 40 : 200);
    const edges = big.bounds();
    // Centre the second box anywhere from just outside the first box to deep inside it.
    const centreX = edges.left - width / 2 + random() * (bigWidth + width);
    const centreY = edges.bottom - height / 2 + random() * (bigHeight + height);
    const small = boxAt(centreX - width / 2, centreY - height / 2, width, height, "dynamic");
    expectShortestPush(small, big, `pair ${index}`);
    expectShortestPush(big, small, `pair ${index} swapped`);
  }
});
