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
fn analyzed(text: &str, script: &str, want: &str) {
    check(true, text, script, want);
}

#[test]
fn both_sides_are_read() {
    analyzed("a&&b", "a=0 b=1 E a=1 E", "0[a,b] 1[a,b]");
    analyzed("a||b", "a=1 b=0 E a=0 E", "1[a,b] 0[a,b]");
    analyzed("a^^b", "a=1 b=1 E", "0[a,b]");
    analyzed("a&&b||c&&d", "a=0 c=0 E", "0[a,b,c,d]");
    analyzed("a&&b", "a=5 b=3 e b=nan e", "1 1");
}

#[test]
fn constant_arithmetic() {
    analyzed("1+2*3", "k O k e", "varies const 7");
    analyzed("(7-1)%4", "k o k e", "varies const 1.5");
    analyzed("7%%4<?2", "O k e", "const 3");
    analyzed("1~=1", "O k e", "const 1");
    analyzed("floor(2.5)+ceil(2.5)", "O k e", "const 5");
    analyzed("-(5)", "k O k e", "varies const -5");
    analyzed("!(5)", "O k e", "const 0");
}

#[test]
fn constant_variables() {
    analyzed("a+b", "a=1 b=2 a! O k E b! O k E", "varies 3[b] const 3[]");
    analyzed("-a", "a=3 O k a! k O k E", "varies varies const -3[]");
    analyzed("!a", "a=3 a! o k E", "const 0[]");
    analyzed("@(a-b)", "a=1 b=4 a! b! O k E", "const 3[]");
}

#[test]
fn values_are_captured() {
    analyzed("a+b", "a=1 b=2 a! O a=100 E b=5 E", "3[b] 6[b]");
    analyzed("b-a", "a=1 b=2 a! O a=100 E", "1[b]");
    analyzed("-a", "a=3 a! O a=4 E a? E k", "-3[] -3[] const");
    analyzed("a&&b", "a=1 b=1 a! O a=0 E", "1[b]");
}

#[test]
fn one_constant_side() {
    analyzed("a-5", "a=7 O k E a=8 E", "varies 2[a] 3[a]");
    analyzed("5-a", "a=7 O k E a=8 E", "varies -2[a] -3[a]");
    analyzed("a%%5", "a=7 o E", "2[a]");
    analyzed("5%%a", "a=7 o E", "5[a]");
    analyzed("a<5", "a=7 o E a=1 E", "0[a] 1[a]");
    analyzed("5<?a", "a=7 o E a=nan E", "7[a] 5[a]");
    analyzed("a<?5", "a=7 o E a=nan E", "7[a] NaN[a]");
    analyzed("a%0", "a=7 o E", "inf[a]");
}

#[test]
fn constant_and() {
    analyzed("a&&0", "k O k E", "varies const 0[]");
    analyzed("0&&a", "O k E", "const 0[]");
    analyzed("a&&5", "a=3 O k E a=0 E", "varies 1[a] 0[a]");
    analyzed("5&&a", "a=3 O k E a=0 E", "varies 1[a] 0[a]");
    analyzed("5&&3", "O k E", "const 1[]");
    analyzed("a&&-0", "O k E", "const 0[]");
}

#[test]
fn constant_or() {
    analyzed("a||5", "k O k E", "varies const 1[]");
    analyzed("5||a", "O k E", "const 1[]");
    analyzed("a||0", "a=3 O k E a=0 E", "varies 1[a] 0[a]");
    analyzed("0||a", "a=3 O k E a=0 E", "varies 1[a] 0[a]");
    analyzed("0||0", "O k E", "const 0[]");
    analyzed("0||5", "O k E", "const 1[]");
}

#[test]
fn xor_with_true() {
    analyzed("a^^5", "a=3 E O k E a=0 E", "0[a] varies 0[a] 1[a]");
    analyzed("5^^a", "a=3 E O k E a=0 E", "0[a] varies 0[a] 1[a]");
    analyzed("5^^3", "O k E", "const 0[]");
    analyzed("5^^0", "O k E", "const 1[]");
}

#[test]
fn xor_with_false() {
    analyzed("a^^0", "a=3 E O k E a=0 E", "1[a] varies 3[a] 0[a]");
    analyzed("0^^a", "a=3 E O k E a=0.5 E", "1[a] varies 3[a] 0.5[a]");
    analyzed("0^^0", "O k E", "const 0[]");
    analyzed("(a^^0)+1", "a=3 E O E", "2[a] 4[a]");
    analyzed("0^^a", "a=7 O a! k", "const");
    analyzed("(a^^0)&&b", "a=3 b=2 O E", "1[a,b]");
}

#[test]
fn constant_nan() {
    analyzed("a&&b", "a=nan b=1 a! O k E", "varies 1[b]");
    analyzed("a||b", "a=nan b=0 a! O k E", "const 1[]");
    analyzed("a^^b", "a=nan b=0 a! O k E b=1 E", "varies 1[b] 0[b]");
    analyzed("!a", "a=nan a! O k E", "const 0[]");
}

#[test]
fn and_puts_the_false_term_first() {
    analyzed("a&&b", "a=1 b=0 e o E", "0 0[b]");
    analyzed("a&&b", "a=0 b=1 e o E a=1 b=0 E", "0 0[a] 0[a,b]");
    analyzed("a&&b", "a=1 b=1 e e b=0 e o E", "1 1 0 0[b]");
    analyzed("a&&b", "a=0 b=0 e a=1 e e o E", "0 0 0 0[b]");
}

#[test]
fn or_puts_the_true_term_first() {
    analyzed("a||b", "a=0 b=1 e o E", "1 1[b]");
    analyzed("a||b", "a=1 b=0 e o E a=0 b=1 E", "1 1[a] 1[a,b]");
    analyzed("a||b", "a=0 b=0 e e b=1 e o E", "0 0 1 1[b]");
}

#[test]
fn equal_counts_keep_the_order() {
    analyzed("a&&b", "o a=0 b=0 E", "0[a]");
    analyzed("a&&b", "a=0 b=0 e e o E", "0 0 0[a]");
    analyzed("a||b", "a=1 b=1 e e o E", "1 1 1[a]");
    analyzed("a&&b", "a=1 b=1 e o b=0 E", "1 0[a,b]");
    analyzed("a||b", "a=0 b=0 e o b=1 E", "0 1[a,b]");
    analyzed("a&&b", "a=0 b=1 e a=1 b=0 e o E a=0 E", "0 0 0[a,b] 0[a]");
}

#[test]
fn counts_are_not_ratios_of_results() {
    analyzed("a||b", "a=0 b=0 e e e b=1 e a=1 b=0 e e o a=1 b=1 E", "0 0 0 1 1 1 1[a]");
    analyzed("a&&b", "a=1 b=1 e e e b=0 e a=0 b=1 e e o b=0 E", "1 1 1 0 0 0 0[a]");
    analyzed("a||b", "a=nan b=0 e o b=1 E", "1 1[a]");
    analyzed("a||b", "a=0 b=nan e o a=1 E", "1 1[b]");
}

#[test]
fn xor_keeps_the_order() {
    analyzed("a^^b^^c", "a=1 b=0 c=0 e o E c=1 E", "1 1[a,b,c] 0[a,b,c]");
    analyzed("(a^^b)&&c", "a=1 b=1 c=1 e e o E", "0 0 0[a,b]");
    analyzed("(a^^b)||c", "a=1 b=1 c=1 e o E c=0 E", "1 1[c] 0[a,b,c]");
}

#[test]
fn and_chain_of_three() {
    analyzed("a&&b&&c", "a=1 b=1 c=1 o E b=0 E c=0 E a=0 E", "1[a,b,c] 0[a,b,c] 0[a,c] 0[a]");
    analyzed("a&&b&&c", "a=1 b=1 c=0 e o E c=1 b=0 E", "0 0[c] 0[a,b,c]");
    analyzed("a&&b&&c", "a=1 b=0 c=1 e o E b=1 a=0 E b=1 a=1 c=0 E", "0 0[b] 0[a,b,c] 0[b,c]");
}

#[test]
fn or_chain_of_three() {
    analyzed("a||b||c", "o E b=1 E c=1 E a=1 E", "0[a,b,c] 1[a,b,c] 1[a,c] 1[a]");
    analyzed("a||b||c", "a=0 b=0 c=1 e o E c=0 b=1 E", "1 1[c] 1[a,b,c]");
    analyzed("a||b||c", "a=0 b=1 c=0 e o E b=0 a=1 E a=0 c=1 E", "1 1[b] 1[a,b,c] 1[b,c]");
}

#[test]
fn chain_on_the_right() {
    analyzed("a&&(b&&c)", "a=1 b=1 c=1 o E b=0 E c=0 E a=0 E", "1[a,b,c] 0[a,b] 0[a,b] 0[a]");
    analyzed("a&&(b&&c)", "a=1 b=1 c=0 e o E a=0 E c=1 b=0 E", "0 0[c] 0[c] 0[a,c]");
    analyzed("a&&(b&&c)", "a=1 b=0 c=1 e o E a=0 b=1 E a=1 c=0 E", "0 0[b] 0[a,b] 0[a,b,c]");
    analyzed("a||(b||c)", "a=0 b=0 c=1 e o E c=0 a=1 E a=0 b=1 E", "1 1[c] 1[a,c] 1[a,b,c]");
}

#[test]
fn chains_on_both_sides() {
    analyzed("(a&&b)&&(c&&d)", "a=1 b=1 c=1 d=1 o d=0 E c=0 E b=0 E a=0 E", "0[a,c,d] 0[a,c] 0[a,c] 0[a]");
    analyzed("(a&&b)&&(c&&d)", "a=1 b=1 c=1 d=0 e o E d=1 a=0 E a=1 b=0 E", "0 0[d] 0[a,d] 0[a,b,d]");
    analyzed("(a||b)||(c||d)", "d=1 e o E d=0 a=1 E a=0 c=1 E", "1 1[d] 1[a,d] 1[a,b,c,d]");
    analyzed("a&&b&&c&&d", "a=1 b=1 c=1 d=1 o a=0 E a=1 b=0 E b=1 c=0 E c=1 d=0 E", "0[a] 0[a,b,c,d] 0[a,c,d] 0[a,d]");
    analyzed("a||b||c||d||e", "e=1 e o E e=0 a=1 E a=0 b=1 E b=0 c=1 E c=0 d=1 E", "1 1[e] 1[a,e] 1[a,b,c,d,e] 1[a,c,d,e] 1[a,d,e]");
}

#[test]
fn mixed_operators_do_not_chain() {
    analyzed("(a||b)&&c", "a=1 b=1 c=1 o E c=0 E", "1[a,c] 0[a,c]");
    analyzed("(a||b)&&c", "a=1 b=1 c=0 e o E", "0 0[c]");
    analyzed("a&&(b||c)", "a=1 b=0 c=0 e o E b=1 E", "0 0[b,c] 1[a,b]");
    analyzed("a||b&&c", "b=1 c=1 e o E c=0 E", "1 1[b,c] 0[a,b,c]");
    analyzed("a&&b||c", "o a=1 c=1 E b=1 E", "1[a,b,c] 1[a,b]");
}

#[test]
fn not_hides_a_chain() {
    analyzed("!(a&&b)&&c", "a=1 b=0 c=1 e o c=0 E", "1 0[b,c]");
    analyzed("(+(a&&b))&&c", "a=1 b=1 c=1 o c=0 E", "0[a,c]");
    analyzed("(a&&b)+0&&c", "a=1 b=1 c=1 o c=0 E", "0[a,b,c]");
}

#[test]
fn reduced_terms_are_not_a_chain() {
    analyzed("a&&1&&b", "a=1 b=1 o a=0 E a=1 b=0 E", "0[a] 0[a,b]");
    analyzed("a&&b&&c", "a=1 b=1 c=1 b! o a=0 E a=1 c=0 E", "0[a] 0[a,c]");
    analyzed("a&&(1&&b)", "a=1 b=0 e o E", "0 0[b]");
    analyzed("a||0||b", "a=0 b=1 e o E b=0 E", "1 1[b] 0[a,b]");
    analyzed("(a||0)||(b||c)", "c=1 e o E c=0 b=1 E", "1 1[c] 1[a,b,c]");
}

#[test]
fn reduced_terms_on_a_later_pass() {
    analyzed("((a||b)||0)||c", "b=1 c=1 O E o E b=0 E", "1[a,b,c] 1[b] 1[a,b,c]");
    analyzed("((a&&b)&&1)&&c", "a=1 b=0 c=0 O E o E a=0 E", "0[a,b,c] 0[b] 0[b]");
    analyzed("c&&((a&&b)&&1)", "a=0 b=1 c=1 O E o E b=0 E", "0[a,b,c] 0[a] 0[a]");
    analyzed("(0||(a||b))||c", "b=1 c=1 O E E o E", "1[a,b,c] 1[a,b,c] 1[b]");
}

#[test]
fn counts_start_again() {
    analyzed("a&&b", "a=1 b=0 e e e O a=0 b=1 E O E o a=0 b=0 E", "0 0 0 0[a,b] 0[a,b] 0[a]");
    analyzed("a&&b", "a=1 b=0 e O O b=0 a=0 o E", "0 0[b]");
    analyzed("a||b", "b=1 e e O E a=1 b=0 e e o a=1 b=1 E", "1 1 1[a,b] 1 1 1[a]");
}

#[test]
fn counts_use_every_evaluation() {
    analyzed("a&&b", "a=1 b=0 e e a=0 b=1 e e e o a=0 b=0 E", "0 0 0 0 0 0[a]");
    analyzed("a&&b", "a=1 b=0 e e e a=0 b=1 e e o a=0 b=0 E", "0 0 0 0 0 0[b]");
    analyzed("a||b", "a=1 b=0 e e a=0 b=1 e e e o a=1 b=1 E", "1 1 1 1 1 1[b]");
}

#[test]
fn repeated_optimize_rotates_again() {
    analyzed("a&&b&&c", "a=1 b=1 c=1 O O a=0 E a=1 b=0 E b=1 c=0 E o a=0 E a=1 b=0 E b=1 c=0 E", "0[a,b,c] 0[a,b,c] 0[a,b,c] 0[c] 0[c] 0[c]");
    analyzed("a||b||c", "O O O o a=1 E a=0 b=1 E b=0 c=1 E", "1[a] 1[a,b,c] 1[a,c]");
    analyzed("a&&(b&&c)&&d", "a=1 b=1 c=1 d=1 O o a=0 E a=1 b=0 E b=1 c=0 E c=1 d=0 E", "0[a] 0[a,b,d] 0[a,b,c,d] 0[a,d]");
}

#[test]
fn last_optimize_is_final() {
    analyzed("a&&b", "a=1 b=1 o a! b! O k E", "varies 1[a,b]");
    analyzed("a+b", "a=1 b=1 o a! b! O k E", "varies 2[a,b]");
    analyzed("-a", "a=1 o a! O k E", "varies -1[a]");
    analyzed("!(a||b)", "a=0 b=1 e o O b! O k E", "0 varies 0[b]");
    analyzed("a&&b", "a=0 b=1 E o E O E", "0[a,b] 0[a] 0[a]");
}

#[test]
fn reduced_terms_still_fold() {
    analyzed("a+1", "a=1 o k a! k o k E", "varies varies const 2[]");
    analyzed("1-a", "a=1 o k a! O k E", "varies const 0[]");
    analyzed("a&&1", "a=5 o a! o k E", "const 1[]");
    analyzed("0||a", "a=5 o a! o k E", "const 1[]");
    analyzed("a*2+b*3", "a=1 b=2 o a! b! o k E", "varies 8[a,b]");
    analyzed("(a+1)*2", "a=4 o a! o k E", "const 10[]");
}

#[test]
fn optimize_again_after_a_change() {
    analyzed("a&&b", "a=1 b=1 O k b! O k E a=0 E a! O k E", "varies varies 1[a] 0[a] const 0[]");
    analyzed("a||b", "a=0 b=1 O k a! O k E b! O k E", "varies varies 1[b] const 1[]");
    analyzed("a+b*c", "a=1 b=2 c=3 O b! O E c! O E a! O k E", "7[a,c] 7[a] const 7[]");
    analyzed("a&&b||c", "a=1 b=1 c=1 O c! O k E", "const 1[]");
    analyzed("a^^b", "a=1 b=5 O a! O E b! O k E", "0[b] const 0[]");
    analyzed("a^^b", "a=0 b=5 O a! O k E b! k", "varies 5[b] const");
}

#[test]
fn folding_moves_up() {
    analyzed("!(a&&0)", "O k E", "const 1[]");
    analyzed("(a||1)+2", "O k E", "const 3[]");
    analyzed("floor(a*b)&&c", "a=0.5 b=1 c=1 a! b! O k E", "const 0[]");
    analyzed("(a&&b)*(c||d)", "a=0 c=1 a! c! O k E", "const 0[]");
    analyzed("a&&!b", "a=1 b=1 b! O k E", "const 0[]");
    analyzed("(1^^a)&&(0||b)", "a=0 b=2 O k E", "varies 1[a,b]");
}

#[test]
fn xor_child_joins_a_chain() {
    analyzed("((a&&b)^^0)&&c", "a=1 b=1 c=1 o a=0 E a=1 b=0 E b=1 c=0 E", "0[a] 0[a,b,c] 0[a,c]");
    analyzed("(0^^(a||b))||c", "o a=1 E a=0 b=1 E b=0 c=1 E", "1[a] 1[a,b,c] 1[a,c]");
}

#[test]
fn nested_terms_sort_first() {
    analyzed("(a&&b)&&c", "a=1 b=0 c=1 e o E", "0 0[b]");
    analyzed("(a&&b)||(c&&d)", "a=1 b=0 c=1 d=0 e o E b=1 E", "0 0[b,d] 1[a,b]");
    analyzed("(a||b)&&(c||d)", "b=1 d=1 e o E d=0 E", "1 1[b,d] 0[b,c,d]");
    analyzed("@(a&&b)+(c||d)", "a=1 b=0 c=0 d=1 e o E", "1 1[b,d]");
}

#[test]
fn plus_adds_no_node() {
    analyzed("+a", "a=2 k a! k", "varies const");
    analyzed("+(1+2)", "k O k E", "varies const 3[]");
    analyzed("-(+a)", "a=2 O E", "-2[a]");
}
