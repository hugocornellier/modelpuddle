/// Finds the cells a formula reads.
library;

import 'address.dart';
import 'lexer.dart';

/// The cells [formula] (the text after `=`) reads, for the dependency
/// graph.
///
/// This works on tokens rather than the parsed tree, so it also finds the
/// cells a formula mentions when the formula does not parse (it then
/// shows #ERROR! but still gets rechecked when those cells change). Text
/// that cannot even be tokenized reads no cells.
Set<CellAddress> referencedCells(String formula) {
  final List<Token> tokens;
  try {
    tokens = tokenize(formula);
  } on FormulaSyntaxError {
    return <CellAddress>{};
  }
  final cells = <CellAddress>{};
  for (final token in tokens) {
    if (token.kind == TokenKind.cell) {
      cells.add(CellAddress.parse(token.lexeme));
    }
  }
  return cells;
}

/// The function names [formula] calls, upper-cased, in order of first use.
List<String> calledFunctions(String formula) {
  final List<Token> tokens;
  try {
    tokens = tokenize(formula);
  } on FormulaSyntaxError {
    return const [];
  }
  final names = <String>[];
  for (var i = 0; i + 1 < tokens.length; i++) {
    if (tokens[i].kind == TokenKind.name &&
        tokens[i + 1].kind == TokenKind.openParen &&
        !names.contains(tokens[i].lexeme)) {
      names.add(tokens[i].lexeme);
    }
  }
  return names;
}
