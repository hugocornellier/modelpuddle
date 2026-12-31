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

// Included at the end of rng.hpp.

namespace rng {

template <typename Engine>
uint64_t basic_rng_t<Engine>::reseed()
{
  const uint64_t s = engine.next();
  seed( s );
  reset();
  return s;
}

template <typename Engine>
void basic_rng_t<Engine>::reset()
{
  gauss_pair_value = 0;
  gauss_pair_use = false;
}

template <typename Engine>
inline double basic_rng_t<Engine>::real()
{
  uint64_t ui64 = engine.next();
  ui64 &= 0x000fffffffffffff;
  ui64 |= 0x3ff0000000000000;
  union { uint64_t ui64; double d; } u;
  u.ui64 = ui64;
  return u.d - 1.0;
}

template <typename Engine>
bool basic_rng_t<Engine>::roll( double chance )
{
  if ( chance <= 0 ) return false;
  if ( chance >= 1 ) return true;
  return real() < chance;
}

template <typename Engine>
double basic_rng_t<Engine>::range( double min, double max )
{
  assert( min <= max );
  return min + real() * ( max - min );
}

template <typename Engine>
double basic_rng_t<Engine>::range( double max )
{
  assert( 0.0 <= max );
  return real() * max;
}

/**
 * @brief Gaussian Distribution
 *
 * This code adapted from ftp://ftp.taygeta.com/pub/c/boxmuller.c
 * Implements the Polar form of the Box-Muller Transformation
 *
 * (c) Copyright 1994, Everett F. Carter Jr.
 *     Permission is granted by the author to use
 *     this software for any application provided this
 *     copyright notice is preserved.
 */
template <typename Engine>
double basic_rng_t<Engine>::gauss( double mean, double stddev )
{
  assert(stddev >= 0 && "Calling gauss with negative stddev");

  if ( stddev == 0 )
    return mean;

  if ( gauss_pair_use )
  {
    gauss_pair_use = false;
    return mean + gauss_pair_value * stddev;
  }

  double x1, x2, w, y1, y2;
  do
  {
    x1 = 2.0 * real() - 1.0;
    x2 = 2.0 * real() - 1.0;
    w = x1 * x1 + x2 * x2;
  }
  while ( w >= 1.0 || w == 0.0 );

  w = std::sqrt( ( -2.0 * std::log( w ) ) / w );
  y1 = x1 * w;
  y2 = x2 * w;

  gauss_pair_value = y2;
  gauss_pair_use = true;

  return mean + y1 * stddev;
}

template <typename Engine>
double basic_rng_t<Engine>::gauss_ab( double mean, double stddev, double min, double max )
{
  assert( stddev >= 0.0 && "Stddev must be non-negative." );
  assert( min <= max && "Minimum must be less than or equal to maximum." );

  if ( stddev == 0.0 )
  {
    assert( mean >= min && mean <= max && "Mean must be contained within the interval [min, max]" );
    return mean;
  }

  if ( min == max )
    return min;

  double min_cdf      = stdnormal_cdf( ( min - mean ) / stddev );
  double max_cdf      = stdnormal_cdf( ( max - mean ) / stddev );
  double uniform      = real();
  double rescaled_cdf = min_cdf + uniform * ( max_cdf - min_cdf );
  return mean + stddev * stdnormal_inv( rescaled_cdf );
}

template <typename Engine>
double basic_rng_t<Engine>::gauss_a( double mean, double stddev, double min )
{
  return gauss_ab( mean, stddev, min, std::numeric_limits<double>::infinity() );
}

template <typename Engine>
double basic_rng_t<Engine>::gauss_b( double mean, double stddev, double max )
{
  return gauss_ab( mean, stddev, -std::numeric_limits<double>::infinity(), max );
}

template <typename Engine>
double basic_rng_t<Engine>::exponential( double nu )
{
  double x;
  do { x = real(); } while ( x >= 1.0 ); // avoid ln(k) where k <= 0. this should be guaranteed by `real()`, but just in case
  return - std::log( 1 - x ) * nu;
}

template <typename Engine>
double basic_rng_t<Engine>::exgauss( double gauss_mean, double gauss_stddev, double exp_nu )
{
  return gauss( gauss_mean, gauss_stddev ) + exponential( exp_nu );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::range( timespan_t min, timespan_t max )
{
  return timespan_t::from_native( range( timespan_t::to_native( min ), timespan_t::to_native( max ) ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::gauss( timespan_t mean, timespan_t stddev )
{
  return timespan_t::from_native( gauss_a( static_cast<double>( timespan_t::to_native( mean ) ),
                                           static_cast<double>( timespan_t::to_native( stddev ) ),
                                           0.0 ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::gauss_ab( timespan_t mean, timespan_t stddev, timespan_t min, timespan_t max )
{
  return timespan_t::from_native( gauss_ab( static_cast<double>( timespan_t::to_native( mean ) ),
                                            static_cast<double>( timespan_t::to_native( stddev ) ),
                                            static_cast<double>( timespan_t::to_native( min ) ),
                                            static_cast<double>( timespan_t::to_native( max ) ) ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::gauss_a( timespan_t mean, timespan_t stddev, timespan_t min )
{
  return timespan_t::from_native( gauss_a( static_cast<double>( timespan_t::to_native( mean ) ),
                                           static_cast<double>( timespan_t::to_native( stddev ) ),
                                           static_cast<double>( timespan_t::to_native( min ) ) ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::gauss_b( timespan_t mean, timespan_t stddev, timespan_t max )
{
  return timespan_t::from_native( gauss_ab( static_cast<double>( timespan_t::to_native( mean ) ),
                                            static_cast<double>( timespan_t::to_native( stddev ) ),
                                            0.0,
                                            static_cast<double>( timespan_t::to_native( max ) ) ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::exponential( timespan_t nu )
{
  return timespan_t::from_native( exponential( static_cast<double>( timespan_t::to_native( nu ) ) ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::exgauss( timespan_t mean, timespan_t stddev, timespan_t nu )
{
  return gauss( mean, stddev ) + exponential( nu );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::gauss( truncated_gauss_t& g )
{
  assert( g.stddev >= 0_ms && "Stddev must be non-negative." );
  if ( g.stddev == 0_ms )
    return g.mean;
  if ( g.min == g.max )
    return g.min;

  g.calculate_cdf();

  double rescaled = g.min_cdf() + real() * ( g.max_cdf() - g.min_cdf() );
  return timespan_t::from_native( timespan_t::to_native( g.mean ) +
                                  timespan_t::to_native( g.stddev ) * stdnormal_inv( rescaled ) );
}

template <typename Engine>
timespan_t basic_rng_t<Engine>::exgauss( truncated_gauss_t& g, timespan_t nu )
{
  return gauss( g ) + exponential( nu );
}

} // rng
