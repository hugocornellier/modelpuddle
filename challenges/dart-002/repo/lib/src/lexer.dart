/// Splits formula text into tokens.
library;

import 'address.dart';

enum TokenKind {
  number,
  text,

  /// A cell address such as `B12` or `$B$12`.
  cell,

  /// A function name, `TRUE` or `FALSE`.
  name,
  operator,
  comma,
  colon,
  openParen,
  closeParen,
  end,
}

class Token {
  const Token(this.kind, this.lexeme, this.offset);

  final TokenKind kind;

  /// The exact source text of the token. For text tokens this is the
  /// decoded string, without the quotes.
  final String lexeme;

  /// Position of the first character in the formula.
  final int offset;

  /// Length of the token in the source. Text tokens are measured with their
  /// quotes and doubled inner quotes.
  int get sourceLength => switch (kind) {
        TokenKind.text => lexeme.replaceAll('"', '""').length + 2,
        TokenKind.end => 0,
        _ => lexeme.length,
      };

  @override
  String toString() => '$kind($lexeme)@$offset';
}

class FormulaSyntaxError implements Exception {
  const FormulaSyntaxError(this.message, this.offset);

  final String message;
  final int offset;

  @override
  String toString() => 'FormulaSyntaxError: $message at $offset';
}

const _twoCharOperators = {'<=', '>=', '<>'};
const _oneCharOperators = {'+', '-', '*', '/', '^', '&', '=', '<', '>', '%'};

bool _isDigit(int c) => c >= 0x30 && c <= 0x39;
bool _isLetter(int c) => (c >= 0x41 && c <= 0x5A) || (c >= 0x61 && c <= 0x7A);
bool _isNameChar(int c) =>
    _isLetter(c) || _isDigit(c) || c == 0x5F || c == 0x2E || c == 0x24;

/// Tokenizes a formula body (the text after `=`).
///
/// The last token is always [TokenKind.end].
List<Token> tokenize(String source) {
  final tokens = <Token>[];
  var i = 0;
  while (i < source.length) {
    final c = source.codeUnitAt(i);
    if (c == 0x20 || c == 0x09 || c == 0x0A || c == 0x0D) {
      i++;
      continue;
    }
    if (_isDigit(c) || (c == 0x2E && i + 1 < source.length && _isDigit(source.codeUnitAt(i + 1)))) {
      final start = i;
      while (i < source.length && _isDigit(source.codeUnitAt(i))) {
        i++;
      }
      if (i < source.length && source.codeUnitAt(i) == 0x2E) {
        i++;
        while (i < source.length && _isDigit(source.codeUnitAt(i))) {
          i++;
        }
      }
      if (i < source.length && (source[i] == 'e' || source[i] == 'E')) {
        var j = i + 1;
        if (j < source.length && (source[j] == '+' || source[j] == '-')) j++;
        if (j < source.length && _isDigit(source.codeUnitAt(j))) {
          i = j;
          while (i < source.length && _isDigit(source.codeUnitAt(i))) {
            i++;
          }
        }
      }
      tokens.add(Token(TokenKind.number, source.substring(start, i), start));
      continue;
    }
    if (c == 0x22) {
      final start = i;
      final text = StringBuffer();
      i++;
      var closed = false;
      while (i < source.length) {
        if (source.codeUnitAt(i) == 0x22) {
          if (i + 1 < source.length && source.codeUnitAt(i + 1) == 0x22) {
            text.write('"');
            i += 2;
            continue;
          }
          i++;
          closed = true;
          break;
        }
        text.writeCharCode(source.codeUnitAt(i));
        i++;
      }
      if (!closed) throw FormulaSyntaxError('Unterminated text', start);
      tokens.add(Token(TokenKind.text, text.toString(), start));
      continue;
    }
    if (_isLetter(c) || c == 0x24) {
      final start = i;
      while (i < source.length && _isNameChar(source.codeUnitAt(i))) {
        i++;
      }
      final word = source.substring(start, i);
      final followedByParen = _nextNonSpace(source, i) == 0x28;
      if (!followedByParen && CellAddress.tryParse(word) != null) {
        tokens.add(Token(TokenKind.cell, word.toUpperCase(), start));
      } else if (word.contains(r'$')) {
        throw FormulaSyntaxError('Unexpected "\$"', start);
      } else {
        tokens.add(Token(TokenKind.name, word.toUpperCase(), start));
      }
      continue;
    }
    if (i + 1 < source.length &&
        _twoCharOperators.contains(source.substring(i, i + 2))) {
      tokens.add(Token(TokenKind.operator, source.substring(i, i + 2), i));
      i += 2;
      continue;
    }
    final char = source[i];
    if (_oneCharOperators.contains(char)) {
      tokens.add(Token(TokenKind.operator, char, i));
    } else if (char == ',') {
      tokens.add(Token(TokenKind.comma, char, i));
    } else if (char == ':') {
      tokens.add(Token(TokenKind.colon, char, i));
    } else if (char == '(') {
      tokens.add(Token(TokenKind.openParen, char, i));
    } else if (char == ')') {
      tokens.add(Token(TokenKind.closeParen, char, i));
    } else {
      throw FormulaSyntaxError('Unexpected "$char"', i);
    }
    i++;
  }
  tokens.add(Token(TokenKind.end, '', source.length));
  return tokens;
}

int? _nextNonSpace(String source, int from) {
  for (var i = from; i < source.length; i++) {
    final c = source.codeUnitAt(i);
    if (c != 0x20 && c != 0x09) return c;
  }
  return null;
}
