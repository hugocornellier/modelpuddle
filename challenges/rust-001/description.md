A config that defines a sub-section by header first, then adds dotted keys to its parent, is rejected as a duplicate.

This server.tav is refused by tavern-check and by the host at start-up:

    [server]
    name = "Friday night"

    [world.spawn.safezone]
    radius = 12

    [world]
    seed = 90210
    spawn.x = 100
    spawn.y = 70
    spawn.rules.pvp = off

tavern-check prints:

    server.tav: line 9, column 1: duplicate key "spawn"

Nothing is set twice here. It should load with world.seed 90210,
world.spawn.x 100, world.spawn.y 70, world.spawn.rules.pvp off and
world.spawn.safezone.radius 12. Writing the dotted keys first and the
[world.spawn.safezone] header after them already works; both orders should
give the same config.

The rules we rely on must still hold, and each error must name the line that
breaks the rule:

- Each section is defined once: by its own header, by dotted keys, or as an
  inline group "{ ... }". Dotted keys like spawn.rules.pvp define every
  section they go through (spawn and spawn.rules).
- A section that only exists because a deeper header named it (like
  world.spawn above, before line 9) is not defined yet, so dotted keys may
  define it, as in the example, or its own header may.
- A section with its own header can't get keys from dotted keys elsewhere:
  [world.spawn] with "x = 1", then [world] with "spawn.y = 2", is an
  error.
- A section defined by dotted keys can't get its own header later:
  "world.spawn.x = 1" then [world.spawn] is an error, and so is a
  [world.spawn] header added after the example above.
- A header may still open a new section under a section defined by dotted
  keys, like [world.spawn.safezone] in the other order.
- An inline group is complete as written: "spawn = { x = 1 }" followed by
  "spawn.y = 2" is an error, at the top level and inside a section. A header
  can't add to a group either: [world] with "spawn = { x = 1 }", then
  [world.spawn.gates], is an error.
- Setting the same key twice is an error, with dotted keys or without.
