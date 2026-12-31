// Force-included for the platform check only: every log and exp result is moved
// by ULPS units in the last place. Good math libraries are within 1 of each other.
#pragma once
#include <array>
#include <algorithm>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <iterator>
#include <limits>
#include <numeric>
#include <string>
#include <type_traits>
#include <vector>
inline double moved( double v )
{
  for ( int i = 0; i < ( ULPS < 0 ? -( ULPS ) : ULPS ); i++ )
    v = std::nextafter( v, ULPS < 0 ? -INFINITY : INFINITY );
  return v;
}
namespace std { inline double moved_log( double x ) { return x == 1.0 ? 0.0 : moved( log( x ) ); } }
inline double moved_log( double x ) { return std::moved_log( x ); }
inline double moved_exp( double x ) { return moved( std::exp( x ) ); }
#define log moved_log
#define exp moved_exp
