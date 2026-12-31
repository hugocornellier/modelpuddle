// The same line protocol as driver.cpp, for a Rust port of the challenge. Maintainer only:
// copy it to examples/ in a copy of the repo with a port applied, build it, and give the
// program to fuzz.py.
use expressions::{Expr, Token, TokenType, convert_to_rpn, parse_tokens, player::Player};
use std::io::{BufRead, Write};

const NAMES: [&str; 8] = ["a", "b", "c", "d", "e", "buff.x_2.up", "floor", "Ceil"];

fn show(tokens: &[Token]) -> String {
    let text: Vec<String> = tokens.iter().map(|t| format!("{:?}'{}'", t.kind, t.label)).collect();
    text.join(" ")
}

fn main() {
    let mut sorted = NAMES;
    sorted.sort();
    let mut out = std::io::BufWriter::new(std::io::stdout().lock());
    for line in std::io::stdin().lock().lines() {
        let line = line.unwrap();
        let [mode, text, script] = line.splitn(3, '\t').collect::<Vec<_>>().try_into().unwrap();
        let tokens = parse_tokens(text);
        let rpn = convert_to_rpn(tokens.clone());
        let is_in = |t: &Token| matches!(t.kind, TokenType::In | TokenType::NotIn);
        write!(out, "{}\t{}\t", show(&tokens), rpn.as_ref().map_or("none".into(), |r| show(r))).unwrap();
        if tokens.iter().any(is_in) {
            writeln!(out, "in\t").unwrap();
            continue;
        }
        let player = Player::new(&NAMES);
        let mut e = match Expr::parse(&player, text, mode == "A") {
            Ok(Some(e)) => e,
            Ok(None) => { writeln!(out, "empty\t").unwrap(); continue }
            Err(error) => { writeln!(out, "{error:?}\t").unwrap(); continue }
        };
        let mut results = Vec::new();
        for step in script.split_whitespace() {
            let var = |name: &str| player.variable(name).unwrap();
            match step {
                "O" | "o" => e.optimize(step == "O"),
                "k" => results.push(if e.is_constant() { "const" } else { "varies" }.to_string()),
                "e" | "E" => {
                    NAMES.iter().for_each(|n| { var(n).take_reads(); });
                    let value = e.eval();
                    let mut text = format!("{}", if value.is_nan() { "NaN".into() } else { format!("{value:?}") });
                    if step == "E" {
                        let reads: Vec<&str> = sorted.iter().flat_map(|n| vec![*n; var(n).take_reads() as usize]).collect();
                        text += &format!("[{}]", reads.join(","));
                    }
                    results.push(text);
                }
                _ => match step.split_once('=') {
                    Some((name, value)) => var(name).set(value.parse().unwrap()),
                    None => var(&step[..step.len() - 1]).set_constant(step.ends_with('!')),
                },
            }
        }
        writeln!(out, "ok\t{}", results.join(" ")).unwrap();
    }
}
