//! The Tavern host's own settings, read from `server.tav` with defaults.

use std::fmt;
use std::time::Duration;

use crate::document::{Document, LookupError};
use crate::error::ConfigError;
use crate::item::{Item, Kind};
use crate::schema::{Problem, Schema};

#[derive(Debug, Clone, PartialEq)]
pub struct HostConfig {
    pub name: String,
    pub port: u16,
    pub max_players: u32,
    pub tick_rate: u32,
    pub idle_kick: Duration,
    pub upload_limit: u64,
    pub motd: Vec<String>,
    pub world: WorldConfig,
    pub mods: Vec<ModConfig>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct WorldConfig {
    pub seed: i64,
    pub maps: Vec<String>,
    pub spawn: SpawnConfig,
}

#[derive(Debug, Clone, PartialEq)]
pub struct SpawnConfig {
    pub x: i64,
    pub y: i64,
    pub safezone_radius: i64,
    pub pvp: bool,
    pub keep_inventory: bool,
}

#[derive(Debug, Clone, PartialEq)]
pub struct ModConfig {
    pub name: String,
    pub enabled: bool,
    pub priority: i64,
}

#[derive(Debug, Clone, PartialEq)]
pub enum LoadError {
    Syntax(ConfigError),
    Invalid(Vec<Problem>),
}

impl fmt::Display for LoadError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            LoadError::Syntax(e) => write!(f, "{}", e),
            LoadError::Invalid(problems) => {
                let lines: Vec<String> = problems.iter().map(|p| p.to_string()).collect();
                write!(f, "{}", lines.join("\n"))
            }
        }
    }
}

impl std::error::Error for LoadError {}

impl From<ConfigError> for LoadError {
    fn from(e: ConfigError) -> Self {
        LoadError::Syntax(e)
    }
}

impl From<LookupError> for LoadError {
    fn from(e: LookupError) -> Self {
        let problem = match e {
            LookupError::BadPath(p) | LookupError::Missing(p) => Problem::Missing(p),
            LookupError::WrongKind { path, expected, found } => Problem::WrongKind { path, expected, found },
        };
        LoadError::Invalid(vec![problem])
    }
}

pub fn schema() -> Schema {
    Schema::new()
        .required("server.name", Kind::Text)
        .optional("server.port", Kind::Int)
        .range(Some(1.0), Some(65535.0))
        .optional("server.max_players", Kind::Int)
        .range(Some(1.0), Some(256.0))
        .optional("server.tick_rate", Kind::Int)
        .range(Some(10.0), Some(128.0))
        .optional("server.idle_kick", Kind::Duration)
        .range(Some(0.0), Some(86_400.0))
        .optional("server.upload_limit", Kind::Size)
        .optional("server.motd", Kind::List)
        .optional("world.seed", Kind::Int)
        .optional("world.maps", Kind::List)
        .optional("world.spawn.x", Kind::Int)
        .optional("world.spawn.y", Kind::Int)
        .range(Some(0.0), Some(255.0))
        .optional("world.spawn.safezone.radius", Kind::Int)
        .range(Some(0.0), Some(512.0))
        .optional("world.spawn.rules.pvp", Kind::Bool)
        .optional("world.spawn.rules.keep_inventory", Kind::Bool)
        .optional("mods", Kind::Section)
}

impl HostConfig {
    pub fn from_document(doc: &Document) -> Result<HostConfig, LoadError> {
        let problems = schema().check(doc);
        if !problems.is_empty() {
            return Err(LoadError::Invalid(problems));
        }
        let spawn = SpawnConfig {
            x: doc.or("world.spawn.x", 0)?,
            y: doc.or("world.spawn.y", 64)?,
            safezone_radius: doc.or("world.spawn.safezone.radius", 0)?,
            pvp: doc.or("world.spawn.rules.pvp", true)?,
            keep_inventory: doc.or("world.spawn.rules.keep_inventory", false)?,
        };
        let world = WorldConfig {
            seed: doc.or("world.seed", 0)?,
            maps: doc.or("world.maps", vec!["harbor".to_string()])?,
            spawn,
        };
        Ok(HostConfig {
            name: doc.require("server.name")?,
            port: doc.or::<i64>("server.port", 27015)? as u16,
            max_players: doc.or::<i64>("server.max_players", 16)? as u32,
            tick_rate: doc.or::<i64>("server.tick_rate", 30)? as u32,
            idle_kick: doc.or("server.idle_kick", Duration::from_secs(600))?,
            upload_limit: doc.size("server.upload_limit").unwrap_or(8 << 20),
            motd: doc.or("server.motd", Vec::new())?,
            world,
            mods: read_mods(doc)?,
        })
    }
}

/// `[mods.NAME]` sections, or `mods.NAME = { ... }` groups, in file order.
fn read_mods(doc: &Document) -> Result<Vec<ModConfig>, LoadError> {
    let Some(section) = doc.section("mods") else { return Ok(Vec::new()) };
    let mut mods = Vec::new();
    for entry in section.entries() {
        let path = format!("mods.{}", crate::printer::key_text(&entry.key));
        if !matches!(entry.item, Item::Section(_)) {
            return Err(LoadError::Invalid(vec![Problem::WrongKind {
                path,
                expected: Kind::Section,
                found: entry.item.kind(),
            }]));
        }
        mods.push(ModConfig {
            name: entry.key.clone(),
            enabled: doc.or(&format!("{}.enabled", path), true)?,
            priority: doc.or(&format!("{}.priority", path), 0)?,
        });
    }
    mods.sort_by_key(|m| -m.priority);
    Ok(mods)
}

pub fn load(text: &str) -> Result<HostConfig, LoadError> {
    let doc = Document::parse(text)?;
    HostConfig::from_document(&doc)
}
