// ==========================================================================
// Dedmonwakeen's Raid DPS/TPS Simulator.
// Send questions to natehieter@gmail.com
// ==========================================================================
// Modified excerpt of SimulationCraft's engine/sim/expressions.cpp (GPL-3.0):
// the expression tree, its evaluation, and its optimizer.

#include "expressions.hpp"
#include <algorithm>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <stdexcept>

using namespace expression;
using expr_ptr = std::unique_ptr<expr_t>;

namespace {
expr_ptr select_unary( bool analyze, token_e op, expr_ptr input );
expr_ptr select_binary( bool analyze, token_e op, expr_ptr left, expr_ptr right );

double unary( token_e op, double val ) {
  switch ( op ) {
    case TOK_MINUS: return -val;
    case TOK_NOT: return !val;
    case TOK_ABS: return std::fabs( val );
    case TOK_FLOOR: return std::floor( val );
    case TOK_CEIL: return std::ceil( val );
    default: assert( false ); return 0;
  }
}

bool fp_equal_to( double l, double r ) {
  return std::fabs( l - r ) < fp_epsilon * std::max( std::fabs( l ), std::fabs( r ) );
}

double binary( token_e op, double l, double r ) {
  switch ( op ) {
    case TOK_AND: return l && r;
    case TOK_OR: return l || r;
    case TOK_XOR: return bool( l != 0 ) != bool( r != 0 );
    case TOK_ADD: return l + r;
    case TOK_SUB: return l - r;
    case TOK_MULT: return l * r;
    case TOK_DIV: return l / r;
    case TOK_MOD: return std::fmod( l, r );
    case TOK_MAX: return std::max( l, r );
    case TOK_MIN: return std::min( l, r );
    case TOK_EQ: return l == r;
    case TOK_NOTEQ: return l != r;
    case TOK_LT: return l < r;
    case TOK_LTEQ: return l <= r;
    case TOK_GT: return l > r;
    case TOK_GTEQ: return l >= r;
    case TOK_FP_EQ: return fp_equal_to( l, r );
    case TOK_FP_NOTEQ: return !fp_equal_to( l, r );
    case TOK_FP_LT: return l < r && !fp_equal_to( l, r );
    case TOK_FP_LTEQ: return l < r || fp_equal_to( l, r );
    case TOK_FP_GT: return l > r && !fp_equal_to( l, r );
    case TOK_FP_GTEQ: return l > r || fp_equal_to( l, r );
    default: assert( false ); return 0;
  }
}

expr_ptr constant( double value ) { return std::make_unique<const_expr_t>( value ); }

struct expr_unary_t : public expr_t {
  expr_ptr input;
  expr_unary_t( token_e o, expr_ptr i ) : expr_t( o ), input( std::move( i ) ) {}
  double evaluate() override { return unary( op_, input->eval() ); }
};

struct expr_binary_t : public expr_t {
  expr_ptr left, right;
  expr_binary_t( token_e o, expr_ptr l, expr_ptr r ) : expr_t( o ), left( std::move( l ) ), right( std::move( r ) ) {}
  double evaluate() override {
    if ( op_ == TOK_AND ) return left->eval() && right->eval();
    if ( op_ == TOK_OR ) return left->eval() || right->eval();
    return binary( op_, left->eval(), right->eval() );
  }
};

struct expr_analyze_unary_t : public expr_unary_t {
  using expr_unary_t::expr_unary_t;
  expr_ptr build_optimized_expression( bool analyze_further ) override {
    optimize_expression( input, analyze_further );
    if ( input->is_constant() )
      return constant( unary( op_, input->evaluate() ) );
    return select_unary( analyze_further, op_, std::move( input ) );
  }
};

struct left_reduced_t : public expr_t {
  token_e f;
  double left;
  expr_ptr right;
  left_reduced_t( token_e o, token_e f_, double l, expr_ptr r ) : expr_t( o ), f( f_ ), left( l ), right( std::move( r ) ) {}
  double evaluate() override { return binary( f, left, right->eval() ); }
  expr_ptr build_optimized_expression( bool analyze_further ) override {
    optimize_expression( right, analyze_further );
    return right->is_constant() ? constant( binary( f, left, right->evaluate() ) ) : nullptr;
  }
};

struct right_reduced_t : public expr_t {
  token_e f;
  expr_ptr left;
  double right;
  right_reduced_t( token_e o, token_e f_, expr_ptr l, double r ) : expr_t( o ), f( f_ ), left( std::move( l ) ), right( r ) {}
  double evaluate() override { return binary( f, left->eval(), right ); }
  expr_ptr build_optimized_expression( bool analyze_further ) override {
    optimize_expression( left, analyze_further );
    return left->is_constant() ? constant( binary( f, left->evaluate(), right ) ) : nullptr;
  }
};

struct expr_analyze_binary_t : public expr_binary_t {
  using expr_binary_t::expr_binary_t;
  expr_ptr build_optimized_expression( bool analyze_further ) override {
    optimize_expression( left, analyze_further );
    optimize_expression( right, analyze_further );
    bool left_constant  = left->is_constant();
    bool right_constant = right->is_constant();
    if ( left_constant && right_constant )
      return constant( binary( op_, left->evaluate(), right->evaluate() ) );
    if ( left_constant )
      return std::make_unique<left_reduced_t>( op_, op_, left->evaluate(), std::move( right ) );
    if ( right_constant )
      return std::make_unique<right_reduced_t>( op_, op_, std::move( left ), right->evaluate() );
    return select_binary( analyze_further, op_, std::move( left ), std::move( right ) );
  }
};

struct analyze_logical_t : public expr_binary_t {
  using expr_binary_t::expr_binary_t;
  uint64_t left_true = 0, right_true = 0, left_false = 0, right_false = 0;

  double evaluate() override {
    double left_result  = left->eval();
    double right_result = right->eval();
    if ( left_result != 0 ) left_true++; else left_false++;
    if ( right_result != 0 ) right_true++; else right_false++;
    return binary( op_, left_result, right_result );
  }

  expr_ptr build_optimized_expression( bool analyze_further ) override {
    optimize_expression( left, analyze_further );
    optimize_expression( right, analyze_further );
    bool left_always_true   = left->always_true();
    bool left_always_false  = left->always_false();
    bool right_always_true  = right->always_true();
    bool right_always_false = right->always_false();

    if ( op_ == TOK_AND ) {
      if ( left_always_false || right_always_false ) return constant( 0.0 );
      if ( left_always_true && right_always_true ) return constant( 1.0 );
      if ( left_always_true )
        return std::make_unique<left_reduced_t>( TOK_UNKNOWN, TOK_AND, 1, std::move( right ) );
      if ( right_always_true )
        return std::make_unique<right_reduced_t>( TOK_UNKNOWN, TOK_AND, std::move( left ), 1 );
      sort_terms( left_false < right_false );
    }
    else if ( op_ == TOK_OR ) {
      if ( left_always_true || right_always_true ) return constant( 1.0 );
      if ( left_always_false && right_always_false ) return constant( 0.0 );
      if ( left_always_false )
        return std::make_unique<left_reduced_t>( TOK_UNKNOWN, TOK_OR, 0, std::move( right ) );
      if ( right_always_false )
        return std::make_unique<right_reduced_t>( TOK_UNKNOWN, TOK_OR, std::move( left ), 0 );
      sort_terms( left_true < right_true );
    }
    else {
      if ( ( left_always_true && right_always_false ) || ( left_always_false && right_always_true ) )
        return constant( 1.0 );
      if ( ( left_always_true && right_always_true ) || ( left_always_false && right_always_false ) )
        return constant( 0.0 );
      if ( left_always_false ) return std::move( right );
      if ( right_always_false ) return std::move( left );
      if ( left_always_true ) return select_unary( analyze_further, TOK_NOT, std::move( right ) );
      if ( right_always_true ) return select_unary( analyze_further, TOK_NOT, std::move( left ) );
    }
    return select_binary( analyze_further, op_, std::move( left ), std::move( right ) );
  }

  // We need to separate constant propagation and flattening for proper term sorting.
  void sort_terms( bool right_first ) {
    if ( right_first ) {
      std::swap( left, right->op_ == op_ ? static_cast<expr_binary_t*>( right.get() )->left : right );
    }
    else if ( left->op_ == op_ ) {
      std::swap( left, right );
      std::swap( left, static_cast<expr_binary_t*>( right.get() )->left );
    }
  }
};

expr_ptr select_unary( bool analyze, token_e op, expr_ptr input ) {
  if ( op == TOK_PLUS ) return input; // No need to modify input
  if ( analyze ) return std::make_unique<expr_analyze_unary_t>( op, std::move( input ) );
  return std::make_unique<expr_unary_t>( op, std::move( input ) );
}

expr_ptr select_binary( bool analyze, token_e op, expr_ptr left, expr_ptr right ) {
  if ( !analyze ) return std::make_unique<expr_binary_t>( op, std::move( left ), std::move( right ) );
  if ( op == TOK_AND || op == TOK_OR || op == TOK_XOR )
    return std::make_unique<analyze_logical_t>( op, std::move( left ), std::move( right ) );
  return std::make_unique<expr_analyze_binary_t>( op, std::move( left ), std::move( right ) );
}

expr_ptr build_expression_tree( player_t& player, std::vector<expr_token_t>& tokens, bool optimize ) {
  std::vector<expr_ptr> stack;
  auto pop = [ & ] {
    auto e = std::move( stack.back() );
    stack.pop_back();
    return e;
  };

  for ( auto& t : tokens ) {
    if ( t.type == TOK_NUM ) {
      stack.push_back( constant( std::stod( t.label ) ) );
    }
    else if ( t.type == TOK_STR ) {
      auto e = player.create_expression( t.label );
      if ( !e )
        throw std::invalid_argument( "No expression found." );
      stack.push_back( std::move( e ) );
    }
    else if ( is_unary( t.type ) ) {
      if ( stack.empty() )
        return nullptr;
      stack.push_back( select_unary( optimize, t.type, pop() ) );
    }
    else if ( is_binary( t.type ) ) {
      if ( stack.size() < 2 )
        return nullptr;
      auto right = pop();
      auto left = pop();
      stack.push_back( select_binary( optimize, t.type, std::move( left ), std::move( right ) ) );
    }
  }

  if ( stack.size() != 1 )
    return nullptr;
  return pop();
}
}  // UNNAMED NAMESPACE

void expr_t::optimize_expression( expr_ptr& expression, bool analyze_further ) {
  if ( auto optimized = expression->build_optimized_expression( analyze_further ) )
    expression.swap( optimized );
}

expr_ptr expr_t::parse( player_t* player, std::string_view expr_str, bool optimize ) {
  if ( expr_str.empty() )
    return nullptr;

  auto tokens = parse_tokens( expr_str );
  if ( !convert_to_rpn( tokens ) )
    throw std::invalid_argument( "Unable to convert into RPN." );
  if ( auto e = build_expression_tree( *player, tokens, optimize ) )
    return e;
  throw std::invalid_argument( "Unable to build expression tree." );
}
