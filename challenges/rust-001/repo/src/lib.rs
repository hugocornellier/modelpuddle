//! `tavern-conf` reads the config files of the Tavern dedicated game server
//! host (`server.tav` and friends).
//!
//! The format is line based:
//!
//! ```text
//! # comment
//! [server]                      # a header opens a section
//! name = "Friday night"         # text
//! port = 27015                  # integer
//! idle_kick = 10m               # duration
//! upload_limit = 64MiB          # size
//! motd = ["Welcome", "Be nice"] # list
//!
//! [world]
//! spawn.x = 100                 # a dotted name: the `x` key of section `spawn`
//! spawn.rules = { pvp = off }   # an inline group
//! ```
//!
//! `Document::parse` reads any such file; `host::load` reads the host's own
//! settings from one.

mod builder;
mod cursor;
pub mod document;
pub mod error;
pub mod host;
pub mod item;
mod parser;
mod printer;
mod scalar;
pub mod schema;
pub mod section;
mod strings;
pub mod units;

pub use cursor::Pos;
pub use document::{Document, FromItem, LookupError};
pub use error::{ConfigError, ErrorKind};
pub use host::{HostConfig, LoadError};
pub use item::{Item, Kind};
pub use schema::{Problem, Schema};
pub use section::{Entry, Origin, Section};

/// Reads config text into a document.
pub fn parse(text: &str) -> Result<Document, ConfigError> {
    Document::parse(text)
}
