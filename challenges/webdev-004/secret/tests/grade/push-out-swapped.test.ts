import { it } from "vitest";

import { pushOut } from "../src/collision/query";
import { vec } from "../src/math/vector";
import { boxAt, expectPush } from "./support";

it("swapping the shapes in pushOut gives the same distance in the opposite direction", () => {
  const platform = boxAt(0, 0, 160, 32);
  const player = boxAt(64, 12, 16, 16, "dynamic");
  expectPush(pushOut(platform, player), vec(0, -1), 20, "platform out of player");

  // A box sticking 6 px out of the right side of a tall pillar.
  const pillar = boxAt(100, 0, 40, 200);
  const crate = boxAt(122, 50, 24, 24, "dynamic");
  expectPush(pushOut(crate, pillar), vec(1, 0), 18, "crate out of pillar");
  expectPush(pushOut(pillar, crate), vec(-1, 0), 18, "pillar out of crate");

  // A ceiling block with a small box poking up into its underside.
  const ceiling = boxAt(-50, 100, 300, 40);
  const head = boxAt(10, 90, 12, 18, "dynamic");
  expectPush(pushOut(head, ceiling), vec(0, -1), 8, "head out of ceiling");
  expectPush(pushOut(ceiling, head), vec(0, 1), 8, "ceiling out of head");
});
