// Tiny stand-ins so that SimulationCraft's own expressions.cpp compiles alone (GPL-3.0, see NOTICE.md).
#pragma once
#include <algorithm>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <functional>
#include <iterator>
#include <map>
#include <memory>
#include <stdexcept>
#include <string>
#include <vector>
#include "util/string_view.hpp"
constexpr double fp_epsilon = 1e-9;  // engine/config.hpp
namespace fmt {
template <class... A> std::string format( util::string_view f, A&&... ) { return std::string( f ); }
template <class... A> void print( util::string_view, A&&... ) {}
template <class R> int join( const R&, util::string_view ) { return 0; }
}
template <class T, class U> T debug_cast( U* p ) { return static_cast<T>( p ); }
