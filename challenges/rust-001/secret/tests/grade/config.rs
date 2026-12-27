use std::time::Duration;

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

fn error_line(text: &str) -> usize {
    match Document::parse(text) {
        Ok(doc) => panic!("expected an error, but it parsed as:\n{}--- file ---\n{}", doc, text),
        Err(e) => e.line(),
    }
}

#[test]
fn ticket_example_loads() {
    let doc = parse(TICKET);
    assert_eq!(doc.int("world.seed"), Some(90210));
    assert_eq!(doc.int("world.spawn.x"), Some(100));
    assert_eq!(doc.int("world.spawn.safezone.radius"), Some(12));
}

#[test]
fn dotted_keys_then_sub_section_header() {
    let doc = parse(
        "[world]\nseed = 90210\nspawn.x = 100\nspawn.rules.pvp = off\n\n[world.spawn.safezone]\nradius = 12\n",
    );
    assert_eq!(doc.int("world.spawn.x"), Some(100));
    assert_eq!(doc.switch("world.spawn.rules.pvp"), Some(false));
    assert_eq!(doc.int("world.spawn.safezone.radius"), Some(12));
}

#[test]
fn same_key_twice_is_rejected() {
    assert_eq!(error_line("[server]\nname = \"a\"\nport = 1\nname = \"b\"\n"), 4);
}

#[test]
fn header_twice_is_rejected() {
    assert_eq!(error_line("[world]\nseed = 1\n\n[world]\nspawn.x = 2\n"), 4);
}

#[test]
fn values_of_every_kind() {
    let doc = parse(
        "[server]\nname = 'Tavern #2'\nidle_kick = 1h30m\nupload_limit = 64MiB\nmotd = [\"hi\", \"be nice\",]\nratio = 0.75\n",
    );
    assert_eq!(doc.text("server.name"), Some("Tavern #2"));
    assert_eq!(doc.duration("server.idle_kick"), Some(Duration::from_secs(5400)));
    assert_eq!(doc.size("server.upload_limit"), Some(64 * 1024 * 1024));
    assert_eq!(doc.list("server.motd").map(|l| l.len()), Some(2));
    assert_eq!(doc.float("server.ratio"), Some(0.75));
}

#[test]
fn host_settings_with_defaults() {
    let config = host::load("[server]\nname = \"Friday night\"\nport = 27016\n\n[world]\nspawn = { x = 5, rules = { pvp = no } }\n")
        .unwrap_or_else(|e| panic!("load failed: {}", e));
    assert_eq!(config.name, "Friday night");
    assert_eq!(config.port, 27016);
    assert_eq!(config.max_players, 16);
    assert_eq!(config.world.spawn.x, 5);
    assert_eq!(config.world.spawn.y, 64);
    assert!(!config.world.spawn.pvp);
}
