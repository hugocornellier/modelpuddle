// Hidden tests for rust-001. Each test names the ticket rule it enforces;
// secret/TRACE.md maps them to the exact sentences.

use tavern_conf::{Document, host};

const TICKET: &str = "[server]
name = \"Friday night\"

[world.spawn.safezone]
radius = 12

[world]
seed = 90210
spawn.x = 100
spawn.y = 70
spawn.rules.pvp = off
";

fn parse(text: &str) -> Document {
    match Document::parse(text) {
        Ok(doc) => doc,
        Err(e) => panic!("parse failed: {}\n--- file ---\n{}", e, text),
    }
}

/// The file must be refused, with the error on `line`.
fn rejected_at(text: &str, line: usize) {
    match Document::parse(text) {
        Ok(doc) => panic!("expected an error on line {}, but it parsed as:\n{}--- file ---\n{}", line, doc, text),
        Err(e) => assert_eq!(e.line(), line, "error `{}` is on the wrong line\n--- file ---\n{}", e, text),
    }
}

fn ticket_plus(extra: &str) -> String {
    format!("{}{}", TICKET, extra)
}

// "It should load with world.seed 90210, world.spawn.x 100, world.spawn.y 70,
// world.spawn.rules.pvp off and world.spawn.safezone.radius 12."
#[test]
fn ticket_example_values() {
    let doc = parse(TICKET);
    assert_eq!(doc.text("server.name"), Some("Friday night"));
    assert_eq!(doc.int("world.seed"), Some(90210));
    assert_eq!(doc.int("world.spawn.x"), Some(100));
    assert_eq!(doc.int("world.spawn.y"), Some(70));
    assert_eq!(doc.switch("world.spawn.rules.pvp"), Some(false));
    assert_eq!(doc.int("world.spawn.safezone.radius"), Some(12));
    assert_eq!(doc.values().len(), 6, "values: {:?}", doc.values());
    let config = host::load(TICKET).unwrap_or_else(|e| panic!("host load failed: {}", e));
    assert_eq!(config.world.seed, 90210);
    assert_eq!((config.world.spawn.x, config.world.spawn.y), (100, 70));
    assert!(!config.world.spawn.pvp);
    assert_eq!(config.world.spawn.safezone_radius, 12);
}

// "both orders should give the same config."
#[test]
fn both_orders_give_the_same_config() {
    let header_first = parse(TICKET);
    let dotted_first = parse(
        "[server]\nname = \"Friday night\"\n\n[world]\nseed = 90210\nspawn.x = 100\nspawn.y = 70\nspawn.rules.pvp = off\n\n[world.spawn.safezone]\nradius = 12\n",
    );
    let world_first = parse(
        "[world]\nspawn.rules.pvp = off\nseed = 90210\nspawn.y = 70\nspawn.x = 100\n\n[world.spawn.safezone]\nradius = 12\n\n[server]\nname = \"Friday night\"\n",
    );
    let header_between = parse(
        "[server]\nname = \"Friday night\"\n[world.spawn.safezone]\nradius = 12\n[world]\nspawn.rules.pvp = off\nseed = 90210\nspawn.y = 70\nspawn.x = 100\n",
    );
    assert_eq!(dotted_first.values(), header_first.values());
    assert_eq!(world_first.values(), header_first.values());
    assert_eq!(header_between.values(), header_first.values());
}

// "dotted keys may define it, as in the example" and "Dotted keys like
// spawn.rules.pvp define every section they go through".
#[test]
fn deeper_implied_sections_take_dotted_keys() {
    let doc = parse(
        "[world.spawn.rules.night]\nfog = on\n\n[world]\nspawn.rules.pvp = off\nspawn.x = 3\nspawn.rules.keep_inventory = yes\n",
    );
    assert_eq!(doc.switch("world.spawn.rules.night.fog"), Some(true));
    assert_eq!(doc.switch("world.spawn.rules.pvp"), Some(false));
    assert_eq!(doc.switch("world.spawn.rules.keep_inventory"), Some(true));
    assert_eq!(doc.int("world.spawn.x"), Some(3));
    let top = parse("[a.b.c]\nx = 1\n[a.b.d]\ny = 2\n[a]\nb.z = 3\nb.e.f = 4\n");
    assert_eq!(top.int("a.b.c.x"), Some(1));
    assert_eq!(top.int("a.b.d.y"), Some(2));
    assert_eq!(top.int("a.b.z"), Some(3));
    assert_eq!(top.int("a.b.e.f"), Some(4));
}

// "or its own header may."
#[test]
fn implied_section_takes_its_own_header() {
    let doc = parse("[world.spawn.safezone]\nradius = 12\n\n[world.spawn]\nx = 100\n\n[world]\nseed = 1\n");
    assert_eq!(doc.int("world.spawn.x"), Some(100));
    assert_eq!(doc.int("world.spawn.safezone.radius"), Some(12));
    assert_eq!(doc.int("world.seed"), Some(1));
}

// "A section with its own header can't get keys from dotted keys elsewhere:
// [world.spawn] with "x = 1", then [world] with "spawn.y = 2", is an error."
#[test]
fn header_section_refuses_dotted_keys() {
    rejected_at("[world.spawn]\nx = 1\n[world]\nspawn.y = 2\n", 4);
    rejected_at("[world.spawn.safezone]\nradius = 12\n\n[world]\nseed = 1\nspawn.x = 100\nspawn.safezone.radius = 3\n", 7);
    rejected_at("[world.spawn.safezone]\nradius = 12\n\n[world.spawn]\nx = 1\n\n[world]\nspawn.y = 2\n", 8);
}

// "A section defined by dotted keys can't get its own header later:
// "world.spawn.x = 1" then [world.spawn] is an error"
#[test]
fn dotted_section_refuses_a_later_header() {
    rejected_at("world.spawn.x = 1\n[world.spawn]\n", 2);
    rejected_at("[world]\nspawn.x = 1\nseed = 4\n\n[world.spawn]\ny = 2\n", 5);
    rejected_at("[world]\nspawn.rules.pvp = off\n[world.spawn.rules]\n", 3);
}

// "and so is a [world.spawn] header added after the example above."
#[test]
fn ticket_example_then_spawn_header_is_rejected() {
    rejected_at(&ticket_plus("\n[world.spawn]\nz = 5\n"), 13);
    rejected_at(&ticket_plus("[world.spawn.rules]\nfog = on\n"), 12);
}

// "Dotted keys like spawn.rules.pvp define every section they go through
// (spawn and spawn.rules)." combined with the header rule above.
#[test]
fn dotted_keys_define_every_section_on_their_way() {
    let base = "[world.spawn.rules.night]\nfog = on\n\n[world]\nspawn.rules.pvp = off\n";
    rejected_at(&format!("{}[world.spawn]\n", base), 6);
    rejected_at(&format!("{}[world.spawn.rules]\n", base), 6);
    rejected_at("[a.b.c.d]\n[a]\nb.c.x = 1\n[a.b]\n", 4);
}

// "A header may still open a new section under a section defined by dotted keys"
#[test]
fn header_opens_new_section_under_dotted_one() {
    let doc = parse(&ticket_plus("\n[world.spawn.gates]\nnorth = 3\n\n[world.spawn.rules.night]\nfog = on\n"));
    assert_eq!(doc.int("world.spawn.gates.north"), Some(3));
    assert_eq!(doc.switch("world.spawn.rules.night.fog"), Some(true));
    assert_eq!(doc.switch("world.spawn.rules.pvp"), Some(false));
    assert_eq!(doc.int("world.spawn.safezone.radius"), Some(12));
}

// "An inline group is complete as written: "spawn = { x = 1 }" followed by
// "spawn.y = 2" is an error, at the top level and inside a section."
#[test]
fn inline_group_refuses_dotted_keys_at_top_level() {
    rejected_at("spawn = { x = 1 }\nspawn.y = 2\n", 2);
    rejected_at("world.spawn = { x = 1 }\nworld.spawn.y = 2\n", 2);
    rejected_at("spawn = { rules = { pvp = off } }\nspawn.rules.fog = on\n", 2);
}

#[test]
fn inline_group_refuses_dotted_keys_inside_a_section() {
    rejected_at("[world]\nspawn = { x = 1 }\nspawn.y = 2\n", 3);
    rejected_at("[world]\nspawn = {}\n\nspawn.x = 1\n", 4);
    rejected_at("[world.spawn.safezone]\nradius = 12\n[world]\nspawn.rules = { pvp = off }\nspawn.rules.fog = on\n", 5);
}

// "Setting the same key twice is an error, with dotted keys or without."
#[test]
fn same_key_twice_after_dotted_keys() {
    rejected_at(&ticket_plus("spawn.x = 5\n"), 12);
    rejected_at(&ticket_plus("spawn.rules.pvp = on\n"), 12);
    rejected_at(&ticket_plus("seed = 1\n"), 12);
    rejected_at(&ticket_plus("spawn.safezone = 5\n"), 12);
    rejected_at(&ticket_plus("spawn = 5\n"), 12);
}

// "A header can't add to a group either: [world] with "spawn = { x = 1 }",
// then [world.spawn.gates], is an error."
#[test]
fn inline_group_refuses_headers() {
    rejected_at("[world]\nspawn = { x = 1 }\n\n[world.spawn.gates]\nnorth = 3\n", 4);
    rejected_at("[world]\nspawn = { x = 1 }\n[world.spawn]\n", 3);
    rejected_at("spawn = { rules = {} }\n[spawn.rules.night]\n", 2);
}

// Pairs that differ in one place: the first must load, the second must be
// refused on the given line ("Each section is defined once").
#[test]
fn valid_and_invalid_pairs() {
    let pairs: [(&str, &str, usize); 5] = [
        ("[a.b.c]\n[a]\nb.x = 1\n", "[a.b]\n[a]\nb.x = 1\n", 3),
        ("[a]\nb.x = 1\n[a.b.c]\n", "[a]\nb.x = 1\n[a.b]\n", 3),
        ("[a.b.c]\n[a]\nb.x = 1\n[a.b.d]\n", "[a.b.c]\n[a]\nb.x = 1\n[a.b]\n", 4),
        ("[a.b.c]\n[a]\nb.x = 1\nb.y = 2\n", "[a.b.c]\n[a]\nb.x = 1\nb.x = 2\n", 4),
        ("[a.b.c]\n[a]\nb.d = { e = 1 }\n", "[a.b.c]\n[a]\nb.d = { e = 1 }\nb.d.f = 2\n", 4),
    ];
    for (good, bad, line) in pairs {
        parse(good);
        rejected_at(bad, line);
    }
}
