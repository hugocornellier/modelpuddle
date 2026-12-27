import { it } from "vitest";

import { pushOut } from "../src/collision/query";
import { vec } from "../src/math/vector";
import { boxAt, expectPush } from "./support";

it("pushOut moves the sunk player 20 px straight up out of the platform", () => {
  const platform = boxAt(0, 0, 160, 32);
  const player = boxAt(64, 12, 16, 16, "dynamic");
  expectPush(pushOut(player, platform), vec(0, 1), 20, "player out of platform");
});
