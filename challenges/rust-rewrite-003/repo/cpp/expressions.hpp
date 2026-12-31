// ==========================================================================
// Dedmonwakeen's Raid DPS/TPS Simulator.
// Send questions to natehieter@gmail.com
// ==========================================================================
// Modified excerpt of SimulationCraft's engine/sim/expressions.hpp (GPL-3.0).

#pragma once

#include <map>
#include <memory>
#include <string>
#include <string_view>
#include <vector>

constexpr double fp_epsilon = 1e-9;

namespace expression {
enum token_e {
  TOK_UNKNOWN = 0,
  TOK_PLUS, TOK_MINUS, TOK_MULT, TOK_DIV, TOK_MOD, TOK_ADD, TOK_SUB,
  TOK_AND, TOK_OR, TOK_XOR, TOK_NOT,
  TOK_EQ, TOK_NOTEQ, TOK_LT, TOK_LTEQ, TOK_GT, TOK_GTEQ,
  TOK_FP_EQ, TOK_FP_NOTEQ, TOK_FP_LT, TOK_FP_LTEQ, TOK_FP_GT, TOK_FP_GTEQ,
  TOK_LPAR, TOK_RPAR, TOK_IN, TOK_NOTIN, TOK_NUM, TOK_STR,
  TOK_ABS, TOK_FLOOR, TOK_CEIL, TOK_MAX, TOK_MIN,
  TOK_EOF, // "end of stream"
};

struct expr_token_t {
  token_e type;
  std::string label;
};

bool is_unary( token_e );
bool is_binary( token_e );
std::vector<expr_token_t> parse_tokens( std::string_view expr_str );
bool convert_to_rpn( std::vector<expr_token_t>& tokens );
}

struct player_t;

struct expr_t {
  expression::token_e op_;

  expr_t( expression::token_e op = expression::TOK_UNKNOWN ) : op_( op ) {}
  virtual ~expr_t() = default;

  double eval() { return evaluate(); }
  bool always_true() { return is_constant() && evaluate() != 0.0; }
  bool always_false() { return is_constant() && evaluate() == 0.0; }

  static std::unique_ptr<expr_t> parse( player_t* player, std::string_view expr_str, bool optimize = false );
  static void optimize_expression( std::unique_ptr<expr_t>& expression, bool analyze_further = false );

  virtual double evaluate() = 0;
  virtual bool is_constant() { return false; }

private:
  /* Attempts to create a optimized version of the expression.
  Should return null if no improved version can be built.
  */
  virtual std::unique_ptr<expr_t> build_optimized_expression( bool /* analyze_further */ ) { return {}; }
};

class const_expr_t : public expr_t {
  double value;

public:
  const_expr_t( double value_ ) : expr_t( expression::TOK_NUM ), value( value_ ) {}
  double evaluate() override { return value; }
  bool is_constant() override { return true; }
};

// Stand-in for the simulator's player and its variables (src/player.rs).
struct variable_t {
  double value = 0;
  unsigned reads = 0;
  bool constant = false;
};

struct variable_expr_t : public expr_t {
  variable_t& var;
  variable_expr_t( variable_t& v ) : var( v ) {}
  double evaluate() override { var.reads++; return var.value; }
  bool is_constant() override { return var.constant; }
};

struct player_t {
  std::map<std::string, variable_t> variables;
  std::unique_ptr<expr_t> create_expression( const std::string& name ) {
    auto it = variables.find( name );
    if ( it == variables.end() ) return {};
    return std::make_unique<variable_expr_t>( it->second );
  }
};
