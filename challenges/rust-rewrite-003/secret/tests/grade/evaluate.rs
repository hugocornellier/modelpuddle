// Expected results come from the C++. This file is generated.

use expressions::{Expr, player::Player};

const NAMES: [&str; 8] = ["Ceil", "a", "b", "buff.x_2.up", "c", "d", "e", "floor"];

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
fn arithmetic() {
    plain("a+b", "a=1.5 b=2.25 e", "3.75");
    plain("a-b*c", "a=10 b=3 c=4 e", "-2");
    plain("(a-b)*c", "a=10 b=3 c=4 e", "28");
    plain("a%b%c", "a=100 b=8 c=2.5 e", "5");
    plain("a-b-c", "a=1 b=2 c=3 e", "-4");
    plain("0.1+0.2", "e", "0.30000000000000004");
    plain("1%3", "e", "0.3333333333333333");
}

#[test]
fn division_by_zero() {
    plain("a%b", "a=1 b=0 e a=-1 e b=-0 e a=0 e", "inf -inf inf NaN");
    plain("1%(a%b)", "a=1 b=0 e a=-1 e", "0 -0");
}

#[test]
fn modulus() {
    plain("a%%b", "a=7 b=3 e a=-7 e b=-3 e a=7 e", "1 -1 -1 1");
    plain("a%%b", "a=5.5 b=2 e a=-0.5 e b=0.3 a=1 e", "1.5 -0.5 0.10000000000000003");
    plain("a%%b", "a=-6 b=3 e b=0 e b=inf e a=inf e", "-0 NaN -6 NaN");
}

#[test]
fn floor_ceil_abs() {
    plain("floor(a)", "a=1.5 e a=-1.5 e a=2 e a=-0.5 e", "1 -2 2 -1");
    plain("ceil(a)", "a=1.5 e a=-1.5 e a=0.2 e", "2 -1 1");
    plain("@a", "a=-3.5 e a=3.5 e", "3.5 3.5");
    plain("@(a-b)*2", "a=1 b=4 e", "6");
}

#[test]
fn signed_zero() {
    plain("-a", "a=0 e a=-0 e", "-0 0");
    plain("ceil(a)", "a=-0.5 e", "-0");
    plain("@a", "a=-0 e", "0");
    plain("-0", "e", "-0");
    plain("0-a", "a=0 e", "0");
    plain("a+b", "a=-0 b=-0 e b=0 e", "-0 0");
    plain("-a*b", "a=0 b=5 e", "-0");
}

#[test]
fn max_and_min() {
    plain("a<?b", "a=1 b=2 e a=3 e", "2 3");
    plain("a>?b", "a=1 b=2 e a=3 e", "1 2");
    plain("a<?b>?c", "a=5 b=1 c=3 e c=9 e", "3 5");
    plain("a<?b+c", "a=5 b=3 c=4 e", "7");
}

#[test]
fn max_and_min_of_zeros() {
    plain("a<?b", "a=0 b=-0 e a=-0 b=0 e", "0 -0");
    plain("a>?b", "a=0 b=-0 e a=-0 b=0 e", "0 -0");
}

#[test]
fn max_and_min_of_nan() {
    plain("a<?b", "a=nan b=1 e a=1 b=nan e", "NaN 1");
    plain("a>?b", "a=nan b=1 e a=1 b=nan e", "NaN 1");
}

#[test]
fn comparisons() {
    plain("a<b", "a=1 b=2 e a=2 e a=3 e", "1 0 0");
    plain("a<=b", "a=1 b=2 e a=2 e a=3 e", "1 1 0");
    plain("a>b", "a=1 b=2 e a=2 e a=3 e", "0 0 1");
    plain("a>=b", "a=1 b=2 e a=2 e a=3 e", "0 1 1");
    plain("a=b", "a=1 b=2 e a=2 e a=-0 b=0 e", "0 1 1");
    plain("a!=b", "a=1 b=2 e a=2 e a=-0 b=0 e", "1 0 0");
}

#[test]
fn comparison_chains() {
    plain("a<b<c", "a=5 b=3 c=1 e a=1 e", "1 0");
    plain("a=b=c", "a=2 b=2 c=2 e c=1 e", "0 1");
    plain("a>b!=c", "a=2 b=1 c=1 e c=0 e", "0 1");
}

#[test]
fn comparisons_with_nan() {
    plain("a=b", "a=nan b=nan e", "0");
    plain("a!=b", "a=nan b=nan e", "1");
    plain("a<=b", "a=nan b=1 e", "0");
    plain("a>=b", "a=1 b=nan e", "0");
    plain("!(a<b)", "a=nan b=1 e", "1");
}

#[test]
fn approximate_equality() {
    plain("a~=b", "a=1 b=1.0000000001 e b=1.00000001 e b=1 e a=-1 e b=-1.0000000001 e", "1 0 1 0 1");
    plain("a~=b", "a=1000000000 b=1000000000.5 e b=1000000002 e", "1 0");
    plain("a~!=b", "a=1 b=1.0000000001 e b=1.00000001 e b=1 e", "0 1 0");
    plain("a~=b", "a=0.0000000001 b=0.0000000002 e", "0");
}

#[test]
fn approximate_equality_of_zero() {
    plain("a~=b", "a=0 b=0 e b=-0 e b=0.0000000000001 e", "0 0 0");
    plain("a~!=b", "a=0 b=0 e", "1");
    plain("a~<=b", "a=0 b=0 e", "0");
    plain("a~>=b", "a=0 b=0 e", "0");
}

#[test]
fn approximate_order() {
    plain("a~<b", "a=1 b=1.0000000001 e b=1.1 e b=0.9 e", "0 1 0");
    plain("a~<=b", "a=1 b=0.9999999999 e b=1.1 e b=0.9 e", "1 1 0");
    plain("a~>b", "a=1 b=0.9999999999 e b=0.9 e b=1.1 e", "0 1 0");
    plain("a~>=b", "a=1 b=1.0000000001 e b=0.9 e b=1.1 e", "1 1 0");
}

#[test]
fn approximate_with_infinity_and_nan() {
    plain("a~=b", "a=inf b=inf e b=1 e b=nan e", "0 0 0");
    plain("a~!=b", "a=inf b=inf e b=1 e b=nan e", "1 1 1");
    plain("a~<=b", "a=inf b=inf e a=1 e b=nan e", "0 1 0");
    plain("a~<b", "a=1 b=inf e a=nan e", "1 0");
}

#[test]
fn logical_values() {
    plain("a&&b", "a=5 b=3 e b=0 e a=0 b=3 e", "1 0 0");
    plain("a||b", "a=5 b=3 e a=0 e b=0 e b=-2 e", "1 1 0 1");
    plain("a^^b", "a=5 b=3 e b=0 e a=0 e b=0.5 e", "0 1 0 1");
    plain("!a", "a=0 e a=1 e a=0.5 e a=-1 e a=-0 e", "1 0 0 0 1");
}

#[test]
fn nan_is_true() {
    plain("!a", "a=nan e", "0");
    plain("a&&b", "a=nan b=1 e a=1 b=nan e", "1 1");
    plain("a||b", "a=0 b=nan e", "1");
    plain("a^^b", "a=nan b=0 e b=nan e", "1 0");
}

#[test]
fn short_circuit() {
    plain("a&&b", "a=0 b=1 E a=1 E", "0[a] 1[a,b]");
    plain("a||b", "a=0 b=1 E a=1 E", "1[a,b] 1[a]");
    plain("a&&b||c", "a=0 b=1 c=1 E a=1 E b=0 E", "1[a,c] 1[a,b] 1[a,b,c]");
    plain("a||b&&c", "a=0 b=0 c=1 E b=1 E a=1 E", "0[a,b] 1[a,b,c] 1[a]");
    plain("a&&(b||c)", "a=1 b=1 E b=0 E a=0 E", "1[a,b] 0[a,b,c] 0[a]");
}

#[test]
fn no_short_circuit_elsewhere() {
    plain("a^^b", "a=0 b=0 E a=1 E", "0[a,b] 1[a,b]");
    plain("a*b", "a=0 b=1 E", "0[a,b]");
    plain("a<?b", "a=9 b=1 E", "9[a,b]");
    plain("a+a*a", "a=2 E", "6[a,a,a]");
    plain("!a+b", "a=1 b=1 E", "1[a,b]");
}

#[test]
fn plus_sign() {
    plain("+a", "a=-2 E", "-2[a]");
    plain("a++b", "a=1 b=2 E", "3[a,b]");
    plain("a*+b", "a=3 b=2 E", "6[a,b]");
    plain("+5", "k e", "const 5");
}

#[test]
fn stacked_unary_values() {
    plain("2+--a", "a=5 e", "-7");
    plain("--a", "e", "Tree");
    plain("-!a", "e", "Tree");
    plain("a*!-b", "e", "-0");
    plain("1-!-a", "a=5 e a=0 e", "5 0");
    plain("a-@-b", "a=1 b=5 e", "6");
    plain("!(!a)", "a=5 e a=0 e", "1 0");
}

#[test]
fn unary_and_binary() {
    plain("-a%%b", "a=7 b=4 e", "-3");
    plain("!a=b", "a=0 b=1 e b=0 e", "1 0");
    plain("!(a=b)", "a=0 b=1 e", "1");
    plain("-a<?b", "a=3 b=-5 e", "-3");
    plain("@a-b", "a=-4 b=1 e", "3");
}

#[test]
fn names_floor_and_ceil() {
    plain("floor+1", "floor=2.5 E", "3.5[floor]");
    plain("floor(floor)", "floor=2.5 E", "2[floor]");
    plain("Ceil*2", "Ceil=1.5 E", "3[Ceil]");
    plain("CEIL(Ceil)-Ceil", "Ceil=1.5 E", "0.5[Ceil,Ceil]");
    plain("ceil", "e", "NoExpression");
    plain("FLOOR", "e", "NoExpression");
}

#[test]
fn text_after_unknown_is_ignored() {
    plain("a b", "a=4 e", "4");
    plain("1+2 +3", "e", "3");
    plain("a#zz", "a=4 e", "4");
    plain("a/b", "a=4 b=2 E", "4[a]");
    plain("1é", "e", "1");
    plain("1+/2", "e", "Tree");
    plain("1.2.3", "e", "1.2");
}

#[test]
fn empty_input() {
    plain("", "e", "None");
    analyzed("", "e", "None");
    plain("#", "e", "Tree");
    plain("()", "e", "Tree");
    plain("(())", "e", "Tree");
}

#[test]
fn tree_errors() {
    plain("a+", "e", "Tree");
    plain("*a", "e", "Tree");
    plain("a(b)", "e", "Tree");
    plain("1(2)", "e", "Tree");
    plain("a!b", "e", "Tree");
    plain("!", "e", "Tree");
}

#[test]
fn rpn_errors() {
    plain("(a", "e", "Rpn");
    plain("a)", "e", "Rpn");
    plain("(zz", "e", "Rpn");
    plain("zz)", "e", "Rpn");
    plain("(+", "e", "Rpn");
    plain("floor(a", "e", "Rpn");
    plain("(1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "Rpn");
}

#[test]
fn unknown_names() {
    plain("zz", "e", "NoExpression");
    plain("A", "e", "NoExpression");
    plain("a+buff.x_2", "e", "NoExpression");
    plain("buff.x_2.up+1", "buff.x_2.up=2 e", "3");
    plain("0&&zz", "e", "NoExpression");
    plain("floor(zz)", "e", "NoExpression");
}

#[test]
fn first_error_wins() {
    plain("zz+", "e", "NoExpression");
    plain("*zz", "e", "NoExpression");
    plain("*a+zz", "e", "Tree");
    plain("a*%zz", "e", "Tree");
    plain("zz a", "e", "NoExpression");
    plain("zz*1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "NoExpression");
    plain("1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000*zz", "e", "OutOfRange");
    plain("1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000+", "e", "OutOfRange");
    plain("*a+1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "Tree");
}

#[test]
fn numbers_out_of_range() {
    plain("1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "OutOfRange");
    plain("-1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "OutOfRange");
    plain("a+1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000.5", "e", "OutOfRange");
    plain("0*1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "OutOfRange");
    analyzed("0&&1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "OutOfRange");
    plain("100000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000%100000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000", "e", "1");
}

#[test]
fn number_values() {
    plain("1.", "e", "1");
    plain("007", "e", "7");
    plain("0.1", "e", "0.1");
    plain("-2.50", "e", "-2.5");
    plain("123456789.123456789", "e", "123456789.12345679");
    plain("9007199254740993", "e", "9007199254740992");
}

#[test]
fn constness_without_optimize() {
    plain("5", "k", "const");
    plain("-5", "k", "const");
    plain("-(5)", "k", "varies");
    plain("+5", "k", "const");
    plain("1+2", "k O k e", "varies varies 3");
    plain("a", "k a! k a? k", "varies const varies");
    plain("-a", "a! k O k", "varies varies");
    plain("a&&b", "a! b! O k", "varies");
}
