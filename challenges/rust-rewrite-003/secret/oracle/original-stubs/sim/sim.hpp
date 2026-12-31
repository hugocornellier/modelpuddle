#pragma once
#include "sim/expressions.hpp"
struct player_t;
struct sim_t {
  struct { template <class... A> void print( A&&... ) {} } out_debug;
  bool debug = false;
  int current_iteration = 0, optimize_expressions = 0, optimize_expressions_rounds = 0;
  std::vector<player_t*> actor_list;
  template <class... A> void error( A&&... ) {}
};
