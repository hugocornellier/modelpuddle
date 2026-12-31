#pragma once
#include "player/player.hpp"
struct action_t {
  sim_t* sim; player_t* player;
  const char* name() const { return ""; }
  player_t* get_expression_target() { return player; }
  std::unique_ptr<expr_t> create_expression( util::string_view n ) { return player->create_expression( n ); }
};
