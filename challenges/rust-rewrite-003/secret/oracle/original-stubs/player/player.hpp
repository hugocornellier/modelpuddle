#pragma once
#include "sim/sim.hpp"
struct variable_t { double value = 0; unsigned reads = 0; bool constant = false; };
struct variable_expr_t : public expr_t {
  variable_t& var;
  variable_expr_t( util::string_view n, variable_t& v ) : expr_t( n ), var( v ) {}
  double evaluate() override { var.reads++; return var.value; }
  bool is_constant() override { return var.constant; }
};
struct player_t {
  std::map<std::string, variable_t> variables;
  sim_t sim_, *sim = &sim_;
  size_t actor_index = 0;
  const char* name() const { return ""; }
  std::unique_ptr<expr_t> create_expression( util::string_view name ) {
    auto it = variables.find( std::string( name ) );
    if ( it == variables.end() ) return {};
    return std::make_unique<variable_expr_t>( name, it->second );
  }
};
