// Prints the expected values of the hidden and public tests, computed by the
// SimulationCraft C++ code. GPL-3.0, like the code it includes.
// Usage: oracle <engine|uniform|normal|timespan|public>
// RNG_HEADER is the header to test: the original "util/rng.hpp" or the cut
// down "rng.hpp" in repo/cpp. See regenerate.sh.
#include RNG_HEADER

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <numeric>
#include <string>
#include <type_traits>
#include <vector>

using namespace rng;
using std::vector;
using X128 = xorshift128_t;
using X256 = xoshiro256plus_t;
using X1024 = xorshift1024_t;
template <typename E>
using R = basic_rng_t<E>;
using T = timespan_t;

static std::string lit( double v )
{
  char b[64];
  for ( int p = 15; p <= 17; p++ )
  {
    snprintf( b, sizeof b, "%.*g", p, v );
    if ( strtod( b, nullptr ) == v ) break;
  }
  if ( !strpbrk( b, ".e" ) ) strcat( b, ".0" );
  return b;
}
static std::string lit( bool v ) { return v ? "true" : "false"; }
static std::string lit( T v ) { return std::to_string( T::to_native( v ) ); }
template <typename I, typename = std::enable_if_t<std::is_integral_v<I>>>
static std::string lit( I v )
{
  if ( std::is_same_v<I, uint64_t> && v > 0xffffffff )
  {
    char b[32];
    snprintf( b, sizeof b, "0x%016llx", static_cast<unsigned long long>( v ) );
    return b;
  }
  return std::to_string( v );
}
template <typename V>
static void out( const char* name, const char* type, const vector<V>& v )
{
  printf( "const %s: [%s; %zu] = [", name, type, v.size() );
  size_t col = 200;
  for ( V x : v )
  {
    std::string s = lit( x );
    if ( col + s.size() > 94 ) { printf( "\n   " ); col = 3; }
    printf( " %s,", s.c_str() );
    col += s.size() + 2;
  }
  printf( "\n];\n" );
}
static T ms( int64_t v ) { return T::from_millis( v ); }
template <typename F>
static auto many( int n, F f )
{
  vector<std::decay_t<decltype( f() )>> v;
  for ( int i = 0; i < n; i++ ) v.push_back( f() );
  return v;
}

template <typename E>
static vector<uint64_t> raw( const vector<uint64_t>& seeds, int n )
{
  vector<uint64_t> v;
  for ( uint64_t s : seeds )
  {
    E e{};
    e.seed( s );
    for ( int i = 0; i < n; i++ ) v.push_back( e.next() );
  }
  return v;
}

static void engine()
{
  const vector<uint64_t> seeds = { 0, 1, 20261231, 0x8000000000000000, UINT64_MAX };
  out( "XORSHIFT128", "u64", raw<X128>( seeds, 6 ) );
  out( "XOSHIRO256PLUS", "u64", raw<X256>( seeds, 6 ) );
  out( "XORSHIFT1024", "u64", raw<X1024>( { 0, 1, UINT64_MAX }, 18 ) );
  {
    X1024 e{};
    e.seed( 7 );
    for ( int i = 0; i < 5; i++ ) e.next();
    e.seed( 7 );
    out( "XORSHIFT1024_SEEDED_AGAIN", "u64", many( 18, [&] { return e.next(); } ) );
  }
}

template <typename E>
static vector<double> reals( uint64_t seed, int n )
{
  R<E> r{};
  r.seed( seed );
  return many( n, [&] { return r.real(); } );
}

static void uniform()
{
  out( "REAL_XORSHIFT128", "f64", reals<X128>( 42, 6 ) );
  out( "REAL_XOSHIRO256PLUS", "f64", reals<X256>( 42, 6 ) );
  out( "REAL_XORSHIFT1024", "f64", reals<X1024>( 42, 6 ) );
  {
    R<X256> r{};
    r.seed( 5 );
    vector<bool> v;
    for ( double c : { 0.5, 0.1, 0.9 } )
      for ( int i = 0; i < 16; i++ ) v.push_back( r.roll( c ) );
    out( "ROLL", "bool", v );
  }
  {
    R<X256> r{};
    r.seed( 6 );
    vector<double> v;
    for ( int i = 0; i < 3; i++ )
    {
      v.push_back( r.range( -3.5, 12.25 ) );
      v.push_back( r.range( 5.0, 5.0 ) );
      v.push_back( r.range( -1e-3, 1e9 ) );
      v.push_back( r.range( -0.75, -0.25 ) );
    }
    out( "RANGE", "f64", v );
    out( "RANGE_MAX", "f64", many( 6, [&] { return r.range( 0.3 ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 8 );
    out( "INT_SMALL", "i32", many( 24, [&] { return r.range( -3, 4 ); } ) );
    out( "INT_NEGATIVE", "i64", many( 12, [&] { return r.range( int64_t( -1000 ), int64_t( -10 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 9 );
    const int64_t q = int64_t( 1 ) << 62;
    const uint64_t u = uint64_t( 1 ) << 60;
    out( "INT_WIDE", "i64", many( 6, [&] { return r.range( -q, q ); } ) );
    out( "INT_ROUNDED", "u64", many( 6, [&] { return r.range( u + 1, u + 1027 ); } ) );
    out( "INT_MAX_U8", "u8", many( 8, [&] { return r.range( uint8_t( 255 ) ); } ) );
    out( "INT_MAX_U64", "u64", many( 8, [&] { return r.range( uint64_t( 10 ) ); } ) );
    out( "INT_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 10 );
    vector<int> a( 7 );
    std::iota( a.begin(), a.end(), 0 );
    out( "PICK", "i32", many( 16, [&] { return r.range( a ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 11 );
    for ( int n : { 10, 1, 0, 5 } )
    {
      vector<int> a( n );
      std::iota( a.begin(), a.end(), 0 );
      r.shuffle( a.begin(), a.end() );
      if ( n > 1 ) out( n == 10 ? "SHUFFLE_10" : "SHUFFLE_5", "i32", a );
    }
    out( "SHUFFLE_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 12 );
    out( "RESEED", "u64", many( 4, [&] { return r.reseed(); } ) );
    out( "RESEED_AFTER", "f64", many( 3, [&] { return r.real(); } ) );
    R<X1024> s{};
    s.seed( 12 );
    s.real();
    out( "RESEED_1024", "u64", many( 3, [&] { return s.reseed(); } ) );
    out( "RESEED_1024_AFTER", "f64", many( 3, [&] { return s.real(); } ) );
  }
}

static vector<double> map( double ( *f )( double ), vector<double> v )
{
  for ( double& x : v ) x = f( x );
  return v;
}

static void normal()
{
  out( "CDF_CENTER", "f64", map( stdnormal_cdf, { -0.66, -0.3, -1e-9, 0.0, 0.125, 0.5, 0.66 } ) );
  out( "CDF_MIDDLE", "f64", map( stdnormal_cdf, { -4.0, -2.5, -1.0, -0.67, 0.67, 1.0, 1.96, 3.99 } ) );
  out( "CDF_TAIL", "f64", map( stdnormal_cdf, { -37.0, -20.0, -8.0, -4.01, 4.01, 5.5 } ) );
  out( "INV_CENTER", "f64", map( stdnormal_inv, { 0.025, 0.1, 0.3, 0.49, 0.6, 0.9, 0.975 } ) );
  out( "INV_TAIL", "f64", map( stdnormal_inv, { 1e-300, 1e-20, 1e-6, 0.02, 0.98, 0.9999 } ) );
  {
    R<X256> r{};
    r.seed( 100 );
    out( "GAUSS", "f64", many( 11, [&] { return r.gauss( 10.0, 2.5 ); } ) );
    out( "GAUSS_AFTER", "f64", many( 2, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 101 );
    vector<double> v;
    v.push_back( r.gauss( 0.0, 1.0 ) );
    v.push_back( r.gauss( 7.0, 0.0 ) );
    v.push_back( r.gauss( 100.0, 20.0 ) );
    v.push_back( r.gauss( -4.0, 0.0 ) );
    v.push_back( r.real() );
    out( "PAIR", "f64", v );
  }
  {
    R<X256> r{};
    r.seed( 102 );
    vector<double> v;
    v.push_back( r.gauss( 0.0, 1.0 ) );
    r.seed( 102 );
    v.push_back( r.gauss( 0.0, 1.0 ) );
    v.push_back( r.gauss( 0.0, 1.0 ) );
    v.push_back( r.gauss( 0.0, 1.0 ) );
    out( "PAIR_SEED", "f64", v );
  }
  {
    R<X256> r{};
    r.seed( 103 );
    vector<double> v;
    v.push_back( r.gauss( 0.0, 1.0 ) );
    r.reset();
    v.push_back( r.gauss( 0.0, 1.0 ) );
    r.reseed();
    v.push_back( r.gauss( 0.0, 1.0 ) );
    v.push_back( r.gauss( 0.0, 1.0 ) );
    out( "PAIR_CLEARED", "f64", v );
  }
  {
    R<X256> r{};
    r.seed( 104 );
    vector<double> v;
    for ( int i = 0; i < 4; i++ )
    {
      v.push_back( r.gauss_ab( 10.0, 3.0, 8.0, 15.0 ) );
      v.push_back( r.gauss_ab( 0.0, 1.0, 2.0, 3.0 ) );
    }
    out( "GAUSS_AB", "f64", v );
    out( "GAUSS_AB_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 105 );
    vector<double> v;
    v.push_back( r.gauss( 0.0, 1.0 ) );
    v.push_back( r.gauss_ab( 0.0, 1.0, -1.0, 1.0 ) );
    v.push_back( r.gauss( 0.0, 1.0 ) );
    out( "GAUSS_AB_PAIR", "f64", v );
  }
  {
    R<X256> r{};
    r.seed( 106 );
    vector<double> v;
    for ( int i = 0; i < 4; i++ )
    {
      v.push_back( r.gauss_a( 1.0, 2.0, 0.5 ) );
      v.push_back( r.gauss_b( 1.0, 2.0, 0.5 ) );
    }
    out( "GAUSS_ONE_SIDE", "f64", v );
  }
  {
    R<X256> r{};
    r.seed( 107 );
    out( "EXPONENTIAL", "f64", many( 8, [&] { return r.exponential( 3.5 ); } ) );
    out( "EXPONENTIAL_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 108 );
    out( "EXGAUSS", "f64", many( 7, [&] { return r.exgauss( 5.0, 1.5, 2.0 ); } ) );
    out( "EXGAUSS_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 109 );
    out( "GAUSS_UINT", "u32", many( 16, [&] { return r.gauss( 3u, 4u ); } ) );
    out( "EXGAUSS_UINT", "u32", many( 24, [&] { return r.exgauss( 6u, 2u, 3u ); } ) );
  }
}

static void timespan()
{
  {
    R<X256> r{};
    r.seed( 200 );
    out( "RANGE_TIME", "i64", many( 16, [&] { return r.range( ms( -4 ), ms( 3 ) ); } ) );
    out( "RANGE_TIME_LONG", "i64", many( 6, [&] { return r.range( ms( 1500 ), ms( 90000 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 201 );
    out( "GAUSS_TIME", "i64", many( 20, [&] { return r.gauss( ms( 300 ), ms( 400 ) ); } ) );
    out( "GAUSS_TIME_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
  {
    R<X256> r{};
    r.seed( 202 );
    out( "GAUSS_AB_TIME", "i64", many( 12, [&] { return r.gauss_ab( ms( -50 ), ms( 30 ), ms( -90 ), ms( -20 ) ); } ) );
    out( "GAUSS_A_TIME", "i64", many( 12, [&] { return r.gauss_a( ms( 0 ), ms( 40 ), ms( -60 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 203 );
    out( "GAUSS_B_TIME", "i64", many( 16, [&] { return r.gauss_b( ms( 100 ), ms( 200 ), ms( 250 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 204 );
    out( "EXPONENTIAL_TIME", "i64", many( 12, [&] { return r.exponential( ms( 1500 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 205 );
    out( "EXGAUSS_TIME", "i64", many( 24, [&] { return r.exgauss( ms( 200 ), ms( 50 ), ms( 80 ) ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 206 );
    truncated_gauss_t g( ms( 100 ), ms( 150 ) );
    out( "TRUNCATED", "i64", many( 16, [&] { return r.gauss( g ); } ) );
    out( "TRUNCATED_CDF", "f64", vector<double>{ g.min_cdf(), g.max_cdf() } );
    truncated_gauss_t h( ms( -20 ), ms( 60 ), ms( -100 ), ms( 40 ) );
    out( "TRUNCATED_BOUNDS", "i64", many( 16, [&] { return r.gauss( h ); } ) );
    out( "TRUNCATED_BOUNDS_CDF", "f64", vector<double>{ h.min_cdf(), h.max_cdf() } );
  }
  {
    R<X256> r{};
    r.seed( 207 );
    truncated_gauss_t g( ms( 1000 ), ms( 200 ), ms( 900 ), ms( 1300 ) );
    out( "CACHED_FIRST", "i64", many( 3, [&] { return r.gauss( g ); } ) );
    g.mean = ms( 5000 );
    g.stddev = ms( 1000 );
    g.min = ms( 0 );
    g.max = ms( 4000 );
    out( "CACHED_CHANGED", "i64", many( 6, [&] { return r.gauss( g ); } ) );
  }
  {
    R<X256> r{};
    r.seed( 208 );
    truncated_gauss_t g( ms( 500 ), ms( 100 ), ms( 450 ) );
    out( "TRUNCATED_EXGAUSS", "i64", many( 24, [&] { return r.exgauss( g, ms( 70 ) ); } ) );
    out( "TRUNCATED_EXGAUSS_AFTER", "f64", many( 1, [&] { return r.real(); } ) );
  }
}

static void public_tests()
{
  out( "RAW", "u64", raw<X256>( { 1234 }, 4 ) );
  out( "REAL", "f64", reals<X256>( 1234, 4 ) );
  R<X256> r{};
  r.seed( 1234 );
  out( "DICE", "i32", many( 10, [&] { return r.range( 1, 7 ); } ) );
  out( "GAUSS", "f64", many( 3, [&] { return r.gauss( 100.0, 15.0 ); } ) );
  R<X256> q{};
  q.seed( 1234 );
  truncated_gauss_t g( ms( 1500 ), ms( 250 ) );
  out( "SPREAD", "i64", many( 5, [&] { return q.gauss( g ); } ) );
}

int main( int argc, char** argv )
{
  const std::string s = argc == 2 ? argv[ 1 ] : "";
  if ( s == "engine" ) engine();
  else if ( s == "uniform" ) uniform();
  else if ( s == "normal" ) normal();
  else if ( s == "timespan" ) timespan();
  else if ( s == "public" ) public_tests();
  else return 2;
  return 0;
}
