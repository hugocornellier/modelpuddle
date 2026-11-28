/// Parses formula text into an [Expr] tree.
///
/// Precedence, loosest first: comparison (`= <> < <= > >=`), `&`, `+ -`,
/// `* /`, `^` (right to left), prefix `- +`, postfix `%`.
library;

import 'address.dart';
import 'ast.dart';
import 'lexer.dart';

/// Parses a formula body (the text after `=`).
///
/// Throws [FormulaSyntaxError] for malformed input.
Expr parseFormula(String source) => _Parser(tokenize(source)).parse();

const _comparisons = {'=', '<>', '<', '<=', '>', '>='};

class _Parser {
  _Parser(this._tokens);

  final List<Token> _tokens;
  var _position = 0;

  Token get _current => _tokens[_position];

  Token _advance() => _tokens[_position++];

  bool _atOperator(Set<String> operators) =>
      _current.kind == TokenKind.operator &&
      operators.contains(_current.lexeme);

  Token _expect(TokenKind kind, String what) {
    if (_current.kind != kind) {
      throw FormulaSyntaxError('Expected $what', _current.offset);
    }
    return _advance();
  }

  Expr parse() {
    if (_current.kind == TokenKind.end) {
      throw const FormulaSyntaxError('Empty formula', 0);
    }
    final expr = _comparison();
    if (_current.kind != TokenKind.end) {
      throw FormulaSyntaxError(
          'Unexpected "${_current.lexeme}"', _current.offset);
    }
    return expr;
  }

  Expr _comparison() {
    var left = _concat();
    while (_atOperator(_comparisons)) {
      final op = _advance().lexeme;
      left = Binary(op, left, _concat());
    }
    return left;
  }

  Expr _concat() {
    var left = _additive();
    while (_atOperator(const {'&'})) {
      _advance();
      left = Binary('&', left, _additive());
    }
    return left;
  }

  Expr _additive() {
    var left = _term();
    while (_atOperator(const {'+', '-'})) {
      final op = _advance().lexeme;
      left = Binary(op, left, _term());
    }
    return left;
  }

  Expr _term() {
    var left = _power();
    while (_atOperator(const {'*', '/'})) {
      final op = _advance().lexeme;
      left = Binary(op, left, _power());
    }
    return left;
  }

  Expr _power() {
    final base = _prefix();
    if (_atOperator(const {'^'})) {
      _advance();
      return Binary('^', base, _power());
    }
    return base;
  }

  Expr _prefix() {
    if (_atOperator(const {'-', '+'})) {
      final op = _advance().lexeme;
      return Unary(op, _prefix());
    }
    return _postfix();
  }

  Expr _postfix() {
    var expr = _primary();
    while (_atOperator(const {'%'})) {
      _advance();
      expr = Unary('%', expr);
    }
    return expr;
  }

  Expr _primary() {
    final token = _current;
    switch (token.kind) {
      case TokenKind.number:
        _advance();
        return NumberLiteral(double.parse(token.lexeme));
      case TokenKind.text:
        _advance();
        return TextLiteral(token.lexeme);
      case TokenKind.cell:
        _advance();
        final first = CellAddress.parse(token.lexeme);
        if (_current.kind == TokenKind.colon) {
          _advance();
          final second = _expect(TokenKind.cell, 'a cell after ":"');
          return RangeRef(CellRange(first, CellAddress.parse(second.lexeme)));
        }
        return CellRef(first);
      case TokenKind.name:
        _advance();
        if (_current.kind == TokenKind.openParen) {
          return Call(token.lexeme, _arguments());
        }
        if (token.lexeme == 'TRUE') return const BoolLiteral(true);
        if (token.lexeme == 'FALSE') return const BoolLiteral(false);
        throw FormulaSyntaxError('Unknown name "${token.lexeme}"', token.offset);
      case TokenKind.openParen:
        _advance();
        final inner = _comparison();
        _expect(TokenKind.closeParen, '")"');
        return inner;
      case TokenKind.end:
        throw FormulaSyntaxError('Formula ends too early', token.offset);
      default:
        throw FormulaSyntaxError('Unexpected "${token.lexeme}"', token.offset);
    }
  }

  List<Expr> _arguments() {
    _expect(TokenKind.openParen, '"("');
    final arguments = <Expr>[];
    if (_current.kind == TokenKind.closeParen) {
      _advance();
      return arguments;
    }
    while (true) {
      arguments.add(_comparison());
      if (_current.kind == TokenKind.comma) {
        _advance();
        continue;
      }
      _expect(TokenKind.closeParen, '"," or ")"');
      return arguments;
    }
  }
}
