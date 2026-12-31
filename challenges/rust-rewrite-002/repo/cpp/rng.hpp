// ==========================================================================
// Dedmonwakeen's Raid DPS/TPS Simulator.
// Send questions to natehieter@gmail.com
//
// Changed for ModelPuddle challenge rust-rewrite-002 on 2026-12-31: cut down
// from engine/util/rng.hpp of SimulationCraft
// (https://github.com/simulationcraft/simc, commit
// b456fe1573fba7f6bed6eeaf079013d539c21462). GPL-3.0. What was cut: debug
// output, a compile-time gauss() overload, the rng_t type and some comments.
// The original file is split in two here: rng.hpp and rng_impl.hpp.
// ==========================================================================

#pragma once

#include <array>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <iterator>
#include <limits>
#include <type_traits>
#include <utility>

#include "timespan.hpp"

namespace rng {

double stdnormal_cdf( double u );
double stdnormal_inv( double u );

// CDF cached truncated timespan_t gaussian distribution
struct truncated_gauss_t
{
private:
  double _min_cdf = 0.0;
  double _max_cdf = 0.0;
  bool _cdf_set = false;

public:
  timespan_t mean;
  timespan_t stddev;
  timespan_t min;
  timespan_t max;

  truncated_gauss_t( timespan_t m, timespan_t s, timespan_t min = 0_ms, timespan_t max = timespan_t::min() )
    : mean( m ), stddev( s ), min( min ), max( max )
  {}

  double min_cdf() const { return _min_cdf; }
  double max_cdf() const { return _max_cdf; }
  void calculate_cdf();
};

/// Random number generator wrapper around an rng engine
template <typename Engine>
struct basic_rng_t
{
public:
  explicit basic_rng_t() = default;

  basic_rng_t(const basic_rng_t&) = delete;
  basic_rng_t& operator=(const basic_rng_t&) = delete;

  /// Return engine name
  const char* name() const {
    return engine.name();
  }

  /// Seed rng engine
  void seed( uint64_t s ) {
    engine.seed( s );
  }

  /// Reseed using current state
  uint64_t reseed();

  /// Reset any state
  void reset();

  /// Uniform distribution in range [0..1)
  double real();

  /// Bernoulli Distribution
  bool roll( double chance );

  /// Uniform distribution in the range [min..max)
  double range( double min, double max );

  /// Uniform distribution in the range [0.0..max)
  double range( double max );

  /// Uniform distribution in the range [min..max)
  template <typename T, typename = std::enable_if_t<std::numeric_limits<T>::is_integer>>
  T range( T min, T max )
  {
    return static_cast<T>( std::floor( range( static_cast<double>( min ), static_cast<double>( max ) ) ) );
  }

  /// Uniform distribution in the range [0.0..max)
  template <typename T, typename = std::enable_if_t<std::numeric_limits<T>::is_integer>>
  T range( T max )
  {
    return range<T>( T{}, max );
  }

  // Uniform distribution in the range [first iterator..last iterator)
  template <
    typename T,
    typename std::enable_if_t<
      std::is_base_of_v<std::forward_iterator_tag, typename std::iterator_traits<T>::iterator_category>, int> = 0>
  T range( T first, T last )
  {
    return first + range( std::distance( first, last ) );
  }

  // Uniform distribution across [container.front()..container.back()]
  template <typename T, typename U = std::remove_reference_t<decltype( *std::begin( std::declval<T&>() ) )>>
  U& range( T& container )
  {
    return *range( container.begin(), container.end() );
  }

  /// Gaussian Distribution, Non-truncated
  double gauss( double mean, double stddev );

  /// Truncated Gaussian Distribution
  double gauss_ab( double mean, double stddev, double min, double max );
  double gauss_a( double mean, double stddev, double min );
  double gauss_b( double mean, double stddev, double max );

  /// Exponential Distribution
  double exponential( double nu );

  /// Exponentially Modified Gaussian Distribution
  double exgauss( double gauss_mean, double gauss_stddev, double exp_nu );

  template <typename T, typename = std::enable_if_t<!std::numeric_limits<T>::is_signed>>
  T gauss( T mean, T stddev )
  {
    return static_cast<T>( gauss_a( static_cast<double>( mean ), static_cast<double>( stddev ), 0.0 ) );
  }

  template <typename T, typename = std::enable_if_t<!std::numeric_limits<T>::is_signed>>
  T exgauss( T gauss_mean, T gauss_stddev, T exp_nu )
  {
    return static_cast<T>( gauss_a( static_cast<double>( gauss_mean ), static_cast<double>( gauss_stddev ), 0.0 ) +
                           exponential( static_cast<double>( exp_nu ) ) );
  }

  /// Timespan uniform distribution in the range [min..max)
  timespan_t range( timespan_t min, timespan_t max );

  /// Timespan Truncated Gaussian Distribution
  timespan_t gauss( timespan_t mean, timespan_t stddev );
  timespan_t gauss_ab( timespan_t mean, timespan_t stddev, timespan_t min, timespan_t max );
  timespan_t gauss_a( timespan_t mean, timespan_t stddev, timespan_t min );
  timespan_t gauss_b( timespan_t mean, timespan_t stddev, timespan_t max );

  /// Timespan Exponential Distribution
  timespan_t exponential( timespan_t nu );

  /// Timespan exponentially Modified Gaussian Distribution
  timespan_t exgauss( timespan_t mean, timespan_t stddev, timespan_t nu );

  /// Timespan CDF-cached Truncated Gaussian Distribution
  timespan_t gauss( truncated_gauss_t& g );
  timespan_t exgauss( truncated_gauss_t& g, timespan_t nu );

  /// Shuffle a range
  template <
    typename T,
    typename std::enable_if_t<
      std::is_same_v<typename std::iterator_traits<T>::iterator_category, std::random_access_iterator_tag>, int> = 0>
  void shuffle( T first, T last )
  {
    using diff_t = typename std::iterator_traits<T>::difference_type;
    diff_t n = last - first;
    for ( diff_t i = 0; i < n - 1; i++ )
      std::swap( first[ i ], first[ range( i, n ) ] );
  }

private:
  Engine engine;
  // Allow re-use of unused ( but necessary ) random number of a previous call to gauss()
  double gauss_pair_value = 0.0;
  bool   gauss_pair_use = false;
};

/// RNG Engines (credits are in rng.cpp)

struct xorshift128_t
{
  uint64_t next() noexcept;
  void seed( uint64_t start ) noexcept;
  const char* name() const noexcept;
private:
  std::array<uint64_t, 2> s;
};

struct xoshiro256plus_t
{
  uint64_t next() noexcept;
  void seed( uint64_t start ) noexcept;
  const char* name() const noexcept;
private:
  std::array<uint64_t, 4> s;
};

struct xorshift1024_t
{
  uint64_t next() noexcept;
  void seed( uint64_t start ) noexcept;
  const char* name() const noexcept;
private:
  std::array<uint64_t, 16> s;
  int p;
};

} // rng

#include "rng_impl.hpp"
