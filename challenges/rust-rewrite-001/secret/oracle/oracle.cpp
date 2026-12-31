// SPDX-License-Identifier: GPL-3.0-only
// Prints the expected-value tables of secret/tests/grade/grade.rs, computed by the unmodified
// SimulationCraft timespan_t (engine/util/timespan.hpp and .cpp at the pinned commit). Built and run by
// regenerate.sh. Every case is defined behaviour in C++ and gives the same bits on every platform with
// IEEE 754 float and double: see "Same values on every platform" in the challenge README.
#include "util/timespan.hpp"

#include <cinttypes>
#include <cstdint>
#include <cstdio>
#include <string>
#include <utility>
#include <vector>

static_assert( sizeof( int ) == 4 && sizeof( unsigned ) == 4 && sizeof( timespan_t ) == 8 );
static_assert( std::numeric_limits<double>::is_iec559 && std::numeric_limits<float>::is_iec559 );
#if defined( __FAST_MATH__ ) || ( defined( __FLT_EVAL_METHOD__ ) && __FLT_EVAL_METHOD__ != 0 )
#  error "needs plain IEEE float and double evaluation"
#endif

using i32 = int;
using i64 = std::int64_t;
using u32 = unsigned;

static const i64 MAX = std::numeric_limits<i64>::max();
static const i64 MIN = std::numeric_limits<i64>::min();
static const i64 P53 = i64( 1 ) << 53;

static timespan_t ms( i64 t ) { return timespan_t::from_native( t ); }
static i64 raw( timespan_t t ) { return timespan_t::to_native( t ); }

// Rust literals. fmt prints the shortest decimal that reads back as the same float or double.
static std::string lit( i32 v ) { return std::to_string( v ); }
static std::string lit( u32 v ) { return std::to_string( v ); }
static std::string lit( i64 v ) { return v == MIN ? "i64::MIN" : v == MAX ? "i64::MAX" : fmt::format( "{}", v ); }
template <typename F>
static std::string real( F v )
{
  std::string s = fmt::format( "{}", v );
  return s.find_first_of( ".e" ) == std::string::npos ? s + ".0" : s;
}
static std::string lit( float v ) { return real( v ); }
static std::string lit( double v ) { return real( v ); }
static std::string lit( const std::string& v ) { return '"' + v + '"'; }

static const char* name( i32 ) { return "i32"; }
static const char* name( i64 ) { return "i64"; }
static const char* name( u32 ) { return "u32"; }
static const char* name( float ) { return "f32"; }
static const char* name( double ) { return "f64"; }
static const char* name( const std::string& ) { return "&str"; }

template <typename A, typename F>
static void table( const char* title, const std::vector<A>& in, F f )
{
  using R = decltype( f( in[ 0 ] ) );
  std::printf( "\nconst %s: &[(%s, %s)] = &[\n", title, name( A{} ), name( R{} ) );
  for ( A a : in )
    std::printf( "    (%s, %s),\n", lit( a ).c_str(), lit( f( a ) ).c_str() );
  std::printf( "];\n" );
}

template <typename A, typename B, typename F>
static void table( const char* title, const std::vector<std::pair<A, B>>& in, F f )
{
  using R = decltype( f( in[ 0 ].first, in[ 0 ].second ) );
  std::printf( "\nconst %s: &[(%s, %s, %s)] = &[\n", title, name( A{} ), name( B{} ), name( R{} ) );
  for ( auto [ a, b ] : in )
    std::printf( "    (%s, %s, %s),\n", lit( a ).c_str(), lit( b ).c_str(), lit( f( a, b ) ).c_str() );
  std::printf( "];\n" );
}

// Adds up to n values of the candidates k * step (k = 1, 2, ...) on which a tempting wrong port differs.
template <typename A, typename Make, typename Differs>
static std::vector<A> with( std::vector<A> v, int n, Make make, Differs differs )
{
  for ( int k = 1; n > 0 && k < 200000; k++ )
    if ( A a = make( k ); differs( a ) )
    {
      v.push_back( a );
      n--;
      k += k / 2;
    }
  return v;
}

int main()
{
  const auto fm = []( auto x ) { return raw( timespan_t::from_millis( x ) ); };
  const auto fs = []( auto x ) { return raw( timespan_t::from_seconds( x ) ); };
  const auto fn = []( auto x ) { return raw( timespan_t::from_minutes( x ) ); };

  table<i32>( "MILLIS_I32", { 0, 1, -1, 1500, -86400000, 2147483647, -2147483647 - 1 }, fm );
  table<i64>( "MILLIS_I64", { 0, 3000000000, -3000000000, P53 + 1, -P53 - 1, MAX, MIN }, fm );
  table<u32>( "MILLIS_U32", { 0, 250, 2147483648u, 4294967295u }, fm );
  table<double>( "MILLIS_F64", { 0.0, 0.999, 1.5, 2.5, 1999.9999, 9007199254740992.0, 1e15, 0.49999 }, fm );
  table<double>( "MILLIS_F64_NEGATIVE", { -0.999, -1.0, -1.5, -2.5, -1999.9999, -0.0 }, fm );
  table<float>( "MILLIS_F32", { 0.75f, 1.5f, -1.5f, -0.9f, 16777216.0f, 1e10f, -1e10f }, fm );

  table<i32>( "SECONDS_I32", { 0, 1, -1, 90, -300, 2147483, -2147483 }, fs );
  table<i64>( "SECONDS_I64", { 0, 2147484, -2147484, 4294968, P53 + 1, -P53 - 1, MAX / 1000, MIN / 1000 }, fs );
  // The product is not an integer although the decimal looks like whole milliseconds.
  table( "SECONDS_F64", with<double>( { 0.0, 1.5, 0.0015, 0.0009, 1.9999, 12.3456 }, 8,
         []( int k ) { return k / 1000.0; }, [ & ]( double x ) { return fs( x ) != std::llround( x * 1000 ); } ), fs );
  table<double>( "SECONDS_F64_NEGATIVE", { -1.5, -0.0015, -0.0009, -1.9999, -12.3456, -4.0001 }, fs );
  // Single precision: the product is rounded to a float before it is truncated.
  auto f32s = with<float>( { 0.5f, 1.5f, -0.25f, 0.1f }, 6, []( int k ) { return k / 1000.0f; },
                           [ & ]( float x ) { return fs( x ) != fs( double( x ) ); } );
  f32s.insert( f32s.end(), { 16777.217f, 123456.789f, -123456.789f, 5000000.5f } );
  table( "SECONDS_F32", f32s, fs );
  table<u32>( "SECONDS_U32", { 0, 1, 3600, 2147484, 4294967 }, fs );
  table<u32>( "SECONDS_U32_WRAP", { 4294968, 5000000, 4294967295u, 2147483648u + 7 }, fs );

  table<i32>( "MINUTES_I32", { 0, 1, -1, 15, 35791, -35791 }, fn );
  table<i64>( "MINUTES_I64", { 35792, -35792, 71583, 100000000001, MAX / 60000, MIN / 60000 }, fn );
  table( "MINUTES_F64", with<double>( { 0.0, 0.5, 1.5, -1.5, 0.00001, 1.99999, -1.99999 }, 6,
         []( int k ) { return k / 60000.0; }, [ & ]( double x ) { return fn( x ) != std::llround( x * 60000 ); } ), fn );
  auto f32m = with<float>( { 0.5f, -1.25f, 0.1f }, 6, []( int k ) { return k / 60000.0f; },
                           [ & ]( float x ) { return fn( x ) != fn( double( x ) ); } );
  f32m.insert( f32m.end(), { 1234.567f, -98765.43f } );
  table( "MINUTES_F32", f32m, fn );
  table<u32>( "MINUTES_U32", { 0, 2, 71582, 71583, 100000, 4294967295u }, fn );

  // Multiplying by 1.0 / 1000 is not the same as dividing by 1000.
  const auto ts = []( i64 t ) { return ms( t ).total_seconds(); };
  const auto tm = []( i64 t ) { return ms( t ).total_minutes(); };
  table<i64>( "TOTAL_SECONDS", { 0, 1, 1000, 1500, -1500, 60000, -250 }, ts );
  table( "TOTAL_SECONDS_LAST_BIT", with<i64>( { -9 }, 8, []( int k ) { return i64( k ); },
         [ & ]( i64 t ) { return ts( t ) != static_cast<double>( t ) / 1000; } ), ts );
  table<i64>( "TOTAL_SECONDS_HUGE", { P53 + 1, P53 + 3, -P53 - 1, MAX, MIN }, ts );
  table<i64>( "TOTAL_MINUTES", { 0, 60000, -60000, 90000, 1, MAX, MIN }, tm );
  table( "TOTAL_MINUTES_LAST_BIT", with<i64>( {}, 8, []( int k ) { return i64( k ); },
         [ & ]( i64 t ) { return tm( t ) != static_cast<double>( t ) / 60000; } ), tm );

  using LL = std::vector<std::pair<i64, i64>>;
  const LL sums = { { 1, 2 }, { -5, 3 }, { 1500, -1500 }, { P53, 1 }, { MAX - 1, 1 }, { MIN + 1, -1 }, { MIN, MAX }, { 0, MIN } };
  table( "ADD", sums, []( i64 a, i64 b ) { return raw( ms( a ) + ms( b ) ); } );
  const LL diffs = { { 1, 2 }, { -5, 3 }, { 1500, 1500 }, { P53, -1 }, { MAX, MAX }, { MIN + 1, 1 }, { -1, MIN }, { MAX - 2, -2 } };
  table( "SUB", diffs, []( i64 a, i64 b ) { return raw( ms( a ) - ms( b ) ); } );
  table<i64>( "NEG", { 0, 1, -1, 1500, P53 + 1, MAX, MIN + 1 }, []( i64 a ) { return raw( -ms( a ) ); } );
  const LL rems = { { 7, 3 }, { -7, 3 }, { 7, -3 }, { -7, -3 }, { 6, 3 }, { 100, 1500 }, { P53 + 1, 2 }, { MIN, 1000 }, { MAX, MIN } };
  table( "REM", rems, []( i64 a, i64 b ) { return raw( ms( a ) % ms( b ) ); } );

  const auto mul = []( i64 t, auto x ) { return raw( ms( t ) * x ); };
  const auto div = []( i64 t, auto x ) { return raw( ms( t ) / x ); };
  table<i64, i32>( "MUL_I32", { { 1500, 3 }, { 1500, -3 }, { -7, 0 }, { 3000000, 1000000 }, { P53 + 1, 3 }, { MAX, 1 }, { MAX, -1 } }, mul );
  table<i64, i64>( "MUL_I64", { { 1500, 3 }, { -2, 3000000000 }, { 3, P53 + 1 }, { 1, MIN }, { -1, MAX } }, mul );
  table<i64, u32>( "MUL_U32", { { 1500, 3 }, { -1500, 3 }, { -1, 4294967295u }, { 2, 4294967295u }, { 1000000, 3000000000u } }, mul );
  table<i64, i32>( "DIV_I32", { { 7, 2 }, { -7, 2 }, { 7, -2 }, { -7, -2 }, { 1, 1000 }, { -999, 1000 }, { P53 + 1, 1 }, { MIN, 3 }, { MAX, 2 } }, div );
  table<i64, i64>( "DIV_I64", { { 10, 3 }, { -10, 3 }, { P53 + 3, 1 }, { MAX, MAX }, { MIN, MAX }, { 5, MIN }, { 90000000000, 3000000000 } }, div );
  table<i64, u32>( "DIV_U32", { { 10, 3 }, { -10, 3 }, { -10, 4294967295u }, { MIN, 2 }, { -9000000000, 3000000000u } }, div );

  // Gross "round", "floor" and "f32" ports each differ on some of these.
  std::vector<std::pair<i64, double>> md = { { 1500, 1.0 }, { 1500, 0.5 }, { 1501, 0.5 }, { -1501, 0.5 }, { 1501, -0.5 }, { 1000, 1.1 }, { 1500, 0.0 }, { 3, 0.9999 }, { -3, 0.9999 }, { 1500, 0.7692307692307692 } };
  for ( int k = 1, n = 0; n < 6; k++ )
    if ( i64 r = mul( k, 1.15 ); r != std::llround( k * 1.15 ) && k * 115 % 100 == 0 )
    {
      md.push_back( { k, 1.15 } );
      n++;
    }
  table( "MUL_F64", md, mul );
  table<i64, double>( "MUL_F64_HUGE", { { P53 + 1, 1.0 }, { -P53 - 1, 1.0 }, { P53 + 3, 0.5 }, { MAX, 0.5 }, { MIN, 1.0 }, { MIN, 0.75 } }, mul );
  table<i64, float>( "MUL_F32", { { 1500, 1.5f }, { 1501, 0.5f }, { -1501, 0.5f }, { 1000, 1.1f }, { 10, 0.7f }, { 1000, 0.3f }, { 100000, 0.9f }, { 123457, 1.3f } }, mul );
  table<i64, float>( "MUL_F32_BIG", { { 16777217, 1.0f }, { -16777217, 1.0f }, { 86400001, 0.5f }, { 3600000, 1.1f }, { P53, 0.1f } }, mul );

  std::vector<std::pair<i64, double>> dd = { { 1500, 2.0 }, { 1501, 2.0 }, { -1501, 2.0 }, { 1500, 1.3 }, { 1500, -1.3 }, { 1, 0.001 }, { 0, 5.0 }, { -1999, 1000.0 } };
  for ( int k = 1, n = 0; n < 6 && k < 100000; k++ )
    if ( div( k, 1.1 ) != mul( k, 1.0 / 1.1 ) )
    {
      dd.push_back( { k, 1.1 } );
      n++;
    }
  table( "DIV_F64", dd, div );
  table<i64, double>( "DIV_F64_HUGE", { { P53 + 1, 1.0 }, { -P53 - 1, 1.0 }, { MAX, 2.0 }, { MIN, 1.0 }, { MIN, -3.0 } }, div );
  table<i64, float>( "DIV_F32", { { 1501, 2.0f }, { -1501, 2.0f }, { 1500, 1.3f }, { 1000, 0.1f }, { 7, 0.7f }, { 9, 0.3f }, { 16777217, 1.0f }, { 3600001, 1.1f }, { -86400001, 0.9f } }, div );

  const auto ratio = []( i64 a, i64 b ) { return ms( a ) / ms( b ); };
  table( "RATIO", LL{ { 3000, 1500 }, { 1000, 3000 }, { -1000, 3000 }, { 1, 1000 }, { 7, 10 }, { 0, 5 }, { 0, -5 }, { 1500, 1300 } }, ratio );
  table( "RATIO_HUGE", LL{ { P53 + 1, 1 }, { 1, P53 + 1 }, { P53 + 1, P53 + 3 }, { MAX, MIN }, { MAX, 3 }, { MIN, 7 } }, ratio );

  const auto show = []( i64 t ) { return fmt::format( "{}", ms( t ) ); };
  table<i64>( "DISPLAY", { 0, 1, 10, 100, 1000, 1500, 61001, 3599999, 86400000 }, show );
  table<i64>( "DISPLAY_NEGATIVE", { -1, -10, -500, -999, -1000, -1500, -61001 }, show );
  table<i64>( "DISPLAY_HUGE", { P53 + 1, 123456789012345678, -123456789012345678, MAX, MIN }, show );

  // A few lines in the style of the engine's own callers: everything together.
  std::vector<std::pair<i32, double>> casts;
  for ( int k = 0; k < 12; k++ )
    casts.push_back( { 500 + 137 * k, 1.0 + 0.07 * k } );
  table( "CAST_LOOP", casts, []( i32 base, double haste ) {
    timespan_t gcd = timespan_t::from_millis( base ) / haste, now = timespan_t::from_seconds( 0.1 * haste );
    if ( gcd < timespan_t::from_millis( 750 ) )
      gcd = timespan_t::from_millis( 750 );
    for ( int i = 1; i <= 9; i++ )
    {
      now += i % 3 ? gcd : gcd * 1.5f;
      now -= ( now % timespan_t::from_seconds( 1 ) ) / 4;
    }
    now *= haste;
    now /= 3u;
    return raw( now );
  } );

  for ( auto [ label, v ] : { std::pair{ "ZERO", timespan_t::zero() }, { "MAX", timespan_t::max() }, { "MIN", timespan_t::min() }, { "DEFAULT", timespan_t() } } )
    std::printf( "%sconst %s: i64 = %s;\n", label == std::string( "ZERO" ) ? "\n" : "", label, lit( raw( v ) ).c_str() );
}
