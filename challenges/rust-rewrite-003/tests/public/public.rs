// Expected results come from the C++. This file is generated.

use expressions::{Expr, Token, convert_to_rpn, parse_tokens, player::Player};

const NAMES: [&str; 8] = ["Ceil", "a", "b", "buff.x_2.up", "c", "d", "e", "floor"];

/// Tokens as `Type'label'`, separated by spaces.
fn show(tokens: &[Token]) -> String {
    let text: Vec<String> = tokens.iter().map(|t| format!("{:?}'{}'", t.kind, t.label)).collect();
    text.join(" ")
}

#[track_caller]
fn lex(text: &str, want: &str) {
    assert_eq!(show(&parse_tokens(text)), want, "tokens of {text:?}");
}

#[track_caller]
fn rpn(text: &str, want: &str) {
    let got = convert_to_rpn(parse_tokens(text)).map_or("None".to_string(), |t| show(&t));
    assert_eq!(got, want, "postfix order of {text:?}");
}

/// Parses `text`, runs the steps of `script` and compares what they print:
///   x=3  set a variable    x!  make it constant    x?  make it variable again
///   e    eval              E   eval, then the variables read, one entry per read
///   k    is_constant       O   optimize(true)      o   optimize(false)
#[track_caller]
fn check(optimize: bool, text: &str, script: &str, want: &str) {
    let player = Player::new(&NAMES);
    let var = |name: &str| player.variable(name).unwrap();
    let mut out = Vec::new();
    match Expr::parse(&player, text, optimize) {
        Err(error) => out.push(format!("{error:?}")),
        Ok(None) => out.push("None".to_string()),
        Ok(Some(mut expr)) => {
            for step in script.split_whitespace() {
                match step {
                    "O" | "o" => expr.optimize(step == "O"),
                    "k" => out.push(if expr.is_constant() { "const" } else { "varies" }.to_string()),
                    "e" | "E" => {
                        NAMES.iter().for_each(|n| _ = var(n).take_reads());
                        let mut result = expr.eval().to_string();
                        if step == "E" {
                            let reads = NAMES.iter().flat_map(|n| vec![*n; var(n).take_reads() as usize]);
                            result += &format!("[{}]", reads.collect::<Vec<_>>().join(","));
                        }
                        out.push(result);
                    }
                    _ => match step.split_once('=') {
                        Some((name, value)) => var(name).set(value.parse().unwrap()),
                        None => var(&step[..step.len() - 1]).set_constant(step.ends_with('!')),
                    },
                }
            }
        }
    }
    assert_eq!(out.join(" "), want, "{text:?} (optimize: {optimize}) with {script:?}");
}

#[track_caller]
fn plain(text: &str, script: &str, want: &str) {
    check(false, text, script, want);
}

#[track_caller]
fn analyzed(text: &str, script: &str, want: &str) {
    check(true, text, script, want);
}

#[test]
fn tokens() {
    lex("a+10*(b.up-3)", "Str'a' Add'+' Num'10' Mult'*' LPar'(' Str'b.up' Sub'-' Num'3' RPar')'");
    lex("a&&!b|c<=2.5", "Str'a' And'&&' Not'!' Str'b' Or'|' Str'c' LtEq'<=' Num'2.5'");
}

#[test]
fn postfix_order() {
    rpn("a+b*c", "Str'a' Str'b' Str'c' Mult'*' Add'+'");
    rpn("(a+b)*c", "Str'a' Str'b' Add'+' Str'c' Mult'*'");
    rpn("a&b|c=1", "Str'a' Str'b' And'&' Str'c' Num'1' Eq'=' Or'|'");
}

#[test]
fn values() {
    plain("1+2*a", "a=3 e", "7");
    plain("(a-1)%4", "a=3 e", "0.5");
    plain("a>=2&b<5", "a=2 b=7 e b=1 e", "0 1");
}

#[test]
fn short_circuit() {
    plain("a&&b", "a=0 b=1 E a=1 E", "0[a] 1[a,b]");
}

#[test]
fn errors() {
    plain("(a", "e", "Rpn");
    plain("a+", "e", "Tree");
    plain("nosuch", "e", "NoExpression");
}

#[test]
fn optimize_folds_constants() {
    analyzed("1+2", "k e O k e", "varies 3 const 3");
    analyzed("a*(2+3)", "a=4 O k E", "varies 20[a]");
}
