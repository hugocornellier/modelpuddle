//! Writes a section tree back out as config text in a tidy layout.
//!
//! Each section is written the way it was defined: header sections get a
//! `[header]` block, dotted sections are written as dotted names inside their
//! parent's block, and inline groups as `{ ... }`. Implied sections get no
//! block of their own. The output reads back to the same tree.

use crate::item::Item;
use crate::parser::bare_key_char;
use crate::section::{Origin, Section};
use crate::strings::quote;
use crate::units::{format_duration, format_size};

pub(crate) fn key_text(key: &str) -> String {
    if !key.is_empty() && key.chars().all(bare_key_char) {
        key.to_string()
    } else {
        quote(key)
    }
}

fn path_text(path: &[&str]) -> String {
    path.iter().map(|k| key_text(k)).collect::<Vec<_>>().join(".")
}

pub(crate) fn render(root: &Section) -> String {
    let mut out = String::new();
    write_values(&mut out, root, &mut Vec::new());
    write_blocks(&mut out, root, &mut Vec::new());
    out
}

/// A section's own values, plus those of the dotted sections under it,
/// as `name = value` lines.
fn write_values<'s>(out: &mut String, section: &'s Section, prefix: &mut Vec<&'s str>) {
    for entry in section.entries() {
        prefix.push(&entry.key);
        match &entry.item {
            Item::Section(child) if child.origin() == Origin::Dotted => write_values(out, child, prefix),
            Item::Section(child) if child.origin() != Origin::Group => {}
            item => {
                out.push_str(&path_text(prefix));
                out.push_str(" = ");
                out.push_str(&inline(item));
                out.push('\n');
            }
        }
        prefix.pop();
    }
}

/// A `[header]` block for every header section under `section`, including
/// those under dotted and implied sections.
fn write_blocks<'s>(out: &mut String, section: &'s Section, path: &mut Vec<&'s str>) {
    for entry in section.entries() {
        let Item::Section(child) = &entry.item else { continue };
        path.push(&entry.key);
        match child.origin() {
            Origin::Group => {}
            Origin::Dotted => write_blocks(out, child, path),
            Origin::Header | Origin::Implied => {
                if child.origin() == Origin::Header || has_values(child) {
                    if !out.is_empty() {
                        out.push('\n');
                    }
                    out.push('[');
                    out.push_str(&path_text(path));
                    out.push_str("]\n");
                    write_values(out, child, &mut Vec::new());
                }
                write_blocks(out, child, path);
            }
        }
        path.pop();
    }
}

fn has_values(section: &Section) -> bool {
    section.entries().iter().any(|e| match &e.item {
        Item::Section(child) => matches!(child.origin(), Origin::Dotted | Origin::Group),
        _ => true,
    })
}

/// One value on one line.
pub(crate) fn inline(item: &Item) -> String {
    match item {
        Item::Text(t) => quote(t),
        Item::Int(n) => n.to_string(),
        Item::Float(x) => format!("{:?}", x),
        Item::Bool(b) => b.to_string(),
        Item::Duration(d) => format_duration(*d),
        Item::Size(s) => format_size(*s),
        Item::List(items) => {
            let parts: Vec<String> = items.iter().map(inline).collect();
            format!("[{}]", parts.join(", "))
        }
        Item::Section(section) => {
            let mut parts = Vec::new();
            group_parts(section, &mut Vec::new(), &mut parts);
            if parts.is_empty() { "{}".to_string() } else { format!("{{ {} }}", parts.join(", ")) }
        }
    }
}

fn group_parts<'s>(section: &'s Section, prefix: &mut Vec<&'s str>, parts: &mut Vec<String>) {
    for entry in section.entries() {
        prefix.push(&entry.key);
        match &entry.item {
            Item::Section(child) if child.origin() == Origin::Dotted => group_parts(child, prefix, parts),
            item => parts.push(format!("{} = {}", path_text(prefix), inline(item))),
        }
        prefix.pop();
    }
}
