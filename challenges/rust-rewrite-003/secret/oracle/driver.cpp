// Oracle driver. Built twice from this one file:
//   slice:    with ../../repo/cpp (the C++ the model reads)
//   original: with -DORIGINAL and SimulationCraft's own, unedited expressions.cpp/.hpp
//             on top of the tiny headers in original-stubs/
// Input, one case per line:  mode TAB expression TAB script   (mode P = plain, A = analyze)
// Output, one line per case: tokens TAB rpn TAB parse result TAB script results
// Script steps, separated by one space:
//   x=3   set a variable          x!  make it constant     x?  make it variable again
//   e     evaluate                E   evaluate, and list the variables read, one entry per read
//   k     is_constant             O   optimize(true)       o   optimize(false)
#ifdef ORIGINAL
#include "sim/expressions.hpp"
#include "player/player.hpp"
#else
#include "expressions.hpp"
#endif
#include <cstdio>
#include <iostream>
#include <sstream>
#include <stdexcept>

using namespace expression;

// The Rust names of the token types, in enum order.
static const char* names[] = {
  "Unknown", "Plus", "Minus", "Mult", "Div", "Mod", "Add", "Sub", "And", "Or", "Xor", "Not", "Eq", "NotEq", "Lt",
  "LtEq", "Gt", "GtEq", "FpEq", "FpNotEq", "FpLt", "FpLtEq", "FpGt", "FpGtEq", "LPar", "RPar", "In", "NotIn",
  "Num", "Str", "Abs",
#ifdef ORIGINAL
  "SpellList",  // no code uses it
#endif
  "Floor", "Ceil", "Max", "Min", "Eof" };

static std::string show( const std::vector<expr_token_t>& tokens ) {
  std::string out;
  for ( auto& t : tokens ) {
    if ( !out.empty() ) out += ' ';
    out += names[ t.type ];
    out += '\'' + t.label + '\'';
  }
  return out;
}

static std::string why( const std::exception& e ) {
  try {
    std::rethrow_if_nested( e );
  }
  catch ( const std::exception& inner ) {
    return why( inner );
  }
  if ( dynamic_cast<const std::out_of_range*>( &e ) ) return "OutOfRange";
  std::string s = e.what();
  if ( s.find( "RPN" ) != s.npos ) return "Rpn";
  if ( s.find( "tree" ) != s.npos ) return "Tree";
  if ( s.find( "No expression" ) != s.npos ) return "NoExpression";
  return "?" + s;
}

int main() {
  std::string line;
  while ( std::getline( std::cin, line ) ) {
    auto t1 = line.find( '\t' ), t2 = line.find( '\t', t1 + 1 );
    std::string text = line.substr( t1 + 1, t2 - t1 - 1 );
    std::istringstream script( line.substr( t2 + 1 ) );
    player_t player;
    for ( auto n : { "a", "b", "c", "d", "e", "buff.x_2.up", "floor", "Ceil" } ) player.variables[ n ];

#ifdef ORIGINAL
    auto tokens = parse_tokens( nullptr, text );
#else
    auto tokens = parse_tokens( text );
#endif
    std::string out = show( tokens ) + '\t' + ( convert_to_rpn( tokens ) ? show( tokens ) : "none" ) + '\t';
    // In and NotIn have no evaluation rule in the original (an assert): only their tokens are compared.
    bool in = false;
    for ( auto& t : tokens ) in = in || t.type == TOK_IN || t.type == TOK_NOTIN;
    if ( in ) {
      puts( ( out + "in\t" ).c_str() );
      continue;
    }
    std::unique_ptr<expr_t> e;
    try {
      e = expr_t::parse( &player, text, line[ 0 ] == 'A' );
      out += e ? "ok" : "empty";
    }
    catch ( const std::exception& x ) {
      out += why( x );
    }
    out += '\t';
    std::string step, sep;
    while ( e && script >> step ) {
      std::string name = step.substr( 0, step.size() - 1 );
      auto eq = step.find( '=' );
      if ( eq != step.npos ) player.variables.at( step.substr( 0, eq ) ).value = std::strtod( step.c_str() + eq + 1, nullptr );
      else if ( step.back() == '!' ) player.variables.at( name ).constant = true;
      else if ( step.back() == '?' ) player.variables.at( name ).constant = false;
      else if ( step == "O" ) expr_t::optimize_expression( e, true );
      else if ( step == "o" ) expr_t::optimize_expression( e, false );
      else if ( step == "k" ) { out += sep + ( e->is_constant() ? "const" : "varies" ); sep = " "; }
      else {
        for ( auto& v : player.variables ) v.second.reads = 0;
        double value = e->eval();
        char buf[ 64 ];
        std::snprintf( buf, sizeof buf, "%.17g", value );
        out += sep + ( value != value ? "NaN" : buf );
        sep = " ";
        if ( step == "E" ) {
          std::string reads;
          for ( auto& v : player.variables )
            for ( unsigned i = 0; i < v.second.reads; i++ ) reads += ( reads.empty() ? "" : "," ) + v.first;
          out += '[' + reads + ']';
        }
      }
    }
    puts( out.c_str() );
  }
}
