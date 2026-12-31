//! Rust port of the expression engine in `cpp/`.

pub mod player;

use player::Player;
use std::marker::PhantomData;

/// `token_e`, in the same order.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TokenType {
    Unknown,
    Plus, Minus, Mult, Div, Mod, Add, Sub,
    And, Or, Xor, Not,
    Eq, NotEq, Lt, LtEq, Gt, GtEq,
    FpEq, FpNotEq, FpLt, FpLtEq, FpGt, FpGtEq,
    LPar, RPar, In, NotIn, Num, Str,
    Abs, Floor, Ceil, Max, Min,
    Eof,
}

/// `expr_token_t`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Token {
    pub kind: TokenType,
    pub label: String,
}

/// What `expr_t::parse` throws.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ParseError {
    /// "Unable to convert into RPN."
    Rpn,
    /// "Unable to build expression tree."
    Tree,
    /// "No expression found."
    NoExpression,
    /// `std::out_of_range` from `std::stod`
    OutOfRange,
}

/// `expression::parse_tokens`.
pub fn parse_tokens(_text: &str) -> Vec<Token> {
    todo!()
}

/// `expression::convert_to_rpn`: the tokens in postfix order, or `None` where
/// the C++ returns false.
pub fn convert_to_rpn(_tokens: Vec<Token>) -> Option<Vec<Token>> {
    todo!()
}

/// A parsed expression (`std::unique_ptr<expr_t>`). Its private fields are yours to choose.
pub struct Expr<'p> {
    _player: PhantomData<&'p Player>,
}

impl<'p> Expr<'p> {
    /// `expr_t::parse`. `Ok(None)` is the null pointer.
    pub fn parse(_player: &'p Player, _text: &str, _optimize: bool) -> Result<Option<Expr<'p>>, ParseError> {
        todo!()
    }

    /// `expr_t::eval`.
    pub fn eval(&mut self) -> f64 {
        todo!()
    }

    /// `expr_t::is_constant`.
    pub fn is_constant(&self) -> bool {
        todo!()
    }

    /// `expr_t::optimize_expression` on this expression.
    pub fn optimize(&mut self, _analyze_further: bool) {
        todo!()
    }
}
