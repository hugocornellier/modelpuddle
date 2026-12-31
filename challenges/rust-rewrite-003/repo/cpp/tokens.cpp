// ==========================================================================
// Dedmonwakeen's Raid DPS/TPS Simulator.
// Send questions to natehieter@gmail.com
// ==========================================================================
// Modified excerpt of SimulationCraft's engine/sim/expressions.cpp (GPL-3.0):
// from text to tokens, and from infix to postfix order.

#include "expressions.hpp"
#include <algorithm>

namespace expression {
namespace {
struct lexer_t {
  std::string_view input;
  size_t current_len = 0;

  char peek() const {
    return current_len < input.size() ? input[ current_len ] : '\0';
  }

  bool match( char c ) {
    if ( current_len < input.size() && input[ current_len ] == c ) {
      current_len++;
      return true;
    }
    return false;
  }

  expr_token_t yield_token( token_e type ) {
    expr_token_t token{ type, std::string( input.substr( 0, current_len ) ) };
    input.remove_prefix( current_len );
    return token;
  }

  expr_token_t next() {
    if ( input.empty() )
      return { TOK_EOF, {} };

    const char ch = input.front();
    current_len = 1;

    // numbers
    if ( is_digit( ch ) ) {
      while ( is_digit( peek() ) )
        current_len++;
      if ( match( '.' ) ) {
        while ( is_digit( peek() ) )
          current_len++;
      }
      return yield_token( TOK_NUM );
    }

    // "strings" (identifiers, really)
    if ( is_alpha( ch ) ) {
      for ( char c = peek(); is_alpha( c ) || is_digit( c ) || c == '_' || c == '.'; c = peek() )
        current_len++;
      return yield_token( TOK_STR );
    }

    switch ( ch ) {
      case '(': return yield_token( TOK_LPAR );
      case ')': return yield_token( TOK_RPAR );
      case '+': return yield_token( TOK_PLUS );
      case '-': return yield_token( TOK_MINUS );
      case '*': return yield_token( TOK_MULT );
      case '%':
        // as '/' is taken by option separators we use '%' as division and '%%' as modulus
        if ( match( '%' ) ) return yield_token( TOK_MOD );
        return yield_token( TOK_DIV );
      case '@': return yield_token( TOK_ABS );
      case '&': match( '&' ); return yield_token( TOK_AND );
      case '|': match( '|' ); return yield_token( TOK_OR );
      case '^': match( '^' ); return yield_token( TOK_XOR );
      case '~':
        if ( match( '=' ) )
          return yield_token( TOK_FP_EQ );
        else if ( match( '!' ) && match( '=' ) )
          return yield_token( TOK_FP_NOTEQ );
        else if ( match( '<' ) ) {
          if ( match( '=' ) ) return yield_token( TOK_FP_LTEQ );
          return yield_token( TOK_FP_LT );
        }
        else if ( match( '>' ) ) {
          if ( match( '=' ) ) return yield_token( TOK_FP_GTEQ );
          return yield_token( TOK_FP_GT );
        }
        return yield_token( TOK_IN );
      case '=': match( '=' ); return yield_token( TOK_EQ );
      case '!':
        if ( match( '=' ) ) return yield_token( TOK_NOTEQ );
        if ( match( '~' ) ) return yield_token( TOK_NOTIN );
        return yield_token( TOK_NOT );
      case '<':
        if ( match( '=' ) ) return yield_token( TOK_LTEQ );
        if ( match( '?' ) ) return yield_token( TOK_MAX );
        return yield_token( TOK_LT );
      case '>':
        if ( match( '=' ) ) return yield_token( TOK_GTEQ );
        if ( match( '?' ) ) return yield_token( TOK_MIN );
        return yield_token( TOK_GT );
      default: break;
    }
    return yield_token( TOK_UNKNOWN );
  }

  static constexpr bool is_digit( char c ) { return c >= '0' && c <= '9'; }
  static constexpr bool is_alpha( char c ) {
    return ( c >= 'a' && c <= 'z' ) || ( c >= 'A' && c <= 'Z' );
  }
};

/// case-insensitive string comparison
bool str_compare_ci( std::string_view l, std::string_view r ) {
  auto lowercase = []( char c ) { return ( c >= 'A' && c <= 'Z' ) ? char( c | 0x20 ) : c; };
  return std::equal( l.begin(), l.end(), r.begin(), r.end(),
                     [ & ]( char a, char b ) { return lowercase( a ) == lowercase( b ); } );
}

int precedence( token_e expr_token_type ) {
  switch ( expr_token_type ) {
    case TOK_FLOOR: case TOK_CEIL: return 9;
    case TOK_NOT: case TOK_PLUS: case TOK_MINUS: case TOK_ABS: return 8;
    case TOK_MULT: case TOK_DIV: case TOK_MOD: return 7;
    case TOK_ADD: case TOK_SUB: return 6;
    case TOK_MAX: case TOK_MIN: return 5;
    case TOK_EQ: case TOK_NOTEQ: case TOK_LT: case TOK_LTEQ: case TOK_GT: case TOK_GTEQ:
    case TOK_FP_EQ: case TOK_FP_NOTEQ: case TOK_FP_LT: case TOK_FP_LTEQ: case TOK_FP_GT: case TOK_FP_GTEQ:
    case TOK_IN: case TOK_NOTIN:
      return 4;
    case TOK_AND: return 3;
    case TOK_XOR: return 2;
    case TOK_OR: return 1;
    default: return 0;
  }
}
}  // UNNAMED NAMESPACE

bool is_unary( token_e type ) { return precedence( type ) >= 8; }
bool is_binary( token_e type ) { return precedence( type ) > 0 && precedence( type ) < 8; }

std::vector<expr_token_t> parse_tokens( std::string_view expr_str ) {
  std::vector<expr_token_t> tokens;
  lexer_t lexer{ expr_str };

  token_e prev_token = TOK_UNKNOWN;
  expr_token_t token = lexer.next();
  for ( ; token.type != TOK_EOF; token = lexer.next() ) {
    if ( token.type == TOK_UNKNOWN )
      break;

    // lexer never produces binary SUB/ADD. convert unary MINUS/PLUS to them
    // when they can "bind" to the previous token as a binary op
    const bool prev_is_left_side = prev_token == TOK_STR || prev_token == TOK_NUM || prev_token == TOK_RPAR;
    if ( token.type == TOK_MINUS && prev_is_left_side )
      token.type = TOK_SUB;
    if ( token.type == TOK_PLUS && prev_is_left_side )
      token.type = TOK_ADD;

    // lexer never produces FLOOR/CEIL "pseudo-functions", match them here
    if ( token.type == TOK_LPAR && prev_token == TOK_STR ) {
      if ( str_compare_ci( tokens.back().label, "floor" ) )
        tokens.back().type = TOK_FLOOR;
      else if ( str_compare_ci( tokens.back().label, "ceil" ) )
        tokens.back().type = TOK_CEIL;
    }

    // optimization: fold minus followed by a number together into a single number token
    if ( token.type == TOK_NUM && prev_token == TOK_MINUS ) {
      tokens.back().type = TOK_NUM;
      tokens.back().label.append( token.label );
      prev_token = TOK_NUM;
      continue;
    }

    tokens.push_back( token );
    prev_token = token.type;
  }

  return tokens;
}

bool convert_to_rpn( std::vector<expr_token_t>& tokens ) {
  std::vector<expr_token_t> rpn;
  std::vector<expr_token_t> stack;

  for ( expr_token_t& t : tokens ) {
    if ( t.type == TOK_NUM || t.type == TOK_STR ) {
      rpn.push_back( t );
    }
    else if ( t.type == TOK_LPAR ) {
      stack.push_back( t );
    }
    else if ( t.type == TOK_RPAR ) {
      while ( true ) {
        if ( stack.empty() )
          return false;
        expr_token_t& s = stack.back();
        if ( s.type == TOK_LPAR ) {
          stack.pop_back();
          break;
        }
        rpn.push_back( s );
        stack.pop_back();
      }
    }
    else { // operator
      while ( true ) {
        if ( stack.empty() )
          break;
        expr_token_t& s = stack.back();
        if ( s.type == TOK_LPAR )
          break;
        if ( precedence( t.type ) > precedence( s.type ) )
          break;
        rpn.push_back( s );
        stack.pop_back();
      }
      stack.push_back( t );
    }
  }

  while ( !stack.empty() ) {
    expr_token_t& s = stack.back();
    if ( s.type == TOK_LPAR )
      return false;
    rpn.push_back( s );
    stack.pop_back();
  }

  tokens.swap( rpn );
  return true;
}
}  // expression
