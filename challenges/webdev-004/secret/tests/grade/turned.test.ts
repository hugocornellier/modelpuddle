import { it } from "vitest";

import { pushOut } from "../src/collision/query";
import { Body } from "../src/dynamics/body";
import { polygon } from "../src/geometry/shapes";
import { vec } from "../src/math/vector";
import { boxAt, expectPush, expectShortestPush, outline, turnedBoxCorners } from "./support";

it("pushes turned shapes out by the shortest move, whichever shape is first", () => {
  // A 20 by 20 square turned 45 degrees, its centre at (80, 20): its bottom corner is
  // 12 + 10 * sqrt(2) below the top of the platform, and lifting it that far frees it.
  const platform = boxAt(0, 0, 160, 32);
  const diamond = outline(turnedBoxCorners(vec(80, 20), 20, 20, Math.PI / 4));
  const lift = 12 + 10 * Math.SQRT2;
  expectPush(pushOut(diamond, platform), vec(0, 1), lift, "turned square out of platform");
  expectPush(pushOut(platform, diamond), vec(0, -1), lift, "platform off turned square");

  // A 200 by 40 ramp turned 30 degrees about (300, 100), and a 10 by 10 box turned with it,
  // sunk so that its bottom is 13 below the ramp's top face, measured across the ramp.
  const angle = Math.PI / 6;
  const across = vec(-Math.sin(angle), Math.cos(angle));
  const along = vec(Math.cos(angle), Math.sin(angle));
  const ramp = outline(turnedBoxCorners(vec(300, 100), 200, 40, angle));
  const centre = vec(300 + 10 * along.x + 12 * across.x, 100 + 10 * along.y + 12 * across.y);
  const crate = outline(turnedBoxCorners(centre, 10, 10, angle));
  expectPush(pushOut(crate, ramp), across, 13, "box out of ramp");
  expectPush(pushOut(ramp, crate), vec(-across.x, -across.y), 13, "ramp off box");

  // A triangle body turned by its own angle, sunk into the ground.
  const ground = boxAt(-100, -40, 400, 40);
  const wedge = new Body({
    shape: polygon([vec(-12, -9), vec(12, -9), vec(0, 15)]),
    position: vec(30, -6),
    angle: 2.2,
  });
  expectShortestPush(wedge, ground, "turned wedge out of ground");
  expectShortestPush(ground, wedge, "ground off turned wedge");
});
