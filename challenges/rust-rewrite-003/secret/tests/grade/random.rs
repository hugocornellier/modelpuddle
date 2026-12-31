// Expected results come from the C++. This file is generated.

use expressions::{Expr, Token, parse_tokens, player::Player};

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
fn random_text() {
    lex("12<?-a", "Num'12' Max'<?' Minus'-' Str'a'");
    lex(">_~!=<1", "Gt'>'");
    lex("*.!~%~!19!", "Mult'*'");
    lex("b?FCEIL(<*CEIL(<?a", "Str'b'");
    lex("&1 F0", "And'&' Num'1'");
    lex("CEIL(*Ffloor((", "Ceil'CEIL' LPar'(' Mult'*' Str'Ffloor' LPar'(' LPar'('");
    lex("<1@2)99(.", "Lt'<' Num'1' Abs'@' Num'2' RPar')' Num'99' LPar'('");
    lex("+CEIL(= ", "Plus'+' Ceil'CEIL' LPar'(' Eq'='");
    lex("^F9", "Xor'^' Str'F9'");
    lex("~~!=aa=b(%*", "In'~' FpNotEq'~!=' Str'aa' Eq'=' Str'b' LPar'(' Div'%' Mult'*'");
    lex("é2", "");
    lex("~!&<?|=!)~!|%", "In'~!' And'&' Max'<?' Or'|' Eq'=' Not'!' RPar')' In'~!' Or'|' Div'%'");
    lex("a10*", "Str'a10' Mult'*'");
    lex("))", "RPar')' RPar')'");
    lex("<?-! b% ", "Max'<?' Minus'-' Not'!'");
    lex(".<?<CEIL(", "");
    lex("bb?", "Str'bb'");
    lex(" =(", "");
    lex("F<?", "Str'F' Max'<?'");
    lex("1?", "Num'1'");
    lex(">?!)#1b", "Min'>?' Not'!' RPar')'");
    lex(")|_29FF", "RPar')' Or'|'");
    lex(">b", "Gt'>' Str'b'");
    lex("<^&", "Lt'<' Xor'^' And'&'");
    lex("1&9)", "Num'1' And'&' Num'9' RPar')'");
    lex("!9a)<|<?1)", "Not'!' Num'9' Str'a' RPar')' Lt'<' Or'|' Max'<?' Num'1' RPar')'");
    lex("aa.?CEIL(<<?", "Str'aa.'");
    lex("+?-#1~!", "Plus'+'");
    lex("- )<+<?-(floor(", "Minus'-'");
    lex(" ^~!=-+ &%~!", "");
    lex("b*^>?floor(@.", "Str'b' Mult'*' Xor'^' Min'>?' Floor'floor' LPar'(' Abs'@'");
    lex("?2", "");
    lex("1@>!~", "Num'1' Abs'@' Gt'>' NotIn'!~'");
    lex("#!~!|", "");
    lex("!b", "Not'!' Str'b'");
    lex(">@#b(1a|é>?", "Gt'>' Abs'@'");
    lex("&&+~!", "And'&&' Plus'+' In'~!'");
    lex(" F|", "");
    lex("&_", "And'&'");
    lex("-@a_?~0)0^", "Minus'-' Abs'@' Str'a_'");
    lex("+?a0?>??", "Plus'+'");
    lex("floor(^~~!=~!", "Floor'floor' LPar'(' Xor'^' In'~' FpNotEq'~!=' In'~!'");
    lex("! )!1+>ab", "Not'!'");
    lex("+0|.#9", "Plus'+' Num'0' Or'|'");
    lex(".-<?a%=)9>?", "");
    lex("0+", "Num'0' Add'+'");
    lex("->(0|~!=F", "Minus'-' Gt'>' LPar'(' Num'0' Or'|' FpNotEq'~!=' Str'F'");
    lex("=floor(~!", "Eq'=' Floor'floor' LPar'(' In'~!'");
    lex("9<_F|~", "Num'9' Lt'<'");
    lex("~!=a>floor(b+-b@(", "FpNotEq'~!=' Str'a' Gt'>' Floor'floor' LPar'(' Str'b' Add'+' Minus'-' Str'b' Abs'@' LPar'('");
    lex("_<?9_|9>??|", "");
    lex("*0@>?@1-<? ", "Mult'*' Num'0' Abs'@' Min'>?' Abs'@' Num'1' Sub'-' Max'<?'");
    lex("0~*)>1a", "Num'0' In'~' Mult'*' RPar')' Gt'>' Num'1' Str'a'");
    lex("floor(=-9#@(~", "Floor'floor' LPar'(' Eq'=' Num'-9'");
    lex("~b|)_b", "In'~' Str'b' Or'|' RPar')'");
    lex(")é%!|", "RPar')'");
    lex(")!", "RPar')' Not'!'");
    lex("&^>?~!=a=|=~", "And'&' Xor'^' Min'>?' FpNotEq'~!=' Str'a' Eq'=' Or'|' Eq'=' In'~'");
    lex("CEIL(>?-~2*é.=", "Ceil'CEIL' LPar'(' Min'>?' Minus'-' In'~' Num'2' Mult'*'");
    lex("(b", "LPar'(' Str'b'");
    lex("^ ", "Xor'^'");
    lex("~floor(?!b", "In'~' Floor'floor' LPar'('");
    lex("#120", "");
    lex(">éa__bCEIL(", "Gt'>'");
    lex("^(0@", "Xor'^' LPar'(' Num'0' Abs'@'");
    lex("CEIL(=.<~!~!=é<|@", "Ceil'CEIL' LPar'(' Eq'='");
    lex("floor(F(", "Floor'floor' LPar'(' Str'F' LPar'('");
    lex("=|aF-2", "Eq'=' Or'|' Str'aF' Sub'-' Num'2'");
    lex("=<)", "Eq'=' Lt'<' RPar')'");
    lex("(=-09a", "LPar'(' Eq'=' Num'-09' Str'a'");
    lex("b>?^>9", "Str'b' Min'>?' Xor'^' Gt'>' Num'9'");
    lex("(~!=<??", "LPar'(' FpNotEq'~!=' Max'<?'");
    lex("~!b*floor(~!2", "In'~!' Str'b' Mult'*' Floor'floor' LPar'(' In'~!' Num'2'");
    lex("2~!=", "Num'2' FpNotEq'~!='");
    lex("*9", "Mult'*' Num'9'");
    lex("éb*-%<?0", "");
    lex("> <=1!", "Gt'>'");
    lex("ba_ ", "Str'ba_'");
    lex("^2)", "Xor'^' Num'2' RPar')'");
    lex("floor(b_9", "Floor'floor' LPar'(' Str'b_9'");
    lex("^floor(ab>CEIL(-", "Xor'^' Floor'floor' LPar'(' Str'ab' Gt'>' Ceil'CEIL' LPar'(' Minus'-'");
    lex("a9", "Str'a9'");
    lex("?1~*a", "");
    lex("a1 ", "Str'a1'");
    lex("2)>?", "Num'2' RPar')' Min'>?'");
    lex("b(", "Str'b' LPar'('");
    lex("#F%<?1@", "");
    lex("001floor(*é@.", "Num'001' Floor'floor' LPar'(' Mult'*'");
    lex(")>?*floor(!^", "RPar')' Min'>?' Mult'*' Floor'floor' LPar'(' Not'!' Xor'^'");
    lex(">~!=", "Gt'>' FpNotEq'~!='");
    lex("&%b~", "And'&' Div'%' Str'b' In'~'");
    lex("#_!0<?*~_1~", "");
    lex("! +", "Not'!'");
    lex("2-F+", "Num'2' Sub'-' Str'F' Add'+'");
    lex("floor(b+1", "Floor'floor' LPar'(' Str'b' Add'+' Num'1'");
    lex("|!>?%0", "Or'|' Not'!' Min'>?' Div'%' Num'0'");
    lex("CEIL(=0b", "Ceil'CEIL' LPar'(' Eq'=' Num'0' Str'b'");
    lex("a%@a)floor(^", "Str'a' Div'%' Abs'@' Str'a' RPar')' Floor'floor' LPar'(' Xor'^'");
    lex("<?~.bé)<?&=@", "Max'<?' In'~'");
    lex("=!>-b(|a<", "Eq'=' Not'!' Gt'>' Minus'-' Str'b' LPar'(' Or'|' Str'a' Lt'<'");
    lex("?>?%&-<?", "");
    lex(")~!&9*?b_=", "RPar')' In'~!' And'&' Num'9' Mult'*'");
    lex("~!=", "FpNotEq'~!='");
    lex("*(+&**", "Mult'*' LPar'(' Plus'+' And'&' Mult'*' Mult'*'");
    lex("F_--", "Str'F_' Sub'-' Minus'-'");
    lex(")&~!=CEIL(", "RPar')' And'&' FpNotEq'~!=' Ceil'CEIL' LPar'('");
    lex("&~!=1^1~!", "And'&' FpNotEq'~!=' Num'1' Xor'^' Num'1' In'~!'");
    lex("bé^=~!", "Str'b'");
    lex(".+)>!+=~!", "");
    lex("b)1_&<? 2 ", "Str'b' RPar')' Num'1'");
    lex("floor(?floor(1<1", "Floor'floor' LPar'('");
    lex("b=", "Str'b' Eq'='");
    lex(">@floor(b#a~!=", "Gt'>' Abs'@' Floor'floor' LPar'(' Str'b'");
    lex("1.?b", "Num'1.'");
    lex(")9", "RPar')' Num'9'");
    lex("CEIL(b@.=", "Ceil'CEIL' LPar'(' Str'b' Abs'@'");
    lex("( |1Fé_1*", "LPar'('");
    lex("@_|é)(=~!=%?", "Abs'@'");
    lex("9.", "Num'9.'");
    lex("~!=*>~!=<?floor(", "FpNotEq'~!=' Mult'*' Gt'>' FpNotEq'~!=' Max'<?' Floor'floor' LPar'('");
    lex("! 1#", "Not'!'");
    lex(")1=floor(~!=&?9", "RPar')' Num'1' Eq'=' Floor'floor' LPar'(' FpNotEq'~!=' And'&'");
    lex("a<?@) CEIL(>?b", "Str'a' Max'<?' Abs'@' RPar')'");
    lex("#~!==b|#&", "");
    lex("^)))1floor(", "Xor'^' RPar')' RPar')' RPar')' Num'1' Floor'floor' LPar'('");
    lex(".ab&1+>?->", "");
    lex("b><?. b~!", "Str'b' Gt'>' Max'<?'");
    lex("1<?-b91é", "Num'1' Max'<?' Minus'-' Str'b91'");
    lex("^CEIL(_9~#aF", "Xor'^' Ceil'CEIL' LPar'('");
    lex("b>?abF%&(*", "Str'b' Min'>?' Str'abF' Div'%' And'&' LPar'(' Mult'*'");
    lex(">>?>", "Gt'>' Min'>?' Gt'>'");
    lex("!-(>-? ", "Not'!' Minus'-' LPar'(' Gt'>' Minus'-'");
    lex(".#.~!*9+|é", "");
    lex("+~!=^*floor(>?F|b+", "Plus'+' FpNotEq'~!=' Xor'^' Mult'*' Floor'floor' LPar'(' Min'>?' Str'F' Or'|' Str'b' Add'+'");
    lex("~&~1a", "In'~' And'&' In'~' Num'1' Str'a'");
    lex(")!_floor(>=*floor(>~!=", "RPar')' Not'!'");
    lex(">?<?9b", "Min'>?' Max'<?' Num'9' Str'b'");
    lex(")~ 2 ~!=", "RPar')' In'~'");
    lex(".a!1>?!floor(-floor(*", "");
    lex("%(9~!1F> )", "Div'%' LPar'(' Num'9' In'~!' Num'1' Str'F' Gt'>'");
    lex(">)1!<~!=", "Gt'>' RPar')' Num'1' Not'!' Lt'<' FpNotEq'~!='");
    lex("a#*_a", "Str'a'");
    lex(">?!~=|-9", "Min'>?' NotIn'!~' Eq'=' Or'|' Num'-9'");
    lex("a2", "Str'a2'");
    lex("9&@^9#|", "Num'9' And'&' Abs'@' Xor'^' Num'9'");
    lex("a=floor(CEIL((", "Str'a' Eq'=' Floor'floor' LPar'(' Ceil'CEIL' LPar'(' LPar'('");
    lex(">?)_", "Min'>?' RPar')'");
    lex("0bbéCEIL(~!<", "Num'0' Str'bb'");
    lex("~!@@é=~!9+=", "In'~!' Abs'@' Abs'@'");
    lex("@~!0 #@+", "Abs'@' In'~!' Num'0'");
}

#[test]
fn random_expressions() {
    plain("(d)~>buff.x_2.up||007", "a=2 b=0 c=inf d=-2.5 e=-1 floor=-0 Ceil=-inf E d=-inf a=-1 e=1 c=-0.5 E", "1[buff.x_2.up,d] 1[buff.x_2.up,d]");
    plain("ceil(-c<d)&e<=d+e||1.&&((e))", "a=2 b=nan c=1 d=3 e=1 floor=3 Ceil=1e9 E d=-0.5 b=-0.5 b=-inf c=7 E", "1[c,d,d,e,e] 1[c,d,d,e,e,e]");
    plain("-d&&a==b<?b==b||b-e", "a=1e9 d=2 e=1000000000.5 buff.x_2.up=-1 E c=inf c=-2.5 e=2 d=-1 E", "1[a,b,b,b,d] 1[a,b,b,b,d]");
    plain("b", "b=nan c=inf d=-0 e=1 E c=nan a=1000000000.5 a=1 b=-2.5 E", "NaN[b] -2.5[b]");
    plain("2.75==d=c<=a", "a=1000000000.5 b=-1 c=-0 d=1 floor=0 Ceil=-0 E d=0 d=-1 d=1e9 d=7 E", "1[a,c,d] 1[a,c,d]");
    plain("((e)==b^e==Ceil~>=b||d|e)", "a=-0.5 b=-0.5 e=1e9 buff.x_2.up=-0 floor=7 Ceil=1e9 E a=3 a=0.5 d=nan a=1e9 E", "1[Ceil,b,b,e,e] 1[Ceil,b,b,e,e]");
    plain("e^e|@d", "e=inf Ceil=-inf E a=-2.5 b=3 c=-1 b=1000000000.5 E", "0[d,e,e] 0[d,e,e]");
    plain("0.5", "a=0.5 b=-2.5 c=1e9 d=-2.5 e=0.5 buff.x_2.up=7 floor=0.5 E e=7 a=0.5 e=0.5 b=0 E", "0.5[] 0.5[]");
    plain("a||007-ceil(c)", "a=-2.5 d=-inf e=-2.5 buff.x_2.up=1e9 floor=-1 Ceil=2 E d=0.5 c=1 e=0.5 d=2 E", "1[a] 1[a]");
    plain("2&&e^c", "a=3 b=-0 c=2 d=3 e=1 buff.x_2.up=0.5 floor=-inf Ceil=7 E e=3 d=-2.5 b=-2.5 e=1e9 E", "0[c,e] 0[c,e]");
    plain("b^^1000000000~>buff.x_2.up<=2.75^0>=d", "a=-0.5 b=-0 c=1 e=-0 buff.x_2.up=-0.5 Ceil=inf E d=inf b=3 e=-0 e=0 E", "0[b,buff.x_2.up,d] 0[b,buff.x_2.up,d]");
    plain("(c)^^(d~>c)&Ceil*a&&d", "a=2 b=-inf c=-0.5 buff.x_2.up=1000000000.5 E c=1 c=-inf b=0 b=-0.5 E", "1[Ceil,a,c,c,d] 1[Ceil,a,c,c,d]");
    plain("(+ceil(d)^^c=b)", "c=nan d=1000000000.5 buff.x_2.up=-0 floor=7 E a=-1 c=-0.5 a=-2.5 d=1e9 E", "1[b,c,d] 1[b,c,d]");
    plain("e%%e~<b^a&&(d~>d)", "a=0 c=-2.5 e=-2.5 buff.x_2.up=inf Ceil=1 E d=-0.5 a=nan d=-0.5 d=1e9 E", "0[a,b,e,e] 0[a,b,d,d,e,e]");
    plain("2~>=d||-c", "a=-0 b=1000000000.5 c=-inf e=-2.5 buff.x_2.up=-inf floor=1000000000.5 Ceil=2 E a=1e9 e=3 a=0.5 c=1000000000.5 E", "1[d] 1[d]");
    plain("a", "a=0.5 b=1e9 c=3 e=1 floor=7 E b=-2.5 e=nan b=-0 e=3 E", "0.5[a] 0.5[a]");
    plain("-3", "b=inf c=1e9 d=1000000000.5 e=1e9 buff.x_2.up=-0 floor=-2.5 Ceil=-inf E a=1 e=inf b=7 e=-0 E", "-3[] -3[]");
    plain("a&&1!=0.3~>=b", "a=3 b=-0.5 c=inf e=1 floor=nan E d=-0.5 c=0.5 e=-2.5 e=-inf E", "1[a,b] 1[a,b]");
    plain("0.1!=c^+b", "a=-0.5 b=-1 c=1 buff.x_2.up=7 floor=1 Ceil=1000000000.5 E a=-2.5 a=3 d=1000000000.5 d=-0.5 E", "0[b,c] 0[b,c]");
    plain("!@d~>+d", "a=1 b=nan c=7 floor=1e9 E d=-2.5 d=0 b=0.5 b=-2.5 E", "Tree");
    plain("(e&b%ceil(d))", "a=inf c=3 e=1000000000.5 Ceil=-0.5 E e=-0 e=-2.5 c=0 b=nan E", "1[b,d,e] 1[b,d,e]");
    plain("(c*2.75&e~<=3)==a%%a~>=-a|+buff.x_2.up^^d", "a=0 c=2 d=0 buff.x_2.up=inf floor=2 Ceil=nan E c=-0.5 b=2 c=1e9 c=0 E", "1[a,a,a,buff.x_2.up,c,d,e] 1[a,a,a,buff.x_2.up,c,d]");
    plain("(a~=a~>0.5|e||a^^d%%d)", "a=1000000000.5 b=3 c=2 d=7 buff.x_2.up=1 Ceil=1 E b=0.5 c=0 a=-0.5 a=1000000000.5 E", "1[a,a] 1[a,a]");
    plain("Floor(floor~>=1000000001)", "a=-1 b=-1 c=0.5 d=0.5 floor=-0 E a=-0.5 e=-0.5 d=-inf a=-0 E", "0[floor] 0[floor]");
    plain("+(d)", "a=7 c=3 buff.x_2.up=1000000000.5 E d=-1 a=0.5 e=inf e=nan E", "0[d] -1[d]");
    plain("!a%%d", "b=1 e=nan buff.x_2.up=3 floor=0 Ceil=-inf E d=3 e=nan d=1 b=-0.5 E", "NaN[a,d] 0[a,d]");
    plain("@d||0", "a=nan b=0 d=7 e=7 buff.x_2.up=-0.5 Ceil=2 E a=1 b=0.5 e=1e9 e=3 E", "1[d] 1[d]");
    plain("-(e)", "b=1e9 c=-1 d=0.5 e=3 floor=1e9 Ceil=7 E c=-inf a=-0 e=2 c=0.5 E", "-3[e] -2[e]");
    plain("c*0.5<=c", "a=0 c=-inf d=-0 e=7 buff.x_2.up=3 E d=3 e=-0 c=inf a=-0.5 E", "1[c,c] 1[c,c]");
    plain("e~<(b)~>+a~>b*d", "b=1000000000.5 c=1 d=nan e=1e9 buff.x_2.up=0 floor=1 E d=1000000000.5 c=2 e=-inf d=2 E", "0[a,b,b,d,e] 0[a,b,b,d,e]");
    plain("!(d)&a^^c^^CEIL(3)^^Floor(d)", "a=3 b=1000000000.5 c=-2.5 d=-0 e=-2.5 buff.x_2.up=0 Ceil=-2.5 E b=7 e=0.5 c=1e9 d=-0.5 E", "1[a,c,d,d] 1[c,d,d]");
    plain("c&&a&0.3%2||d^0.3&@b||(c)", "b=-0 c=2 Ceil=-2.5 E b=0.5 e=-inf b=-0 e=0.5 E", "1[a,b,c,c,d] 1[a,b,c,c,d]");
    plain("Ceil+b", "a=1000000000.5 b=-2.5 c=nan Ceil=7 E d=0 a=2 d=7 b=-1 E", "4.5[Ceil,b] 6[Ceil,b]");
    plain("(e~!=3*-a)", "a=1e9 b=2 c=3 d=0 e=-0.5 floor=-2.5 Ceil=inf E b=0.5 a=1000000000.5 e=-1 a=1 E", "1[a,e] 1[a,e]");
    plain("ceil(d)<(c)%Floor(0~<007)>Ceil", "a=-inf b=2 c=-1 d=0.5 e=nan buff.x_2.up=1000000000.5 floor=2 Ceil=1000000000.5 E c=inf d=-2.5 e=-2.5 c=0 E", "0[Ceil,c,d] 0[Ceil,c,d]");
    plain("(c~>c)!=d", "a=2 b=7 d=7 buff.x_2.up=7 floor=1 E c=0 d=-inf e=-inf c=-2.5 E", "1[c,c,d] 1[c,c,d]");
    plain("((a+d~=c==e))", "b=1e9 c=-0 d=0.5 buff.x_2.up=0 floor=1 Ceil=-inf E e=2 c=3 c=-1 d=-2.5 E", "1[a,c,d,e] 0[a,c,d,e]");
    plain("(1^^a)<=e~<0.5||0&&d", "a=7 d=7 e=3 floor=0 Ceil=-inf E b=1000000000.5 c=-inf b=-0 b=nan E", "0[a,e] 0[a,e]");
    plain("d^^a", "a=1e9 c=1e9 d=-0 floor=0.5 Ceil=-2.5 E a=1 c=nan d=-inf b=-1 E", "1[a,d] 0[a,d]");
    plain("1000000001~!=!a", "a=0 b=0.5 c=1 d=0 e=1000000000.5 floor=3 E a=3 e=2 e=-2.5 e=-1 E", "1[a] 1[a]");
    plain("(e)||0.1", "a=7 b=inf d=2 e=inf buff.x_2.up=-0.5 floor=3 Ceil=7 E e=7 b=1000000000.5 a=0 a=1e9 E", "1[e] 1[e]");
    plain("(e>d)%!d*a", "a=0 b=nan c=1e9 d=1 e=nan buff.x_2.up=1e9 floor=0 E a=1000000000.5 a=1 e=-1 e=-1 E", "NaN[a,d,d,e] NaN[a,d,d,e]");
    plain("c~>=b%b|floor", "a=2 c=-1 e=inf buff.x_2.up=1000000000.5 floor=3 Ceil=-inf E c=7 d=7 a=7 b=1 E", "1[b,b,c,floor] 1[b,b,c]");
    plain("e|@c&&e=2.75!=e", "a=inf b=-1 c=-2.5 d=0 e=inf floor=1 Ceil=1000000000.5 E a=3 e=-inf b=2 e=-0.5 E", "1[e] 1[e]");
    plain("(CEIL(e~>1))*e=b^a>=b>=a~>(e)", "a=1e9 b=-0.5 c=-0 d=-2.5 buff.x_2.up=-1 floor=nan Ceil=2 E d=1000000000.5 c=nan c=nan d=3 E", "0[a,a,b,b,e,e,e] 0[a,a,b,b,e,e,e]");
    plain("Floor(c)^b||a>d&&e~<c+a", "a=3 b=-2.5 d=-0.5 e=0 buff.x_2.up=0 floor=1000000000.5 Ceil=nan E a=1 e=3 b=3 b=inf E", "1[b,c] 1[b,c]");
    plain("floor(1000000000=2.75^^(e)^d~<b||a%0)", "a=0.5 c=inf d=0.5 e=1 floor=0.5 Ceil=1e9 E d=-inf d=nan e=-inf a=7 E", "1[b,d,e] 1[b,d,e]");
    plain("b&&buff.x_2.up~<=e^^c~>=c", "a=0.5 b=3 d=3 buff.x_2.up=1 Ceil=-1 E d=-inf d=1 a=0 e=2 E", "0[b,buff.x_2.up,c,c,e] 1[b,buff.x_2.up,c,c,e]");
    plain("(1000000001~>b)&!a", "a=-0 b=-1 c=1 d=2 e=0.5 buff.x_2.up=1000000000.5 E a=-0 b=0 e=nan b=0 E", "1[a,b] 1[a,b]");
    plain("c", "a=-0 c=nan d=2 e=inf buff.x_2.up=-inf Ceil=1000000000.5 E a=1e9 c=0.5 b=-inf a=1e9 E", "NaN[c] 0.5[c]");
    plain("Floor(1)&c&a%%a^b=d-c", "a=-0 b=-2.5 c=1e9 d=2 e=-inf floor=-2.5 Ceil=1000000000.5 E a=inf b=1e9 d=0 c=2 E", "1[a,a,b,c,c,d] 1[a,a,b,c,c,d]");
    plain("(Floor(e))||!c<b<a", "b=2 c=0.5 d=-1 e=2 buff.x_2.up=7 floor=0.5 Ceil=1 E c=inf e=-1 d=1e9 b=0 E", "1[e] 1[e]");
    plain("2.75", "a=-0 b=3 c=-0 e=1000000000.5 floor=inf Ceil=0.5 E b=2 d=1e9 c=-0 e=-0 E", "2.75[] 2.75[]");
    plain("CEIL((e)<c<?0)", "b=0.5 c=-0 d=0.5 e=-inf floor=-1 E d=0.5 d=1000000000.5 d=-0.5 c=3 E", "1[c,e] 1[c,e]");
    plain("((b=b))", "a=-inf b=-2.5 c=0.5 d=0 buff.x_2.up=3 floor=7 Ceil=1000000000.5 E b=2 d=1 a=1e9 a=1e9 E", "1[b,b] 1[b,b]");
    plain("0~!=c~!=+a*(!c)~>1.|e&&CEIL(d)||-c&&!b", "a=1000000000.5 b=1e9 c=3 d=inf e=1000000000.5 Ceil=-inf E b=0.5 b=-inf e=3 c=-inf E", "1[a,c,c,d,e] 1[a,c,c,d,e]");
    plain("(@a)*+007&&e&&d|a&1000000000|3&&e~<e||d||b", "a=1e9 b=1 c=3 d=3 e=1000000000.5 floor=1e9 Ceil=nan E b=nan c=-2.5 d=-inf a=2 E", "1[a,d,e] 1[a,d,e]");
    plain("(007%c&&buff.x_2.up^0.1~<1.&b%(b))", "a=-inf b=1 c=inf d=nan floor=7 Ceil=1000000000.5 E d=0 d=0.5 a=-1 e=1 E", "1[b,b,c] 1[b,b,c]");
    plain("d<=b|d||b|a&&b==3-c&&a!=Floor(a)", "a=-1 b=nan c=7 d=3 Ceil=1 E c=-1 c=nan b=1000000000.5 a=1e9 E", "1[b,d,d] 1[b,d]");
    plain("(e&&a^^buff.x_2.up)", "b=-0.5 c=0.5 d=-1 e=-0 buff.x_2.up=inf floor=0.5 Ceil=0 E d=inf b=inf c=0 d=nan E", "1[buff.x_2.up,e] 1[buff.x_2.up,e]");
    plain("(e)||!1000000000", "a=inf b=-2.5 c=-2.5 e=-2.5 buff.x_2.up=-0.5 floor=-1 Ceil=-0.5 E d=1e9 b=3 e=1e9 d=1 E", "1[e] 1[e]");
    plain("(c=007)", "a=-0 b=-0 c=1e9 d=1e9 e=-inf buff.x_2.up=-inf floor=-0 E d=-2.5 b=-0 c=-0 c=-1 E", "0[c] 0[c]");
    plain("d", "a=1e9 d=-1 e=inf floor=-1 E b=-inf b=3 b=3 d=1 E", "-1[d] 1[d]");
    plain("((a)<=b~=d)", "a=-inf b=-inf c=-2.5 d=-2.5 e=0 floor=0 Ceil=-inf E a=1 b=-0 d=1000000000.5 c=-inf E", "0[a,b,d] 0[a,b,d]");
    plain("b", "a=0 b=-0 c=2 e=2 buff.x_2.up=nan floor=nan Ceil=2 E b=2 b=-0.5 e=-0.5 b=1e9 E", "-0[b] 1000000000[b]");
    plain("d-b-d!=e", "a=nan b=-2.5 e=-2.5 floor=-2.5 Ceil=-0 E c=inf a=inf e=2 b=1 E", "1[b,d,d,e] 1[b,d,d,e]");
    plain("CEIL(c~!=c)", "a=1 c=-inf d=7 e=3 Ceil=0.5 E c=inf d=-inf e=-0 a=0.5 E", "1[c,c] 1[c,c]");
    plain("a~<=b>=Ceil==-0~=floor>=c&1.^^d&(1000000001<=c)", "b=7 c=-2.5 e=-0.5 buff.x_2.up=0 floor=-0.5 Ceil=1000000000.5 E b=nan b=3 d=0.5 e=-2.5 E", "1[Ceil,a,b,c,d,floor] 1[Ceil,a,b,c,c,d,floor]");
    plain("(a%%c)~<floor(d)==(b)||e&&0<?c&2.75~!=e", "b=0.5 c=2 d=0.5 e=1 buff.x_2.up=-0.5 floor=nan Ceil=1 E d=-inf e=inf e=2 d=0 E", "1[a,b,c,c,d,e,e] 1[a,b,c,c,d,e,e]");
    plain("@c&&!e>?c", "a=-1 b=inf c=-0 d=-1 e=0 floor=1e9 Ceil=-inf E c=1e9 d=0 b=-0 b=1e9 E", "0[c] 1[c,c,e]");
    plain("-1^^0.5", "b=1e9 d=nan e=1e9 Ceil=1 E e=7 c=-0.5 b=nan d=7 E", "0[] 0[]");
    plain("(d&&a)", "a=-0 b=-0 c=-inf d=inf e=1000000000.5 buff.x_2.up=0 floor=1 Ceil=inf E d=-1 e=3 e=-0 c=1e9 E", "0[a,d] 0[a,d]");
    plain("b", "b=1000000000.5 c=-2.5 d=-0.5 e=0 buff.x_2.up=2 floor=-2.5 Ceil=1000000000.5 E d=1e9 e=-2.5 e=-inf e=1000000000.5 E", "1000000000.5[b] 1000000000.5[b]");
    plain("2.75", "a=1 c=0.5 d=0 buff.x_2.up=2 E d=7 a=-0 c=0.5 a=inf E", "2.75[] 2.75[]");
    plain("d", "a=1e9 b=inf d=0.5 e=2 buff.x_2.up=-0.5 floor=-0 Ceil=-1 E e=-inf b=0 b=3 e=1e9 E", "0.5[d] 0.5[d]");
    plain("@a<=2=0.1", "a=inf b=2 d=nan e=3 buff.x_2.up=7 floor=-inf Ceil=-inf E e=7 d=-0 a=2 b=1000000000.5 E", "0[a] 0[a]");
    plain("2", "a=nan b=0 c=1e9 e=3 buff.x_2.up=0.5 floor=0 Ceil=0 E a=-0 d=7 e=3 c=0.5 E", "2[] 2[]");
    plain("c~<(d)|c=a>?+a||a==d<2.75^+a", "a=1e9 b=0.5 Ceil=-1 E c=0.5 c=0 d=nan b=inf E", "0[a,a,a,a,c,c,d,d] 0[a,a,a,a,c,c,d,d]");
    plain("floor(d<?1000000001+c||(a>b))", "a=0.5 b=-1 c=0 d=-2.5 e=inf floor=-2.5 Ceil=3 E d=inf a=-inf b=-2.5 c=nan E", "1[c,d] 1[c,d]");
    plain("(c=+d>=+d)", "c=inf d=inf e=inf buff.x_2.up=2 floor=3 Ceil=-0 E e=1000000000.5 e=-0.5 e=1e9 b=3 E", "0[c,d,d] 0[c,d,d]");
    plain("e%e|b", "a=-0 b=-0 c=-0.5 d=1000000000.5 e=-1 buff.x_2.up=-1 floor=3 Ceil=0.5 E c=-0 a=1000000000.5 d=-2.5 c=1e9 E", "1[e,e] 1[e,e]");
    plain("a~<0.3!=c==d||(e=b)>=!1.~<e&&b~=c", "a=1 b=-0 d=-0 e=nan buff.x_2.up=-0 floor=inf Ceil=nan E a=7 c=-1 a=1 a=nan E", "1[a,c,d] 0[a,b,c,d,e,e]");
    plain("(d)^c<?c!=d", "a=-0 b=0 c=0.5 d=2 e=nan floor=3 Ceil=1000000000.5 E c=1 e=-inf b=-2.5 a=3 E", "0[c,c,d,d] 0[c,c,d,d]");
    plain("c>=d~=c%b", "a=3 b=nan c=2 Ceil=0.5 E e=inf c=nan e=-1 a=inf E", "0[b,c,c,d] 0[b,c,c,d]");
    plain("a>=d^^(c)", "a=nan b=1e9 c=-inf e=inf floor=7 Ceil=7 E b=7 b=-2.5 e=-1 d=-1 E", "1[a,c,d] 1[a,c,d]");
    plain("!e<=e^^e", "a=0.5 c=-1 d=0 e=0.5 buff.x_2.up=-2.5 floor=1000000000.5 Ceil=3 E d=3 a=0.5 b=0 d=-0 E", "0[e,e,e] 0[e,e,e]");
    plain("e<?(+b)", "a=1 b=-inf c=-0 d=-inf e=2 buff.x_2.up=0 floor=7 Ceil=7 E a=-inf a=3 a=1e9 e=-1 E", "2[b,e] -1[b,e]");
    plain("2", "c=-0 d=3 e=1 buff.x_2.up=-1 floor=1000000000.5 Ceil=-0 E a=1e9 b=nan a=-0 d=-inf E", "2[] 2[]");
    plain("-d^^!d^^!c~=3^^floor", "a=0 b=-0 c=-2.5 d=1 e=3 buff.x_2.up=2 Ceil=2 E d=7 b=7 b=-inf c=-2.5 E", "1[c,d,d,floor] 1[c,d,d,floor]");
    plain("!-c<=d||e==0.5", "a=7 c=3 d=0 e=1 buff.x_2.up=-inf E d=7 d=0 a=2 d=2 E", "Tree");
    plain("(c&&b)^e>?c~!=(e)", "b=inf c=1000000000.5 d=-2.5 e=inf buff.x_2.up=2 Ceil=0.5 E a=3 c=1e9 d=2 b=-0 E", "0[b,c,c,e,e] 1[b,c,c,e,e]");
    plain("(!c==(b))", "a=inf b=0.5 d=1000000000.5 buff.x_2.up=-0 Ceil=2 E b=-0.5 a=nan d=1 d=2 E", "0[b,c] 0[b,c]");
    plain("c", "a=-2.5 b=-0 e=1 buff.x_2.up=-2.5 floor=-0.5 Ceil=-1 E d=1000000000.5 a=-0.5 c=inf c=-0 E", "0[c] -0[c]");
    plain("--(2.75)", "b=1 c=7 d=-0.5 e=1 buff.x_2.up=1000000000.5 floor=-inf Ceil=-inf E b=nan d=1e9 e=3 c=1000000000.5 E", "Tree");
    plain("Ceil~>=a|1000000000-0.5", "a=-1 b=0 c=inf e=3 buff.x_2.up=inf floor=0 E a=0 b=-2.5 e=3 b=inf E", "1[Ceil,a] 1[Ceil,a]");
    plain("b^d>?(a)&&b|a==!a", "b=-inf c=7 d=inf buff.x_2.up=-inf Ceil=1 E e=inf b=0.5 b=-inf c=2 E", "1[a,b,d] 1[a,b,d]");
    plain("-(d)", "a=0 b=2 c=nan d=0 e=-0 buff.x_2.up=7 Ceil=-inf E c=inf c=nan d=1000000000.5 c=3 E", "-0[d] -1000000000.5[d]");
    plain("b+e%%1.>?Ceil", "a=7 b=-1 c=-0 d=-2.5 buff.x_2.up=2 floor=2 Ceil=-0 E e=-inf e=3 e=1 c=-0 E", "-1[Ceil,b,e] -1[Ceil,b,e]");
    plain("d", "a=1e9 b=nan c=7 d=1 e=-2.5 buff.x_2.up=2 floor=-1 Ceil=-inf E d=-0.5 a=3 a=0.5 c=inf E", "1[d] -0.5[d]");
    plain("e", "b=-0 d=7 e=0.5 floor=1000000000.5 Ceil=inf E b=-0.5 d=1e9 b=0 a=-2.5 E", "0.5[e] 0.5[e]");
    plain("(a!=0~<=!a<b)", "a=7 b=-inf d=2 e=2 buff.x_2.up=1e9 floor=inf Ceil=2 E b=-2.5 b=0.5 c=0 e=3 E", "0[a,a,b] 1[a,a,b]");
    plain("(@007~>=c)", "b=inf c=-0.5 d=0 e=0.5 buff.x_2.up=-inf Ceil=nan E a=inf a=-inf d=1 b=inf E", "1[c] 1[c]");
    plain("Floor((c))", "e=1 buff.x_2.up=-2.5 floor=-0 Ceil=2 E d=-1 d=2 b=inf b=1 E", "0[c] 0[c]");
    plain("Floor(e>b)||a>?3||b^a", "a=0 b=-2.5 d=7 e=inf buff.x_2.up=-0.5 E c=1000000000.5 e=2 d=inf e=-0 E", "1[b,e] 1[b,e]");
    plain("((d)=e+a)", "a=1e9 b=-0 c=1 d=0 floor=7 E c=-1 e=7 e=nan e=inf E", "0[a,d,e] 0[a,d,e]");
    plain("!d>=e~<d|c&&1||d<a", "a=-0 c=-1 d=2 e=0.5 buff.x_2.up=1e9 floor=1 Ceil=inf E e=-inf c=inf e=inf a=7 E", "1[d,d,e] 1[d,d,e]");
    plain("-0.1^^buff.x_2.up!=!floor", "a=-0.5 b=7 d=inf e=-1 buff.x_2.up=1 floor=-1 Ceil=1000000000.5 E c=3 c=0.5 a=inf e=inf E", "0[buff.x_2.up,floor] 0[buff.x_2.up,floor]");
    plain("a>a&&b~>=c", "c=0 floor=0 Ceil=inf E b=3 e=nan b=0 d=-1 E", "0[a,a] 0[a,a]");
    plain("-007%e~=CEIL(c>?d)|Floor(@d)&&e^^a&1^e", "b=-inf c=1e9 d=-2.5 e=-0.5 buff.x_2.up=7 Ceil=nan E a=7 d=-1 e=inf a=-0.5 E", "0[a,c,d,d,e,e,e] 1[a,c,d,d,e,e,e]");
    plain("d^^e~<=d|d<?(!0)", "a=inf b=0.5 c=-0.5 d=-1 e=2 floor=-0 Ceil=1000000000.5 E b=0 e=-0.5 a=-1 b=-inf E", "1[d,d,e] 1[d,d,e]");
    plain("-d^^d~<(b)^^c|b", "a=-inf c=2 d=3 e=-0.5 floor=-0.5 Ceil=7 E a=-0.5 c=inf b=1000000000.5 c=2 E", "0[b,b,c,d,d] 1[b,c,d,d]");
    plain("!c~>=c", "a=inf b=1000000000.5 c=-0.5 e=-0 buff.x_2.up=1 floor=2 Ceil=-0 E d=-inf a=0.5 e=nan a=1 E", "1[c,c] 1[c,c]");
    plain("d|a~>d==c%a>=c^d~>=d=!d||2=(CEIL(1.))", "b=-0.5 d=-0.5 e=inf buff.x_2.up=1000000000.5 floor=-inf Ceil=2 E b=0 e=1e9 d=1000000000.5 e=1e9 E", "1[d] 1[d]");
    plain("+c-2.75~<c>=(d)<d>=d^!a<floor|buff.x_2.up|e<0.1", "b=1e9 e=inf buff.x_2.up=2 floor=inf E b=-0.5 d=0 e=-1 e=3 E", "1[a,buff.x_2.up,c,c,d,d,d,floor] 1[a,buff.x_2.up,c,c,d,d,d,floor]");
    plain("floor(floor&&10)~<=c!=d<=a>a", "a=0 c=-0.5 e=nan buff.x_2.up=3 Ceil=nan E c=1 c=-0 b=nan b=0 E", "1[a,a,c,d,floor] 1[a,a,c,d,floor]");
    plain("d", "a=-inf b=-inf c=inf e=1000000000.5 buff.x_2.up=-inf Ceil=1 E e=-2.5 b=nan b=7 b=-1 E", "0[d] 0[d]");
    plain("a|d&+e", "a=-inf b=7 c=3 d=0.5 e=nan buff.x_2.up=-0 floor=-inf E d=-2.5 c=2 b=1 a=-1 E", "1[a] 1[a]");
    plain("CEIL((a)^b~=2.75)", "a=2 c=-2.5 d=-2.5 e=2 buff.x_2.up=0 Ceil=7 E d=3 d=-0.5 d=-0 c=1 E", "1[a,b] 1[a,b]");
    plain("d", "a=0 b=0 d=-0 buff.x_2.up=inf E a=1 b=inf c=-1 e=3 E", "-0[d] -0[d]");
    plain("(a)", "a=-inf d=0 e=3 buff.x_2.up=0.5 floor=-1 E d=3 e=7 a=-0 b=1000000000.5 E", "-inf[a] -0[a]");
}

#[test]
fn random_optimized() {
    analyzed("+a&a|b||(e)>?c>?10^^c&c+a~>d", "b=nan c=inf d=7 buff.x_2.up=-2.5 floor=-0 E E b=-1 O k E d=0.5 b=-inf E o k E", "1[a,a,a,b,c,c,c,d,e] 1[a,a,a,b,c,c,c,d,e] varies 1[a,a,a,b,c,c,c,d,e] 1[a,a,a,b,c,c,c,d,e] varies 1[b]");
    analyzed("buff.x_2.up==e%d<=a", "b=-0.5 c=2 d=7 e=7 floor=-2.5 E E d? d=2 d=-2.5 o k E E o k E", "1[a,buff.x_2.up,d,e] 1[a,buff.x_2.up,d,e] varies 1[a,buff.x_2.up,d,e] 1[a,buff.x_2.up,d,e] varies 1[a,buff.x_2.up,d,e]");
    analyzed("2", "a=inf b=-inf c=1 d=0 e=inf floor=1 Ceil=2 E e! b=3 E E o k E", "2[] 2[] 2[] const 2[]");
    analyzed("d<=e|@a&&-c&&b", "a=1 b=0.5 buff.x_2.up=-2.5 floor=0.5 d=7 c=2 o k e=0.5 e? E E o k E", "varies 1[a,b,c,d,e] 1[a,b,c,d,e] varies 1[a,b,c,d,e]");
    analyzed("1.", "a=3 b=7 e=0.5 floor=3 Ceil=1e9 E E E o k a=0.5 c=1e9 E o k E", "1[] 1[] 1[] const 1[] const 1[]");
    analyzed("((b))", "a=3 b=1000000000.5 d=inf floor=1 E E E E b! b! E o k E", "1000000000.5[b] 1000000000.5[b] 1000000000.5[b] 1000000000.5[b] 1000000000.5[b] const 1000000000.5[b]");
    analyzed("e", "c=0.5 d=0 buff.x_2.up=nan floor=2 d=0 a=1e9 E b=1 E o k E", "0[e] 0[e] varies 0[e]");
    analyzed("d&e%%b||a", "a=1e9 d=-1 buff.x_2.up=0 floor=-inf Ceil=3 E d=inf E o k E", "1[a,b,d,e] 1[a,b,d,e] varies 1[b,d,e]");
    analyzed("10~<a&&d&a^^(b)", "a=-2.5 b=7 e=7 floor=0 Ceil=-0 E E O k e=-0 E E a! E e=1e9 e=inf b=-inf O k E o k E", "1[a,a,b,d] 1[a,a,b,d] varies 1[a,a,b,d] 1[a,a,b,d] 1[a,a,b,d] varies -inf[b] varies -inf[b]");
    analyzed("(0.1&&a%b^a|e*b~!=e)", "a=nan b=1 c=-0 d=inf buff.x_2.up=-0 floor=7 Ceil=-1 O k d! d=-inf E b=7 a=-2.5 E O k e=0.5 E o k E", "varies 1[a,a,b,b,e,e] 1[a,a,b,b,e,e] varies 1[a,a,b,b,e,e] varies 1[b,e,e]");
    analyzed("3^10", "a=2 c=-inf buff.x_2.up=7 Ceil=-inf E O k c=-2.5 e! E e=0 e=2 d? E E b? E o k E", "0[] const 0[] 0[] 0[] 0[] const 0[]");
    analyzed("!e^c&d", "a=inf b=3 c=inf d=0.5 buff.x_2.up=nan Ceil=1000000000.5 c=3 E e=1 E o k E", "0[c,d,e] 1[c,d,e] varies 1[c,d,e]");
    analyzed("!(b<b^^0||3)", "a=-0 c=inf d=0.5 e=0 floor=1 E E b=0.5 E O k a=-inf e=1000000000.5 a=0 b=1000000000.5 E o k E", "0[b,b] 0[b,b] 0[b,b] const 0[] const 0[]");
    analyzed("@e!=a^a^^a~>=d&0.3", "c=1 d=2 e=0 buff.x_2.up=0 Ceil=-2.5 a! o k a=1 E o k E", "varies 0[d,e] varies 0[d,e]");
    analyzed("buff.x_2.up&&e^^d", "a=7 d=-1 buff.x_2.up=-1 O k E O k E E e! O k O k E O k E e! e=7 E E o k E", "varies 1[buff.x_2.up,d,e] varies 1[buff.x_2.up,d,e] 1[buff.x_2.up,d,e] varies varies -1[d] varies -1[d] -1[d] -1[d] varies -1[d]");
    analyzed("+floor(a)", "a=-2.5 b=2 c=1000000000.5 d=3 e=1 buff.x_2.up=1000000000.5 floor=0 Ceil=2 E e=0 a=1e9 e! d=1000000000.5 c! E b=0.5 E E o k E", "-3[a] 1000000000[a] 1000000000[a] 1000000000[a] varies 1000000000[a]");
    analyzed("c^e^d~=007", "c=7 d=-inf e=1000000000.5 floor=0 Ceil=0.5 O k E O k E a=inf e=-inf E O k O k O k E E E o k E", "varies 0[c,d,e] varies 0[c,d,e] 0[c,d,e] varies varies varies 0[c,d,e] 0[c,d,e] 0[c,d,e] varies 0[c,d,e]");
    analyzed("!a&&c&d^^d=e<?e|b~>c", "a=2 b=-0.5 d=-2.5 buff.x_2.up=-inf floor=0 Ceil=-inf E b=2 E e=1e9 c=2 c=-0.5 E o k E", "0[a,b,c,c,d,d,e,e] 1[a,b,c,c,d,d,e,e] 1[a,b,c,c,d,d,e,e] varies 1[b,c]");
    analyzed("e~!=d+1000000001>c&&e", "c=-0 d=inf e=3 buff.x_2.up=nan floor=1000000000.5 Ceil=1e9 b=0 E E d=1000000000.5 b=1e9 d=3 E E o k E", "1[c,d,e,e] 1[c,d,e,e] 1[c,d,e,e] 1[c,d,e,e] varies 1[c,d,e,e]");
    analyzed("!a", "a=nan c=-1 e=3 buff.x_2.up=-1 floor=-inf Ceil=-1 e! b=7 b=-2.5 E d? O k c! O k e=1e9 e! b=-0.5 E o k E", "0[a] varies varies 0[a] varies 0[a]");
    analyzed("3", "a=nan b=0.5 c=0 buff.x_2.up=1000000000.5 floor=3 Ceil=-0.5 E e=1000000000.5 c=-1 b! E e! o k e! O k a=nan E a=nan E o k E", "3[] 3[] const const 3[] 3[] const 3[]");
    analyzed("1&d~<=d", "a=-0.5 b=1e9 c=-2.5 d=-2.5 floor=inf Ceil=nan c=1000000000.5 E d? E a=1e9 E c! e! O k d=1e9 E a=1e9 E o k E", "1[d,d] 1[d,d] 1[d,d] varies 1[d,d] 1[d,d] varies 1[d,d]");
    analyzed("(e)&&007||e~<e&&a>?c", "a=7 c=nan d=3 e=-1 buff.x_2.up=0.5 floor=0 Ceil=-1 b=inf a=1000000000.5 a=3 E d=inf c! b=0 e=-inf E o k E", "1[a,c,e,e,e] 1[a,c,e,e,e] varies 1[e]");
    analyzed("(b||b)", "d=0.5 e=1e9 buff.x_2.up=-0 Ceil=-2.5 b=1e9 E O k E b=-inf e=-inf O k e=nan E E o k E", "1[b,b] varies 1[b,b] varies 1[b,b] 1[b,b] varies 1[b]");
    analyzed("c~>=e*(c)", "a=-inf d=3 buff.x_2.up=nan floor=0 Ceil=2 O k o k a? E a=nan d=0 d=7 b=-1 e! c? c! c! e=nan E E o k E", "varies varies 0[c,c,e] 0[c,c,e] 0[c,c,e] varies 0[c,c,e]");
    analyzed("c+b+d", "a=inf b=1e9 d=1000000000.5 e=-2.5 buff.x_2.up=0.5 floor=0 d=0 E O k d=0 b=0.5 b! b=-inf o k O k O k b=-1 d=-0 E o k E", "1000000000[b,c,d] varies varies varies varies -inf[c,d] varies -inf[c,d]");
    analyzed("b", "a=0 b=-1 e=2 buff.x_2.up=3 floor=1e9 Ceil=7 c=1000000000.5 E b=-2.5 b=7 E d! d=-0.5 o k e=1 e=inf o k E E o k E", "-1[b] 7[b] varies varies 7[b] 7[b] varies 7[b]");
    analyzed("((e>=c))", "a=nan c=1000000000.5 d=1e9 e=1000000000.5 buff.x_2.up=0 floor=3 Ceil=0.5 E d! a=3 d=inf E a=-1 E o k E", "1[c,e] 1[c,e] 1[c,e] varies 1[c,e]");
    analyzed("(floor)%%e<=a", "c=-inf d=-0.5 floor=-2.5 E a? d=3 a=1e9 E o k E", "0[a,e,floor] 0[a,e,floor] varies 0[a,e,floor]");
    analyzed("(a>?Ceil)", "a=nan e=-0 buff.x_2.up=-inf floor=-0.5 Ceil=7 O k e=0.5 d=inf a=1000000000.5 c=-inf E c=3 a=inf a=-2.5 b=1e9 e=-1 O k e=3 O k E o k E", "varies 7[Ceil,a] varies varies -2.5[Ceil,a] varies -2.5[Ceil,a]");
    analyzed("e", "a=-0 d=2 buff.x_2.up=2 floor=1000000000.5 Ceil=1e9 E d=-inf c=-0 o k d=0.5 d=-2.5 O k E b=7 E o k E", "0[e] varies varies 0[e] 0[e] varies 0[e]");
    analyzed("floor(c)", "a=3 c=2 d=3 buff.x_2.up=1e9 floor=1e9 E E E a=-1 E a=inf a=nan e? E O k b! d=2 a=-inf b=-1 E o k E", "2[c] 2[c] 2[c] 2[c] 2[c] varies 2[c] varies 2[c]");
    analyzed("d", "a=-0 b=0.5 e=0.5 buff.x_2.up=0.5 floor=1 Ceil=3 d=1000000000.5 e=0 e! E o k E", "1000000000.5[d] varies 1000000000.5[d]");
    analyzed("(c)", "a=1e9 b=nan c=0.5 d=1000000000.5 e=inf floor=-inf Ceil=-0.5 a! E o k a=0.5 c=inf E E O k c? e=inf a=nan E o k E", "0.5[c] varies inf[c] inf[c] varies inf[c] varies inf[c]");
    analyzed("-e", "c=inf e=1000000000.5 Ceil=-2.5 b=2 E e=2 O k o k o k e! b! a=3 o k c=2 E o k E", "-1000000000.5[e] varies varies varies varies -2[e] varies -2[e]");
    analyzed("-d!=a^e<=CEIL(a)", "b=-1 d=-1 buff.x_2.up=2 floor=1e9 Ceil=-1 b=-1 e=1 E o k E", "1[a,a,d,e] varies 1[a,a,d,e]");
    analyzed("@1000000000^a||e", "b=0.5 c=inf d=-1 e=-0 buff.x_2.up=-2.5 floor=nan Ceil=0.5 E o k E d=1000000000.5 O k E e! d? E b=0.5 E b=-0.5 b=1 E o k E", "1[a,e] varies 1[a] varies 1[a] 1[a] 1[a] 1[a] varies 1[a]");
    analyzed("CEIL(e~>=b)", "a=0.5 b=-inf c=1e9 e=-2.5 Ceil=3 c=7 O k e=3 c=-1 O k e=0 E o k E", "varies varies 1[b,e] varies 1[b,e]");
    analyzed("!e&0+b^^d|d", "a=7 b=0 d=0.5 floor=nan Ceil=1e9 a=0 c! d=0.5 d=2 e=-2.5 b=-2.5 E o k E", "1[b,d,d,e] varies 1[d,e]");
    analyzed("Floor((b<1.))", "a=-0.5 c=-1 d=-0.5 e=inf floor=-2.5 c=-0.5 b! E E c=1000000000.5 E O k E o k E", "1[b] 1[b] 1[b] const 1[] const 1[]");
    analyzed("Ceil", "a=-1 b=-inf c=-0.5 d=-2.5 buff.x_2.up=-2.5 Ceil=2 o k e=-inf e? b=7 a! e=2 E E E o k E", "varies 2[Ceil] 2[Ceil] 2[Ceil] varies 2[Ceil]");
    analyzed("d", "c=1000000000.5 Ceil=0.5 b=3 c? E O k o k b=-2.5 a=2 o k a! c=-1 E o k E", "0[d] varies varies varies 0[d] varies 0[d]");
    analyzed("c=a", "a=0 b=0 c=0.5 e=-inf floor=2 Ceil=7 e! E E o k E", "0[a,c] 0[a,c] varies 0[a,c]");
    analyzed("c", "a=nan b=-2.5 e=-0 buff.x_2.up=-0.5 floor=3 Ceil=1e9 b=0.5 d! c=3 e=7 E c=-0.5 o k a=1e9 c=-0.5 E o k E", "3[c] varies -0.5[c] varies -0.5[c]");
    analyzed("ceil(a)>=!b", "a=1000000000.5 c=-2.5 e=-2.5 buff.x_2.up=1 floor=2 Ceil=1000000000.5 c! a? b! E o k E", "1[a,b] varies 1[a]");
    analyzed("0.1*e&&1000000001>?10%%c", "b=7 c=1 e=-2.5 floor=0.5 Ceil=1e9 c! E E a! a=-2.5 c=1 a? b=inf E e=-2.5 E E o k E", "0[c,e] 0[c,e] 0[c,e] 0[c,e] 0[c,e] const 0[]");
    analyzed("b^floor^^(d)", "a=0.5 b=0 d=-1 buff.x_2.up=inf Ceil=2 b? d! E b=0 c? E E b=3 E o k E", "1[b,d,floor] 1[b,d,floor] 1[b,d,floor] 0[b,d,floor] varies 0[b,floor]");
    analyzed("2", "b=-0.5 c=3 d=-inf e=1 buff.x_2.up=-0 floor=0 O k O k c! b=-inf o k c=-inf e=1e9 d=-2.5 d=-0.5 E o k E", "const const const 2[] const 2[]");
    analyzed("-e~<=a^^0.5", "a=-0.5 b=-1 e=-0.5 buff.x_2.up=-2.5 c=2 E b! d=1000000000.5 c=-0.5 O k E o k b=nan E o k E", "1[a,e] varies 1[a,e] varies 1[a,e] varies 1[a,e]");
    analyzed("+d|0.5", "a=-2.5 b=-0.5 d=-0 e=nan Ceil=-2.5 O k E E o k E", "const 1[] 1[] const 1[]");
    analyzed("((b^^b)~<=e>@c)", "a=1e9 c=3 e=-0 buff.x_2.up=inf floor=-2.5 Ceil=-0.5 d=-0.5 b=-0 c=1 o k E o k E", "varies 0[b,b,c,e] varies 0[b,b,c,e]");
    analyzed("!1000000000&&e", "a=3 b=0 d=nan e=-0 buff.x_2.up=3 floor=-inf E e=0 E E O k E E a! E O k O k c=2 O k E o k E", "0[e] 0[e] 0[e] const 0[] 0[] 0[] const const const 0[] const 0[]");
    analyzed("(+@buff.x_2.up)", "b=-inf c=7 e=nan buff.x_2.up=-0.5 a! d=-1 E c=7 c! E e=-inf E a=nan E e=nan o k e! E o k E", "Tree");
    analyzed("!(10==007)&buff.x_2.up", "a=-0 b=3 e=inf buff.x_2.up=-2.5 floor=-1 Ceil=-0.5 a! e=3 a=nan b=3 c=7 E E o k E", "1[buff.x_2.up] 1[buff.x_2.up] varies 1[buff.x_2.up]");
    analyzed("floor(CEIL(e))>?e||b^e~<a%(d~<=b)", "b=1e9 c=3 floor=1e9 Ceil=-2.5 O k c=1 o k E c=nan E b=inf O k E a=1 c! E O k e! E o k E", "varies varies 1[a,b,b,d,e,e,e] 1[a,b,b,d,e,e,e] varies 1[a,b,b,d,e,e,e] 0[a,b,b,d,e,e,e] varies 0[a,b,b,d,e,e,e] varies 0[a,b,b,d,e,e,e]");
    analyzed("d^d||b%a|c+c||buff.x_2.up|d<floor(CEIL(0&c))", "b=0.5 c=1000000000.5 d=-0.5 e=1 Ceil=-2.5 e=-0 E a=-0 d=1e9 c=inf E b=0 e=-1 d=3 b=1e9 a=nan c=7 a=0 O k E o k E", "1[a,b,buff.x_2.up,c,c,c,d,d,d] 1[a,b,buff.x_2.up,c,c,c,d,d,d] varies 1[a,b,buff.x_2.up,c,c,d,d,d] varies 1[a,b]");
    analyzed("c-2^^e~>=buff.x_2.up", "a=-2.5 e=-0 buff.x_2.up=-0.5 floor=-0.5 b=3 E e=-1 E E d=-0.5 d=0.5 E E o k E", "0[buff.x_2.up,c,e] 1[buff.x_2.up,c,e] 1[buff.x_2.up,c,e] 1[buff.x_2.up,c,e] 1[buff.x_2.up,c,e] varies 1[buff.x_2.up,c,e]");
    analyzed("d>(1.)|b=1.", "b=nan d=nan e=1 floor=nan d=-1 E E E o k E", "0[b,d] 0[b,d] 0[b,d] varies 0[b,d]");
    analyzed("a", "a=0.5 b=1 d=-0 e=1e9 floor=1e9 Ceil=-0.5 o k c=1000000000.5 o k E E E c=1 E o k E", "varies varies 0.5[a] 0.5[a] 0.5[a] 0.5[a] varies 0.5[a]");
    analyzed("((c))", "a=1e9 c=1000000000.5 d=nan e=nan buff.x_2.up=3 d=-1 o k e? b! E E e! E o k o k O k E E E o k E", "varies 1000000000.5[c] 1000000000.5[c] 1000000000.5[c] varies varies varies 1000000000.5[c] 1000000000.5[c] 1000000000.5[c] varies 1000000000.5[c]");
    analyzed("(e)", "a=1 b=0 c=3 d=-1 e=-0.5 buff.x_2.up=-0.5 a=-2.5 d=1 E E b=1 E e! E o k E", "-0.5[e] -0.5[e] -0.5[e] -0.5[e] const -0.5[e]");
    analyzed("((b)!=+c%(a)+d~>=e)", "b=3 c=-2.5 Ceil=-1 e=2 O k O k E E o k E E E c! E o k E", "varies varies 0[a,b,c,d,e] 0[a,b,c,d,e] varies 0[a,b,c,d,e] 0[a,b,c,d,e] 0[a,b,c,d,e] 0[a,b,c,d,e] varies 0[a,b,c,d,e]");
    analyzed("e", "a=0.5 c=-inf d=0.5 e=-1 buff.x_2.up=-0.5 floor=-0.5 E O k a=0.5 E o k E", "-1[e] varies -1[e] varies -1[e]");
    analyzed("c+Floor(a)^c-0|d&&c", "b=nan c=3 d=3 e=-1 buff.x_2.up=1e9 floor=0.5 Ceil=0.5 e=nan c=-1 a=1000000000.5 c=1e9 E O k o k E a=3 E o k E", "1[a,c,c,c,d] varies varies 1[c,d] 1[c,d] varies 1[c,d]");
    analyzed("e^^1.<=0.3<=c&0.3", "b=nan c=0.5 d=inf buff.x_2.up=-1 floor=3 Ceil=2 e=1e9 b=nan d=1e9 d=-2.5 O k E e! a=-0 O k b=3 E E o k E", "varies 0[c,e] varies 0[c] 0[c] varies 0[c]");
    analyzed("(c~<=1.-e*ceil(-a))", "a=-inf e=3 floor=inf Ceil=-0 E b=inf b=2 E d=1 o k E o k E", "0[a,c,e] 0[a,c,e] varies 0[a,c,e] varies 0[a,c,e]");
    analyzed("a~<1", "a=inf c=0 d=-inf floor=nan Ceil=-1 c! E E O k e=-2.5 E a! a=inf E E o k E", "0[a] 0[a] varies 0[a] 0[a] 0[a] const 0[]");
    analyzed("+(e!=d)>?(-e^^-b)", "a=7 b=1000000000.5 c=1000000000.5 d=-1 e=nan floor=nan Ceil=-0 d=-0.5 d=7 b? E o k E", "0[b,d,e,e] varies 0[b,d,e,e]");
    analyzed("!b", "a=2 b=-0 c=-inf d=-0.5 Ceil=0.5 c=nan E o k b=2 E O k O k E o k E", "1[b] varies 0[b] varies varies 0[b] varies 0[b]");
    analyzed("(007)", "a=-inf b=1000000000.5 c=-0 d=-2.5 e=nan buff.x_2.up=-2.5 floor=-0 e! c=2 O k a=1000000000.5 O k b=1e9 O k E E E o k E a=inf E o k E", "const const const 7[] 7[] 7[] const 7[] 7[] const 7[]");
    analyzed("(d~<b)", "a=7 b=nan c=0.5 d=nan e=-0.5 floor=2 Ceil=3 e=1e9 b=-0 e=-1 b=1000000000.5 d=-0.5 b=-0 a=3 e? E b=-1 e=inf d=3 e=7 b=-2.5 E o k E", "1[b,d] 0[b,d] varies 0[b,d]");
    analyzed("((c||d~>=0.1%e))", "a=1e9 b=0 c=7 d=-0 e=nan buff.x_2.up=2 Ceil=1 O k a=7 c=1000000000.5 e=nan a! E o k E", "varies 1[c,d,e] varies 1[c]");
    analyzed("CEIL(!b~!=(a))", "b=2 d=0 buff.x_2.up=2 Ceil=inf E c! e=-2.5 a=0.5 E c=-0 a=-1 a=3 c=-0 o k E c? E E o k E", "1[a,b] 1[a,b] varies 1[a,b] 1[a,b] 1[a,b] varies 1[a,b]");
    analyzed("(-d)&(e=Ceil)", "a=nan b=-0 c=1e9 d=inf buff.x_2.up=-0.5 floor=3 Ceil=1e9 O k E a? c=-1 E E b=inf O k E o k E", "varies 0[Ceil,d,e] 0[Ceil,d,e] 0[Ceil,d,e] varies 0[Ceil,d,e] varies 0[Ceil,e]");
    analyzed("d^^1000000000^e|b~>=Floor(c)||e&e", "a=-0.5 c=-inf d=3 e=1e9 floor=-0 Ceil=2 o k b=-2.5 a! e=-1 O k o k c! E E o k E", "varies varies varies 1[d,e] 1[d,e] varies 1[d,e]");
    analyzed("(b)~>=a>?b", "a=1 c=inf d=-0.5 e=2 buff.x_2.up=3 floor=-2.5 Ceil=0 d! o k o k a=1e9 d? c=2 o k c=2 d=0 E o k E", "varies varies varies 0[a,b,b] varies 0[a,b,b]");
    analyzed("(e^c>?!2)", "a=nan d=-0.5 buff.x_2.up=-0.5 floor=1e9 O k E e=1e9 E E b! d? E O k a=7 a! E o k E", "varies 0[c,e] 1[c,e] 1[c,e] 1[c,e] varies 1[c,e] varies 1[c,e]");
    analyzed("(c)&&(a)<=(e)|!0.3&-d", "a=-1 b=-0 c=1 d=7 e=1000000000.5 floor=0.5 Ceil=-2.5 e=-1 b=2 c=nan c=1 E o k E", "1[a,c,d,e] varies 1[a,c,e]");
    analyzed("!d|007^c||0.3~>floor!=b+c&d~<1%%10", "a=1 b=-0.5 buff.x_2.up=7 floor=inf a=nan d=2 E o k E", "1[b,c,c,d,d,floor] varies 1[c]");
    analyzed("Floor(a<d~!=ceil(d))", "a=-inf c=1 buff.x_2.up=-inf floor=-1 Ceil=-0.5 b! o k E o k E", "varies 1[a,d,d] varies 1[a,d,d]");
}

#[test]
fn random_optimized_logic() {
    analyzed("b&d&(b)", "a=-0.5 d=3 e=-0 buff.x_2.up=-1 floor=2 e=1000000000.5 b? E o k E", "0[b,b,d] varies 0[b]");
    analyzed("(e)", "a=7 b=1e9 c=1000000000.5 e=2 Ceil=nan d=0 b=-1 E a=0 E o k E", "2[e] 2[e] varies 2[e]");
    analyzed("(d)", "a=nan b=-1 d=7 buff.x_2.up=-2.5 E E a=-1 d! b=inf a=7 O k b=-inf a=-0.5 E E o k E", "7[d] 7[d] const 7[d] 7[d] const 7[d]");
    analyzed("a^^a||(b)", "a=1e9 b=1 d=1 e=nan buff.x_2.up=0 floor=-0.5 E E O k E b! E c=-0.5 O k E o k E", "1[a,a,b] 1[a,a,b] varies 1[a,a,b] 1[a,a,b] const 1[] const 1[]");
    analyzed("!d|2.75&c|b^e", "a=2 b=0.5 c=-2.5 d=inf buff.x_2.up=-1 c? E a=1000000000.5 E o k E", "1[b,c,d,e] 1[b,c,d,e] varies 1[c]");
    analyzed("a", "b=-0 c=1 d=-2.5 e=0 floor=1000000000.5 Ceil=0 E E E E E o k E", "0[a] 0[a] 0[a] 0[a] 0[a] varies 0[a]");
    analyzed("(((0.3)))~=c|1000000000^^e^c^b", "a=-0 b=1 c=1e9 d=inf e=-1 buff.x_2.up=inf floor=-2.5 Ceil=1 a=1 d! d=nan o k b=inf E o k E", "varies 0[b,c,c,e] varies 0[b,c,c,e]");
    analyzed("c", "a=-2.5 b=-1 c=-1 d=2 e=-inf buff.x_2.up=1e9 floor=1000000000.5 Ceil=1 o k e=-inf d=1 e=3 o k d=nan a! E o k E", "varies varies -1[c] varies -1[c]");
    analyzed("3&&1000000001", "a=inf b=-1 c=1e9 d=inf e=1 buff.x_2.up=nan floor=inf E a=3 E E o k E", "1[] 1[] 1[] const 1[]");
    analyzed("(Floor(c)&c)", "a=1 b=nan c=-0 d=3 e=-0 buff.x_2.up=2 Ceil=1000000000.5 E E c=0 a=-2.5 E E E E o k E", "0[c,c] 0[c,c] 0[c,c] 0[c,c] 0[c,c] 0[c,c] varies 0[c]");
    analyzed("c", "c=inf d=7 e=nan buff.x_2.up=-1 floor=inf E a=-2.5 o k E o k E", "inf[c] varies inf[c] varies inf[c]");
    analyzed("(a&a)&a|b^^e&c", "a=1e9 b=1 c=-0 d=nan e=1 buff.x_2.up=0.5 floor=3 c? E E o k E", "1[a,a,a,b,c,e] 1[a,a,a,b,c,e] varies 1[a,a,a]");
    analyzed("ceil(a|c)", "a=nan c=-0.5 buff.x_2.up=3 floor=2 a! b! E E E E e=0.5 d=inf c=-2.5 a=-inf E c=2 E o k E", "1[a,c] 1[a,c] 1[a,c] 1[a,c] 1[a,c] 1[a,c] const 1[]");
    analyzed("(0.5)||1.||a", "a=1e9 b=0.5 c=-inf d=1e9 e=1e9 floor=7 Ceil=3 d=3 E b=2 E e=-1 E c=-0.5 E E b=nan E o k E", "1[a] 1[a] 1[a] 1[a] 1[a] 1[a] const 1[]");
    analyzed("@@c^+e^^e^^c", "a=-2.5 b=1e9 c=inf d=3 e=1 buff.x_2.up=-2.5 floor=-0 Ceil=2 b=-1 b=0 O k E E e=-0.5 E o k E", "Tree");
    analyzed("c|b&007^c", "a=1 b=0 c=inf d=1e9 Ceil=1 b=3 a? d=3 E E o k E", "1[b,c,c] 1[b,c,c] varies 1[c]");
    analyzed("-0.1&2.75~!=c&c^(b^^1)", "b=inf d=3 e=-0 buff.x_2.up=-2.5 floor=1000000000.5 E c! c! a=1e9 E d! E o k E", "0[b,c,c] 0[b,c,c] 0[b,c,c] varies 0[b]");
    analyzed("a||b&&e^b^e||2.75|d&a", "a=-1 c=3 e=0 buff.x_2.up=1 Ceil=-0 E E O k d=-inf o k e=1e9 b=1000000000.5 a! c=0 a! c=3 e=7 a=0 O k E o k E", "1[a,a,b,b,d,e,e] 1[a,a,b,b,d,e,e] const const const 1[] const 1[]");
    analyzed("((1000000001)&&c|0.1)", "a=inf b=-1 c=3 d=1 e=-1 Ceil=0 a=inf O k E O k o k a=2 c=-0 e=inf E o k E", "const 1[] const const 1[] const 1[]");
    analyzed("ceil((c&0))", "d=-0.5 e=3 buff.x_2.up=nan Ceil=-1 E c=3 E o k O k E d=7 E o k E", "0[c] 0[c] const const 0[] 0[] const 0[]");
    analyzed("Ceil^Floor(e^c^^d)", "a=inf b=-2.5 c=-inf d=7 e=3 floor=inf Ceil=-0 e=-0.5 c=-0 e=nan a=nan O k E a=1000000000.5 E o k E", "varies 0[Ceil,c,d,e] 0[Ceil,c,d,e] varies 0[Ceil,c,d,e]");
    analyzed("c^^e-b^^0.1^^@CEIL(b)^^c^d", "a=-inf b=2 d=3 floor=0.5 Ceil=7 o k e? e=-2.5 e? E E o k E", "varies 0[b,b,c,c,d,e] 0[b,b,c,c,d,e] varies 0[b,b,c,c,d,e]");
    analyzed("@!b", "a=1 c=inf d=2 e=3 buff.x_2.up=inf floor=-1 Ceil=0 E E O k E o k E", "Tree");
    analyzed("a", "a=1e9 b=1000000000.5 d=0 e=inf buff.x_2.up=-1 b! d=1 E o k E", "1000000000[a] varies 1000000000[a]");
    analyzed("d^floor>=1.^b", "b=2 c=1 d=inf e=1e9 floor=-0.5 a=3 E d=7 a! c=3 E E o k E", "0[b,d,floor] 0[b,d,floor] 0[b,d,floor] varies 0[b,d,floor]");
    analyzed("0.1&&a", "c=inf d=nan e=1000000000.5 floor=-2.5 E E O k c! O k e=0.5 d=nan O k a=-0 d=-0 E o k E", "0[a] 0[a] varies varies varies 0[a] varies 0[a]");
    analyzed("!d^c^+(e)&Ceil+c||2&1.||c&&buff.x_2.up&e", "a=-0.5 b=3 c=-1 d=-1 buff.x_2.up=3 floor=nan b=1e9 o k E a=nan e! d=-2.5 E o k E", "const 1[] 1[] const 1[]");
    analyzed("!a&&e", "c=-2.5 d=nan e=-2.5 buff.x_2.up=-0 floor=0 Ceil=nan d? e=inf o k O k E E a=-0 e? b=-0 b=7 E E o k E", "varies varies 1[a,e] 1[a,e] 1[a,e] 1[a,e] varies 1[a,e]");
    analyzed("(+(b))&c^@a||@2^e^a", "b=-inf c=nan d=-2.5 e=-1 buff.x_2.up=3 floor=3 Ceil=-1 E b=nan d=7 e! a=nan E o k b! c! E o k E", "1[a,a,b,c,e] 1[a,a,b,c,e] varies 1[a,a,b,c] varies 1[a,a,b,c]");
    analyzed("0.1", "a=3 b=7 d=3 buff.x_2.up=nan floor=0.5 d! E c=-inf b=-0 O k b=-0.5 E o k E", "0.1[] const 0.1[] const 0.1[]");
    analyzed("e", "a=0.5 b=3 c=1e9 floor=0.5 b=1 d=nan O k E O k E E e=7 a=3 b=3 d! a=1 E o k E", "varies 0[e] varies 0[e] 0[e] 7[e] varies 7[e]");
    analyzed("-CEIL(e)!=a|0.5", "a=nan b=inf d=-0.5 e=nan buff.x_2.up=1000000000.5 floor=-1 E E E O k E E O k a! E o k E", "1[a,e] 1[a,e] 1[a,e] const 1[] 1[] const 1[] const 1[]");
    analyzed("+(b)||e||1000000001||d^^e<?c&&c", "a=-2.5 b=nan c=-inf buff.x_2.up=1e9 Ceil=inf E a=0 c! c! E o k E", "1[b,c,c,d,e,e] 1[b,c,c,d,e,e] const 1[]");
    analyzed("(a&e|a&&a)", "a=0.5 b=-2.5 c=0.5 d=7 e=1e9 buff.x_2.up=1 floor=-2.5 e=-2.5 c=1000000000.5 O k c! a=-0.5 E b=-inf E E c=1000000000.5 O k d=2 E o k E", "varies 1[a,a,a,e] 1[a,a,a,e] 1[a,a,a,e] varies 1[a,a,a,e] varies 1[a,e]");
    analyzed("(buff.x_2.up)", "a=7 b=7 d=nan e=7 buff.x_2.up=1 Ceil=1 e=0 O k E E c=-2.5 E E a=0 a=nan E o k O k o k O k E o k E", "varies 1[buff.x_2.up] 1[buff.x_2.up] 1[buff.x_2.up] 1[buff.x_2.up] 1[buff.x_2.up] varies varies varies varies 1[buff.x_2.up] varies 1[buff.x_2.up]");
    analyzed("(a^^0.5)", "a=0.5 b=nan c=0 e=3 buff.x_2.up=3 floor=3 d=7 a=0 e=1000000000.5 E c=3 d=-2.5 e=0.5 c=0.5 E O k o k E o k E", "1[a] 1[a] varies varies 1[a] varies 1[a]");
    analyzed("--d&&a", "a=2 b=-0.5 c=-2.5 d=2 e=0 floor=1000000000.5 e=inf d! E o k E", "Tree");
    analyzed("e|((d))", "a=1000000000.5 b=3 d=-1 buff.x_2.up=inf floor=-0 Ceil=-2.5 E E E o k E", "1[d,e] 1[d,e] 1[d,e] varies 1[d]");
    analyzed("@c||b", "b=0.5 c=0 d=3 e=1e9 buff.x_2.up=0 floor=-2.5 Ceil=nan E E a=nan O k O k O k E o k E", "1[b,c] 1[b,c] varies varies varies 1[b,c] varies 1[b]");
    analyzed("b^^b<?e", "a=1e9 c=-2.5 d=0.5 floor=-1 Ceil=-inf c=-0 E O k d=1000000000.5 o k E E c=-0.5 E a! E a! d=3 E o k E", "0[b,b,e] varies varies 0[b,b,e] 0[b,b,e] 0[b,b,e] 0[b,b,e] 0[b,b,e] varies 0[b,b,e]");
    analyzed("(b&a)&&e", "a=nan b=1 e=-0.5 floor=0.5 Ceil=1000000000.5 a=0.5 O k E E b=1 c=-1 E d=1000000000.5 a! a! E a=-0 E a=inf E o k E", "varies 1[a,b,e] 1[a,b,e] 1[a,b,e] 1[a,b,e] 0[a,b,e] 1[a,b,e] varies 1[b,e]");
    analyzed("-(1000000001)^1000000001&&c&e^^e|d&&a", "b=inf c=1 d=-0.5 e=1e9 buff.x_2.up=2 floor=1000000000.5 E E O k E E o k E", "1[a,c,d,e,e] 1[a,c,d,e,e] varies 1[a,c,d,e,e] 1[a,c,d,e,e] varies 1[c,e,e]");
    analyzed("1000000000|e|e&&(e)^-e", "a=0 b=-1 c=2 d=nan e=1e9 buff.x_2.up=nan floor=1 d=0.5 c=-1 c=inf E E O k b=-1 O k o k E E E c=-1 E o k E", "1[e,e,e,e] 1[e,e,e,e] const const const 1[] 1[] 1[] 1[] const 1[]");
    analyzed("+e&d|c||b", "a=7 b=-1 c=3 e=2 floor=-0 Ceil=1000000000.5 e=2 O k c=-1 E d=inf e=2 E E c=1000000000.5 E o k E E o k E", "varies 1[b,c,d,e] 1[b,c,d,e] 1[b,c,d,e] 1[b,c,d,e] varies 1[b] 1[b] varies 1[b]");
    analyzed("(b)", "a=2 c=3 d=1 buff.x_2.up=1e9 floor=nan Ceil=-2.5 e=0.5 a=-1 c=-inf E e=2 e=nan E e! E o k E", "0[b] 0[b] 0[b] varies 0[b]");
    analyzed("+b^c^d||e&&b^a", "a=-2.5 b=-inf d=-2.5 e=0 buff.x_2.up=1000000000.5 floor=1 Ceil=1e9 E b=inf d=1e9 o k o k E o k E", "1[a,b,b,c,d,e] varies varies 1[a,e] varies 1[a,e]");
    analyzed("(b)&b^^1000000000|e||a&(e)", "a=1e9 b=3 c=7 buff.x_2.up=0 Ceil=2 E E a=-0.5 d=-0 e! O k a=-2.5 a=0.5 c=-1 E E o k E", "0[a,b,b,e,e] 0[a,b,b,e,e] varies 0[b,b] 0[b,b] varies 0[b,b]");
    analyzed("Floor(a^c)|d&&(b)^e^+1000000001", "a=nan b=-0 d=-1 e=inf floor=-0 Ceil=nan c=-2.5 b=3 a? e? E o k E", "1[a,b,c,d,e] varies 1[b,d,e]");
    analyzed("b~!=e|0.1^^d", "a=nan b=2 c=-0.5 e=-0.5 floor=7 d=0.5 E c=0 b=3 e=2 E b=0 e=nan E o k E", "1[b,d,e] 1[b,d,e] 1[b,d,e] varies 1[b,e]");
    analyzed("(c>=e||1&&d)", "a=-0.5 b=nan d=1e9 e=1 buff.x_2.up=0.5 floor=-1 Ceil=-0 c=7 E E e=3 E o k E E O k b=1000000000.5 c=-2.5 b=-inf E E E o k E", "1[c,d,e] 1[c,d,e] 1[c,d,e] varies 1[c,e] 1[c,e] varies 1[c,d,e] 1[c,d,e] 1[c,d,e] varies 1[c,d,e]");
    analyzed("--2.75&&e", "c=3 d=-2.5 e=0 buff.x_2.up=0 Ceil=7 b=1e9 d=inf O k e=0.5 E E o k d=0.5 E o k E", "varies 1[e] 1[e] varies 1[e] varies 1[e]");
    analyzed("2&b&floor(e)&e", "a=0.5 d=1e9 buff.x_2.up=-0 floor=7 Ceil=-0 c? e=1e9 a=-0 O k d=3 a=-0 c=-2.5 e=1000000000.5 O k O k e=-0 E o k E", "varies varies varies 0[b,e,e] varies 0[b]");
    analyzed("e||c&&e||(1&&a)", "d=0 e=-1 buff.x_2.up=0 floor=0.5 Ceil=-0.5 E d=1 O k o k o k E d=-inf E o k E", "1[a,c,e,e] varies varies varies 1[e] 1[e] varies 1[e]");
    analyzed("(0.1)^(a)", "a=inf b=1000000000.5 c=0 d=-0.5 e=1000000000.5 buff.x_2.up=-0.5 floor=nan Ceil=0.5 d=nan b=-0.5 E o k E", "0[a] varies 0[a]");
    analyzed("+e^b&b&(!c)", "b=-0.5 c=-inf d=-0 e=inf Ceil=1e9 e=-inf a=2 E E E O k O k E o k E", "1[b,b,c,e] 1[b,b,c,e] 1[b,b,c,e] varies varies 1[b,b,c,e] varies 1[c,e]");
    analyzed("CEIL(CEIL(d||c)|b)", "a=-2.5 b=0.5 d=7 e=0 buff.x_2.up=-0 Ceil=nan b=0.5 E b=2 O k b=nan O k O k E E o k E", "1[b,c,d] varies varies varies 1[b,c,d] 1[b,c,d] varies 1[d]");
    analyzed("+2^^e||c|buff.x_2.up&++d||b", "a=0.5 c=-0.5 buff.x_2.up=-0 floor=1 Ceil=inf d! E E O k E O k E E o k E", "1[b,buff.x_2.up,c,d,e] 1[b,buff.x_2.up,c,d,e] varies 1[b,c,e] varies 1[b,c,e] 1[b,c,e] varies 1[e]");
    analyzed("(a)&&Floor(0.5)", "b=inf c=0 d=1000000000.5 buff.x_2.up=7 floor=2 E c=-2.5 E E O k E O k e=nan E o k E", "0[a] 0[a] 0[a] const 0[] const 0[] const 0[]");
    analyzed("@b||e^^(2||e)", "a=-0.5 b=-0.5 c=1e9 d=1 e=inf buff.x_2.up=-0.5 Ceil=inf a=1000000000.5 c=nan c! o k e=nan d=-inf b=-0.5 c=inf E o k E", "varies 1[b] varies 1[b]");
    analyzed("(floor|e-+c^a||b&&b^a)", "a=-inf b=inf c=-1 d=-2.5 e=-inf floor=1000000000.5 E c=0 E o k E", "1[a,a,b,b,c,e,floor] 1[a,a,b,b,c,e,floor] varies 1[floor]");
    analyzed("d&0.3^^(1000000000)", "a=2 c=0.5 d=-1 e=3 buff.x_2.up=nan floor=-1 Ceil=0.5 c=-0 O k c! c! E o k E", "varies 0[d] varies 0[d]");
    analyzed("(c&&(2)&(d)&floor(e))", "a=7 b=-inf c=-0.5 d=3 e=-0.5 buff.x_2.up=1 Ceil=1000000000.5 E c=nan d=-0 O k c=-inf E E o k E", "1[c,d,e] varies 0[c,d,e] 0[c,d,e] varies 0[d]");
    analyzed("Ceil&a^007", "b=-0.5 c=3 d=0.5 e=1000000000.5 floor=inf e=1e9 b=0 O k E a! E E c? E e=-0 o k a=0 E o k E", "varies 1[Ceil,a] 1[Ceil,a] 1[Ceil,a] 1[Ceil,a] const 1[] const 1[]");
    analyzed("c||a&c^(0)^0.1", "a=-0 c=-inf d=inf e=0.5 buff.x_2.up=7 floor=3 e! E a=-0 d=0 E E d=nan b=1000000000.5 E E E E o k E", "1[a,c,c] 1[a,c,c] 1[a,c,c] 1[a,c,c] 1[a,c,c] 1[a,c,c] 1[a,c,c] varies 1[c]");
    analyzed("d", "a=0 b=0 c=1e9 buff.x_2.up=-0 floor=1 E a=-0.5 e=7 E o k E", "0[d] 0[d] varies 0[d]");
    analyzed("a&a&&e||d", "c=-1 d=2 e=1000000000.5 buff.x_2.up=-inf floor=1 O k d=1 E e=1 e=1000000000.5 E a=0 O k E E o k E", "varies 1[a,a,d,e] 1[a,a,d,e] varies 1[a,a,d,e] 1[a,a,d,e] varies 1[d]");
    analyzed("(@c^^a)", "a=7 d=-1 e=1e9 buff.x_2.up=1000000000.5 floor=1000000000.5 Ceil=0.5 c=1 d=1e9 E o k e=1000000000.5 E a=0 E o k E", "0[a,c] varies 0[a,c] 1[a,c] varies 1[a,c]");
    analyzed("floor<?007^^b^^(a)*1.&b", "a=-0.5 b=1e9 c=-0.5 buff.x_2.up=1000000000.5 floor=nan Ceil=0 c! o k O k E o k E", "varies varies 1[a,b,b,floor] varies 1[a,b,b,floor]");
    analyzed("d!=b^^a|e", "a=-0.5 b=1 buff.x_2.up=1e9 O k c! O k E c=inf E c=-0.5 E c=0.5 E o k E", "varies varies 0[a,b,d,e] 0[a,b,d,e] 0[a,b,d,e] 0[a,b,d,e] varies 0[a,b,d,e]");
    analyzed("-c&0.3|(0.3|0.5)&e^^0.5^c<=0.1||(a)&&(b)", "a=inf b=1 floor=-0.5 E o k e! O k a! a=-0.5 d=-0 b=-2.5 a! E o k E", "1[a,b,c,c,e] varies varies 1[a,b] varies 1[a,b]");
    analyzed("1000000000^b^a&&e&&-c^b", "a=0 b=1e9 c=1 d=2 e=1000000000.5 buff.x_2.up=-inf c=-1 b=nan E d=0 a=7 E d=-0.5 d=1e9 E o k E", "1[a,b,b,c,e] 0[a,b,b,c,e] 0[a,b,b,c,e] varies 0[a,b,b,c,e]");
    analyzed("(((0.3)))|CEIL((c))", "c=0.5 d=3 buff.x_2.up=2 floor=-0.5 Ceil=-0.5 E b=inf E o k E", "1[c] 1[c] const 1[]");
    analyzed("(b||1|e||floor)", "c=-1 d=7 e=-0.5 b=nan d=-0 e=0.5 E E o k E", "1[b,e,floor] 1[b,e,floor] const 1[]");
    analyzed("floor(a)", "b=-inf c=inf e=-0 buff.x_2.up=3 floor=inf E o k E o k E", "0[a] varies 0[a] varies 0[a]");
    analyzed("(d&b)", "a=inf b=3 c=1 d=-0 e=-0 floor=1000000000.5 Ceil=-0 a=-2.5 e=0.5 d! O k O k E c=-inf E c=inf E o k E e=-inf c=-1 E o k E", "const const 0[] 0[] 0[] const 0[] 0[] const 0[]");
    analyzed("0&d!=(3)", "b=0.5 c=1000000000.5 d=1 buff.x_2.up=3 floor=0.5 b=7 E b=-1 o k a? d=3 d=1e9 O k E E o k E", "0[d] const const 0[] 0[] const 0[]");
    analyzed("(floor((e)))", "a=-0.5 b=0.5 c=7 d=inf e=-1 Ceil=nan E c! c=inf E d=-2.5 E o k c! E b=nan c=-0 a! E E o k E", "-1[e] -1[e] -1[e] varies -1[e] -1[e] -1[e] varies -1[e]");
    analyzed("b||a+a^^0.1^^floor(e|a)", "a=nan c=2 d=1 buff.x_2.up=-inf a! a=inf O k c=1 E o k E", "const 1[] const 1[]");
    analyzed("Floor(1000000001)&10|e", "a=3 b=-1 c=-0.5 d=-2.5 e=1e9 buff.x_2.up=inf floor=-inf Ceil=7 c=-2.5 E E a=3 b=nan a=1 O k O k E o k E", "1[e] 1[e] const const 1[] const 1[]");
    analyzed("(-a)", "a=-0 b=nan c=2 d=nan e=1e9 buff.x_2.up=2 floor=1e9 Ceil=nan a=1 O k c=inf b=1 o k c=nan O k b=nan E E o k E", "varies varies varies -1[a] -1[a] varies -1[a]");
    analyzed("!(b)|(e)", "c=1 d=-1 e=3 floor=-0.5 Ceil=1 E e=-inf E E c! a=1 a=-0 e=-1 c=7 e=1 c? E o k E", "1[b,e] 1[b,e] 1[b,e] 1[b,e] varies 1[b]");
    analyzed("a&!b||a^^0.5", "a=-inf b=2 c=-inf d=1000000000.5 a! E E o k E", "0[a,a,b] 0[a,a,b] varies 0[b]");
    analyzed("c&&c^^(b)&(!10)^^2|b|d|(c^^e)", "a=-inf b=0.5 c=0 d=inf buff.x_2.up=1 floor=-1 a! a=-0.5 d=1 c! c=-1 E c! c=1 o k b=-0 E o k E", "1[b,b,c,c,c,d,e] varies 1[b,e] varies 1[b,e]");
    analyzed("c", "a=-2.5 e=1 buff.x_2.up=2 floor=-inf Ceil=-inf c=-2.5 e=7 E E e=0 a=nan b=3 a=-0.5 O k b=-1 c=7 O k E E o k E", "-2.5[c] -2.5[c] varies varies 7[c] 7[c] varies 7[c]");
    analyzed("Floor(a<=buff.x_2.up)||1.||(c)", "c=nan e=1 buff.x_2.up=7 floor=1 Ceil=0 O k E d=3 a=1e9 E o k E", "const 1[] 1[] const 1[]");
    analyzed("007", "a=0 b=nan c=2 d=2 e=0.5 floor=3 Ceil=-1 E O k a=2 O k c=-0 O k d=1e9 d=3 E e! a=2 O k d=0 c=3 E o k E", "7[] const const const 7[] const 7[] const 7[]");
    analyzed("c", "b=-1 e=-0.5 buff.x_2.up=0.5 floor=nan Ceil=-1 o k e=nan E d=3 e=nan e=0.5 E o k E", "varies 0[c] 0[c] varies 0[c]");
    analyzed("@d^e>?0.1&&CEIL(b|b)", "b=inf c=1e9 e=-0.5 buff.x_2.up=1 e? c=-inf d=1e9 a! e=-inf e=1e9 E O k e=-2.5 E b=3 E c=-1 E o k E", "0[b,b,d,e] varies 0[b,b,d,e] 0[b,b,d,e] 0[b,b,d,e] varies 0[b,d,e]");
    analyzed("a^e&&d%%1000000000", "a=-0.5 e=1 buff.x_2.up=-1 floor=nan a=inf E E E E o k E", "1[a,d,e] 1[a,d,e] 1[a,d,e] 1[a,d,e] varies 1[a,d]");
    analyzed("Ceil&&d^^+c~>=(a&d)", "b=1000000000.5 c=1 d=1e9 e=0.5 floor=inf Ceil=inf e=-1 E O k b=7 d=nan E o k E", "0[Ceil,a,c,d,d] varies 0[Ceil,a,c,d,d] varies 0[Ceil,a,c,d]");
    analyzed("d&c&floor", "a=1000000000.5 b=1000000000.5 e=0.5 buff.x_2.up=-2.5 floor=0 Ceil=1 a? E a=3 a=0 O k b=nan a! E a=-0.5 O k E E o k E", "0[c,d,floor] varies 0[c,d,floor] varies 0[c,d,floor] 0[c,d,floor] varies 0[d]");
    analyzed("e||(b)^^b&&b^^c&&0", "a=1000000000.5 d=0 buff.x_2.up=7 Ceil=-0 O k E e=-2.5 E E O k O k E o k O k d=-0 E o k E", "varies 0[b,b,b,e] 1[b,b,b,e] 1[b,b,b,e] varies varies 1[b,b,b,e] varies varies 1[e] varies 1[e]");
    analyzed("b", "a=3 b=-inf c=-inf e=0.5 buff.x_2.up=inf floor=0.5 Ceil=-0.5 a=1 O k d=-0.5 c! E o k O k a=1 e? E e=2 b=inf E E E o k E", "varies -inf[b] varies varies -inf[b] inf[b] inf[b] inf[b] varies inf[b]");
    analyzed("!d^c|e", "b=2 c=1000000000.5 buff.x_2.up=-1 floor=-inf a=-0.5 O k b=1000000000.5 e=1000000000.5 o k d=-0.5 b=0.5 E O k O k E E E o k E", "varies varies 1[c,d] varies varies 1[c,d] 1[c,d] 1[c,d] varies 1[c,d]");
    analyzed("b&1.&&0&a&d", "b=0 d=-0 e=2 floor=-2.5 Ceil=nan E a! e=0 O k E o k E", "0[a,b,d] const 0[] const 0[]");
    analyzed("((+1))&&!e^^b&&a", "a=0 b=7 d=-0 floor=1000000000.5 Ceil=7 o k a=1e9 b=2 E E E c=inf a! d=-0.5 E o k E", "varies 0[a,b,e] 0[a,b,e] 0[a,b,e] 0[a,b,e] varies 0[a,b,e]");
    analyzed("ceil(b^^2&&d^^(b))", "b=3 d=inf e=2 buff.x_2.up=0 Ceil=7 d! E e=-1 E b=-1 e=3 O k E o k E E E o k E", "1[b,b,d] 1[b,b,d] varies 1[b,b] varies 1[b,b] 1[b,b] 1[b,b] varies 1[b,b]");
    analyzed("1000000000", "a=-0 c=-0.5 e=0.5 buff.x_2.up=-0.5 Ceil=-0 o k d=2 c=-1 E o k E", "const 1000000000[] const 1000000000[]");
    analyzed("@floor|b", "a=-1 b=1e9 d=1000000000.5 e=7 buff.x_2.up=-1 Ceil=1 E e=-inf E o k E", "1[b,floor] 1[b,floor] varies 1[b]");
    analyzed("!2||(b)||(Ceil||+c)", "a=-0.5 e=-1 E c=7 O k E b! E e=3 e=3 c=1000000000.5 E o k E", "0[Ceil,b,c] varies 1[Ceil,b,c] 1[Ceil,b,c] 1[Ceil,b,c] varies 1[c]");
    analyzed("3&&d|0.3&floor", "b=2 c=-0 d=2 buff.x_2.up=-2.5 floor=1 Ceil=-1 E O k a=-inf b? d! e! a=1 c! e=-2.5 e=1 e! E o k E", "1[d,floor] varies 1[d,floor] const 1[]");
    analyzed("c^^0.1^^(a)||b&a&&b||b", "b=1000000000.5 d=-2.5 e=nan buff.x_2.up=1 floor=0.5 Ceil=nan d=0 c=1000000000.5 e? d! d=1e9 O k o k d=7 d! O k E b=1000000000.5 c=7 O k E o k E", "varies varies varies 1[a,b,c] varies 1[a,b,c] varies 1[a,b,c]");
    analyzed("b||a<?0.5&d&0.3&&b||d^c", "b=2 c=inf d=1 e=1e9 buff.x_2.up=1000000000.5 floor=1 Ceil=-0.5 a=-0 o k E E E E E c=0.5 d=-0 O k a=0 E E o k E", "varies 1[b] 1[b] 1[b] 1[b] 1[b] varies 1[b] 1[b] varies 1[b]");
    analyzed("(e||b)", "a=1 b=1 c=-0.5 d=inf buff.x_2.up=3 floor=-0.5 Ceil=-2.5 c=nan c=-1 a! b! E E o k E", "1[b,e] 1[b,e] const 1[]");
    analyzed("(d)&CEIL(b)", "b=0 c=0 e=3 buff.x_2.up=-1 floor=2 O k d=0 E O k e=-1 d=nan E o k E", "varies 0[b,d] varies 0[b,d] varies 0[b]");
    analyzed("buff.x_2.up", "a=-0.5 buff.x_2.up=-0 floor=nan E E E e=1000000000.5 b! e=1e9 c=nan d! O k o k E O k O k E E o k E", "-0[buff.x_2.up] -0[buff.x_2.up] -0[buff.x_2.up] varies varies -0[buff.x_2.up] varies varies -0[buff.x_2.up] -0[buff.x_2.up] varies -0[buff.x_2.up]");
    analyzed("c^b^c&e", "d=1000000000.5 buff.x_2.up=1 floor=1e9 O k E e=0 E E a=nan E o k E", "varies 0[b,c,c,e] 0[b,c,c,e] 0[b,c,c,e] 0[b,c,c,e] varies 0[b,c,c]");
    analyzed("(e)^^(d&&0.1)", "a=1e9 d=inf floor=inf b=0.5 E a! E d=nan a=-2.5 c=1e9 o k O k b! a? E o k E", "1[d,e] 1[d,e] varies varies 1[d,e] varies 1[d,e]");
    analyzed("b", "a=1e9 b=-0 c=1000000000.5 buff.x_2.up=1e9 floor=nan c=-0 a=1e9 c=1 b=-0.5 e! O k b=inf E E e=inf E o k E", "varies inf[b] inf[b] inf[b] varies inf[b]");
    analyzed("CEIL((c))&d^^b%%a&a&@a||d", "c=7 d=inf e=0 buff.x_2.up=-0 floor=-1 Ceil=2 E E O k E o k E", "1[a,a,a,b,c,d,d] 1[a,a,a,b,c,d,d] varies 1[a,a,a,b,c,d,d] varies 1[a,c,d]");
    analyzed("!(a|d)^e^^3^a^^d", "a=0 c=0.5 d=inf e=1000000000.5 buff.x_2.up=0.5 floor=1000000000.5 Ceil=-2.5 b! e=-inf O k E e=-1 d=-0 a=-1 E O k E c=7 a! E o k E", "varies 1[a,a,d,d,e] 1[a,a,d,d,e] varies 1[a,a,d,d,e] 1[a,a,d,d,e] varies 1[d,e]");
    analyzed("d", "a=-2.5 b=3 c=-1 d=-0 e=-0 buff.x_2.up=0.5 floor=0.5 Ceil=2 c=2 d=2 O k E E a=-2.5 E E E o k E", "varies 2[d] 2[d] 2[d] 2[d] 2[d] varies 2[d]");
    analyzed("((b&&c))", "a=3 b=-0.5 c=3 d=nan e=3 buff.x_2.up=-0.5 Ceil=-2.5 E E E o k E", "1[b,c] 1[b,c] 1[b,c] varies 1[b,c]");
    analyzed("e&&d^^a|Ceil", "a=3 b=-0.5 c=inf d=1e9 buff.x_2.up=nan floor=0 Ceil=0 b=-1 e=-0.5 d=-0 b=0.5 E o k E", "1[Ceil,a,d,e] varies 1[a,d]");
    analyzed("c", "b=1e9 d=3 e=-0 buff.x_2.up=1000000000.5 Ceil=7 a! d=0 e! c=-0 b! e=-2.5 o k E o k E", "varies -0[c] varies -0[c]");
    analyzed("+(buff.x_2.up)^e", "a=1 b=2 c=-1 e=inf buff.x_2.up=-0 floor=-0.5 Ceil=-0 E d=-2.5 b=-0.5 E o k E", "1[buff.x_2.up,e] 1[buff.x_2.up,e] varies 1[buff.x_2.up,e]");
    analyzed("(d)", "a=0.5 c=1 d=1 buff.x_2.up=-0.5 d=nan E b=1 E o k E", "NaN[d] NaN[d] varies NaN[d]");
    analyzed("Floor(0&&a&&e)", "b=-inf c=inf d=nan e=1000000000.5 buff.x_2.up=7 floor=nan Ceil=1e9 e=0 E O k c? E c! a=nan E o k E", "0[a,e] const 0[] 0[] const 0[]");
    analyzed("a|d^0.1&&b||d&d^^b|b", "b=-0.5 c=3 d=1000000000.5 e=0 buff.x_2.up=-2.5 floor=1000000000.5 d=-inf e=1 o k E d=0.5 E o k E", "varies 1[a,b] 1[a,b] varies 1[a,b]");
    analyzed("e^^@0.3||(e^^b)", "a=3 b=-1 c=1000000000.5 d=-1 e=-1 floor=1000000000.5 d=-0.5 E E E o k E", "0[b,e,e] 0[b,e,e] 0[b,e,e] varies 0[b,e,e]");
}
