//! `tavern-check FILE [--print | --values]`: checks a host config file.
//!
//! With no option it loads the host settings and prints a summary. `--print`
//! writes the file back in tidy form; `--values` lists every value by path.

use std::process::ExitCode;

use summary::describe;
use tavern_conf::{Document, HostConfig};

mod summary {
    use tavern_conf::HostConfig;

    pub fn describe(config: &HostConfig) -> String {
        let mut lines = vec![
            format!("server   {} on port {}", config.name, config.port),
            format!("players  up to {}, tick rate {}", config.max_players, config.tick_rate),
            format!("world    seed {}, maps {}", config.world.seed, config.world.maps.join(", ")),
            format!(
                "spawn    ({}, {}), safe zone {}, pvp {}, keep inventory {}",
                config.world.spawn.x,
                config.world.spawn.y,
                config.world.spawn.safezone_radius,
                config.world.spawn.pvp,
                config.world.spawn.keep_inventory
            ),
        ];
        for m in &config.mods {
            lines.push(format!("mod      {} (priority {}, {})", m.name, m.priority, if m.enabled { "on" } else { "off" }));
        }
        lines.join("\n")
    }
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let (file, mode) = match args.as_slice() {
        [file] => (file, ""),
        [file, mode] if mode == "--print" || mode == "--values" => (file, mode.as_str()),
        _ => {
            eprintln!("usage: tavern-check FILE [--print | --values]");
            return ExitCode::from(2);
        }
    };
    let text = match std::fs::read_to_string(file) {
        Ok(text) => text,
        Err(e) => {
            eprintln!("{}: {}", file, e);
            return ExitCode::from(2);
        }
    };
    let doc = match Document::parse(&text) {
        Ok(doc) => doc,
        Err(e) => {
            eprintln!("{}: {}", file, e);
            return ExitCode::FAILURE;
        }
    };
    match mode {
        "--print" => print!("{}", doc),
        "--values" => {
            for (path, item) in doc.values() {
                println!("{} = {:?}", path, item);
            }
        }
        _ => match HostConfig::from_document(&doc) {
            Ok(config) => println!("{}", describe(&config)),
            Err(e) => {
                eprintln!("{}: {}", file, e);
                return ExitCode::FAILURE;
            }
        },
    }
    ExitCode::SUCCESS
}
