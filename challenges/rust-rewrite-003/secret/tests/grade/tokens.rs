// Expected results come from the C++. This file is generated.

use expressions::{Token, convert_to_rpn, parse_tokens};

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

#[test]
fn numbers() {
    lex("1", "Num'1'");
    lex("007", "Num'007'");
    lex("12.50", "Num'12.50'");
    lex("3.", "Num'3.'");
    lex("3.*2", "Num'3.' Mult'*' Num'2'");
    lex("3.a", "Num'3.' Str'a'");
}

#[test]
fn numbers_with_more_dots() {
    lex("1.2.3", "Num'1.2'");
    lex("1..2", "Num'1.'");
    lex(".5", "");
    lex("a+.5", "Str'a' Add'+'");
}

#[test]
fn identifiers() {
    lex("buff.x_2.up", "Str'buff.x_2.up'");
    lex("A9.z__.", "Str'A9.z__.'");
    lex("a.1.b", "Str'a.1.b'");
    lex("1a", "Num'1' Str'a'");
    lex("_a", "");
    lex("a_", "Str'a_'");
}

#[test]
fn double_and_single_operators() {
    lex("a&b", "Str'a' And'&' Str'b'");
    lex("a&&b", "Str'a' And'&&' Str'b'");
    lex("a&&&b", "Str'a' And'&&' And'&' Str'b'");
    lex("a|b||c", "Str'a' Or'|' Str'b' Or'||' Str'c'");
    lex("a^b^^c", "Str'a' Xor'^' Str'b' Xor'^^' Str'c'");
    lex("a^^^b", "Str'a' Xor'^^' Xor'^' Str'b'");
    lex("a=b==c", "Str'a' Eq'=' Str'b' Eq'==' Str'c'");
    lex("a===b", "Str'a' Eq'==' Eq'=' Str'b'");
    lex("a%b%%c", "Str'a' Div'%' Str'b' Mod'%%' Str'c'");
    lex("a%%%b", "Str'a' Mod'%%' Div'%' Str'b'");
}

#[test]
fn comparison_operators() {
    lex("a<b<=c>d>=e", "Str'a' Lt'<' Str'b' LtEq'<=' Str'c' Gt'>' Str'd' GtEq'>=' Str'e'");
    lex("a!=b", "Str'a' NotEq'!=' Str'b'");
    lex("!a", "Not'!' Str'a'");
    lex("!!=a", "Not'!' NotEq'!=' Str'a'");
    lex("a<!=b", "Str'a' Lt'<' NotEq'!=' Str'b'");
    lex("a>==b", "Str'a' GtEq'>=' Eq'=' Str'b'");
    lex("a=<b", "Str'a' Eq'=' Lt'<' Str'b'");
}

#[test]
fn max_min_operators() {
    lex("a<?b>?c", "Str'a' Max'<?' Str'b' Min'>?' Str'c'");
    lex("a<=?b", "Str'a' LtEq'<='");
    lex("a<<?b", "Str'a' Lt'<' Max'<?' Str'b'");
    lex("a>>=b", "Str'a' Gt'>' GtEq'>=' Str'b'");
    lex("a>??b", "Str'a' Min'>?'");
}

#[test]
fn approximate_operators() {
    lex("a~=b", "Str'a' FpEq'~=' Str'b'");
    lex("a~!=b", "Str'a' FpNotEq'~!=' Str'b'");
    lex("a~<b", "Str'a' FpLt'~<' Str'b'");
    lex("a~<=b", "Str'a' FpLtEq'~<=' Str'b'");
    lex("a~>b", "Str'a' FpGt'~>' Str'b'");
    lex("a~>=b", "Str'a' FpGtEq'~>=' Str'b'");
    lex("a~==b", "Str'a' FpEq'~=' Eq'=' Str'b'");
}

#[test]
fn in_operators() {
    lex("a~b", "Str'a' In'~' Str'b'");
    lex("a!~b", "Str'a' NotIn'!~' Str'b'");
    lex("a!~=b", "Str'a' NotIn'!~' Eq'=' Str'b'");
    lex("~~a", "In'~' In'~' Str'a'");
}

#[test]
fn approximate_with_stray_bang() {
    lex("a~!b", "Str'a' In'~!' Str'b'");
    lex("a~!<b", "Str'a' FpLt'~!<' Str'b'");
    lex("a~!<=b", "Str'a' FpLtEq'~!<=' Str'b'");
    lex("a~!>b", "Str'a' FpGt'~!>' Str'b'");
    lex("a~!>=b", "Str'a' FpGtEq'~!>=' Str'b'");
    lex("a~!!=b", "Str'a' In'~!' NotEq'!=' Str'b'");
    lex("a~!~b", "Str'a' In'~!' In'~' Str'b'");
}

#[test]
fn stops_at_unknown() {
    lex("a b", "Str'a'");
    lex("a+ b", "Str'a' Add'+'");
    lex(" a", "");
    lex("a/b", "Str'a'");
    lex("a,b", "Str'a'");
    lex("a+b#c+d", "Str'a' Add'+' Str'b'");
    lex("[a]", "");
    lex("a:b", "Str'a'");
}

#[test]
fn stops_at_non_ascii() {
    lex("é", "");
    lex("1é+2", "Num'1'");
    lex("aé", "Str'a'");
    lex("a<é", "Str'a' Lt'<'");
    lex("a~é", "Str'a' In'~'");
    lex("aéb", "Str'a'");
    lex("a+b→c", "Str'a' Add'+' Str'b'");
}

#[test]
fn sign_after_operand() {
    lex("a-b", "Str'a' Sub'-' Str'b'");
    lex("a+b", "Str'a' Add'+' Str'b'");
    lex("1-2", "Num'1' Sub'-' Num'2'");
    lex("1+2", "Num'1' Add'+' Num'2'");
    lex("(a)-(b)", "LPar'(' Str'a' RPar')' Sub'-' LPar'(' Str'b' RPar')'");
    lex("(a)+1", "LPar'(' Str'a' RPar')' Add'+' Num'1'");
    lex("a-b+c-1", "Str'a' Sub'-' Str'b' Add'+' Str'c' Sub'-' Num'1'");
}

#[test]
fn sign_after_operator() {
    lex("-a", "Minus'-' Str'a'");
    lex("+a", "Plus'+' Str'a'");
    lex("a*-b", "Str'a' Mult'*' Minus'-' Str'b'");
    lex("a--b", "Str'a' Sub'-' Minus'-' Str'b'");
    lex("a+-b", "Str'a' Add'+' Minus'-' Str'b'");
    lex("a-+b", "Str'a' Sub'-' Plus'+' Str'b'");
    lex("a&&-b", "Str'a' And'&&' Minus'-' Str'b'");
    lex("(-a)", "LPar'(' Minus'-' Str'a' RPar')'");
    lex("!-a", "Not'!' Minus'-' Str'a'");
    lex("a<-b", "Str'a' Lt'<' Minus'-' Str'b'");
}

#[test]
fn negative_numbers() {
    lex("-5", "Num'-5'");
    lex("a--5", "Str'a' Sub'-' Num'-5'");
    lex("a*-5", "Str'a' Mult'*' Num'-5'");
    lex("(-1.5)", "LPar'(' Num'-1.5' RPar')'");
    lex("-5-5", "Num'-5' Sub'-' Num'5'");
    lex("!-5", "Not'!' Num'-5'");
    lex("a<-2.", "Str'a' Lt'<' Num'-2.'");
}

#[test]
fn numbers_that_do_not_fold() {
    lex("a-5", "Str'a' Sub'-' Num'5'");
    lex("-(5)", "Minus'-' LPar'(' Num'5' RPar')'");
    lex("+5", "Plus'+' Num'5'");
    lex("a-+5", "Str'a' Sub'-' Plus'+' Num'5'");
    lex("1-5", "Num'1' Sub'-' Num'5'");
    lex(")-5", "RPar')' Sub'-' Num'5'");
}

#[test]
fn repeated_minus_before_number() {
    lex("--5", "Minus'-' Num'-5'");
    lex("---5", "Minus'-' Minus'-' Num'-5'");
    lex("a---5", "Str'a' Sub'-' Minus'-' Num'-5'");
    lex("-5--5", "Num'-5' Sub'-' Num'-5'");
}

#[test]
fn floor_and_ceil() {
    lex("floor(a)", "Floor'floor' LPar'(' Str'a' RPar')'");
    lex("ceil(a)", "Ceil'ceil' LPar'(' Str'a' RPar')'");
    lex("FLOOR(a)", "Floor'FLOOR' LPar'(' Str'a' RPar')'");
    lex("cEiL(1)-1", "Ceil'cEiL' LPar'(' Num'1' RPar')' Sub'-' Num'1'");
    lex("-floor(a)", "Minus'-' Floor'floor' LPar'(' Str'a' RPar')'");
    lex("floor(ceil(a))", "Floor'floor' LPar'(' Ceil'ceil' LPar'(' Str'a' RPar')' RPar')'");
}

#[test]
fn floor_and_ceil_as_names() {
    lex("floor", "Str'floor'");
    lex("floor+1", "Str'floor' Add'+' Num'1'");
    lex("ceil-(a)", "Str'ceil' Sub'-' LPar'(' Str'a' RPar')'");
    lex("floors(a)", "Str'floors' LPar'(' Str'a' RPar')'");
    lex("floo(a)", "Str'floo' LPar'(' Str'a' RPar')'");
    lex("floor.(a)", "Str'floor.' LPar'(' Str'a' RPar')'");
    lex("ceil)(a)", "Str'ceil' RPar')' LPar'(' Str'a' RPar')'");
    lex("floor*(a)", "Str'floor' Mult'*' LPar'(' Str'a' RPar')'");
    lex("a(b)", "Str'a' LPar'(' Str'b' RPar')'");
}

#[test]
fn order_of_levels() {
    rpn("a|b^c", "Str'a' Str'b' Str'c' Xor'^' Or'|'");
    rpn("a^b|c", "Str'a' Str'b' Xor'^' Str'c' Or'|'");
    rpn("a^b&c", "Str'a' Str'b' Str'c' And'&' Xor'^'");
    rpn("a&b^c", "Str'a' Str'b' And'&' Str'c' Xor'^'");
    rpn("a&b=c", "Str'a' Str'b' Str'c' Eq'=' And'&'");
    rpn("a=b&c", "Str'a' Str'b' Eq'=' Str'c' And'&'");
    rpn("a=b<?c", "Str'a' Str'b' Str'c' Max'<?' Eq'='");
    rpn("a<?b=c", "Str'a' Str'b' Max'<?' Str'c' Eq'='");
    rpn("a<?b+c", "Str'a' Str'b' Str'c' Add'+' Max'<?'");
    rpn("a+b>?c", "Str'a' Str'b' Add'+' Str'c' Min'>?'");
    rpn("a+b*c", "Str'a' Str'b' Str'c' Mult'*' Add'+'");
    rpn("a*b+c", "Str'a' Str'b' Mult'*' Str'c' Add'+'");
    rpn("a|b&c^d", "Str'a' Str'b' Str'c' And'&' Str'd' Xor'^' Or'|'");
}

#[test]
fn comparisons_share_a_level() {
    rpn("a=b<c", "Str'a' Str'b' Eq'=' Str'c' Lt'<'");
    rpn("a<b=c", "Str'a' Str'b' Lt'<' Str'c' Eq'='");
    rpn("a~=b!=c", "Str'a' Str'b' FpEq'~=' Str'c' NotEq'!='");
    rpn("a>=b~<c", "Str'a' Str'b' GtEq'>=' Str'c' FpLt'~<'");
    rpn("a!=b~>=c", "Str'a' Str'b' NotEq'!=' Str'c' FpGtEq'~>='");
    rpn("a<=b>c", "Str'a' Str'b' LtEq'<=' Str'c' Gt'>'");
}

#[test]
fn left_to_right() {
    rpn("a-b-c", "Str'a' Str'b' Sub'-' Str'c' Sub'-'");
    rpn("a-b+c", "Str'a' Str'b' Sub'-' Str'c' Add'+'");
    rpn("a%b*c", "Str'a' Str'b' Div'%' Str'c' Mult'*'");
    rpn("a*b%%c", "Str'a' Str'b' Mult'*' Str'c' Mod'%%'");
    rpn("a<?b>?c", "Str'a' Str'b' Max'<?' Str'c' Min'>?'");
    rpn("a&b&&c", "Str'a' Str'b' And'&' Str'c' And'&&'");
    rpn("a|b|c", "Str'a' Str'b' Or'|' Str'c' Or'|'");
    rpn("a^b^^c", "Str'a' Str'b' Xor'^' Str'c' Xor'^^'");
}

#[test]
fn parentheses() {
    rpn("(a)", "Str'a'");
    rpn("((a+b))*c", "Str'a' Str'b' Add'+' Str'c' Mult'*'");
    rpn("a*(b+c)", "Str'a' Str'b' Str'c' Add'+' Mult'*'");
    rpn("a-(b-c)", "Str'a' Str'b' Str'c' Sub'-' Sub'-'");
    rpn("(a|b)&(c|d)", "Str'a' Str'b' Or'|' Str'c' Str'd' Or'|' And'&'");
    rpn("()", "");
    rpn("a()", "Str'a'");
    rpn("a(b)", "Str'a' Str'b'");
}

#[test]
fn unbalanced_parentheses() {
    rpn("(a", "None");
    rpn("a)", "None");
    rpn("((a)", "None");
    rpn("(a))", "None");
    rpn(")(", "None");
    rpn(")a(", "None");
    rpn("a+(b", "None");
    rpn("floor(a", "None");
}

#[test]
fn one_unary_operator() {
    rpn("-a*b", "Str'a' Minus'-' Str'b' Mult'*'");
    rpn("a*-b", "Str'a' Str'b' Minus'-' Mult'*'");
    rpn("a--b", "Str'a' Str'b' Minus'-' Sub'-'");
    rpn("!a&b", "Str'a' Not'!' Str'b' And'&'");
    rpn("a&!b", "Str'a' Str'b' Not'!' And'&'");
    rpn("a<-b", "Str'a' Str'b' Minus'-' Lt'<'");
    rpn("@a+b", "Str'a' Abs'@' Str'b' Add'+'");
    rpn("a%@b*c", "Str'a' Str'b' Abs'@' Div'%' Str'c' Mult'*'");
}

#[test]
fn stacked_unary_operators() {
    rpn("--a", "Minus'-' Str'a' Minus'-'");
    rpn("!!a", "Not'!' Str'a' Not'!'");
    rpn("-!a", "Minus'-' Str'a' Not'!'");
    rpn("@-a", "Abs'@' Str'a' Minus'-'");
    rpn("2+--a", "Num'2' Minus'-' Str'a' Minus'-' Add'+'");
    rpn("a*!-b", "Str'a' Not'!' Str'b' Minus'-' Mult'*'");
    rpn("+-a", "Plus'+' Str'a' Minus'-'");
    rpn("!-5", "Num'-5' Not'!'");
}

#[test]
fn functions_and_unary_operators() {
    rpn("-floor(a)", "Str'a' Floor'floor' Minus'-'");
    rpn("floor(-a)", "Str'a' Minus'-' Floor'floor'");
    rpn("!ceil(a)", "Str'a' Ceil'ceil' Not'!'");
    rpn("@floor(a+b)*c", "Str'a' Str'b' Add'+' Floor'floor' Abs'@' Str'c' Mult'*'");
    rpn("floor(a)+b", "Str'a' Floor'floor' Str'b' Add'+'");
    rpn("floor(@a)", "Str'a' Abs'@' Floor'floor'");
}

#[test]
fn in_order() {
    rpn("a~b", "Str'a' Str'b' In'~'");
    rpn("a!~b+1", "Str'a' Str'b' Num'1' Add'+' NotIn'!~'");
    rpn("a~b=c", "Str'a' Str'b' In'~' Str'c' Eq'='");
    rpn("a&b~!c", "Str'a' Str'b' Str'c' In'~!' And'&'");
}

#[test]
fn missing_operands() {
    rpn("+", "Plus'+'");
    rpn("a+", "Str'a' Add'+'");
    rpn("a*%b", "Str'a' Mult'*' Str'b' Div'%'");
    rpn("1(2)", "Num'1' Num'2'");
    rpn("!", "Not'!'");
}
