// ==========================================================================
// Dedmonwakeen's Raid DPS/TPS Simulator.
// Send questions to natehieter@gmail.com
//
// Changed for ModelPuddle challenge rust-rewrite-002 on 2026-12-31: cut down
// from engine/util/timespan.hpp of SimulationCraft
// (https://github.com/simulationcraft/simc, commit
// b456fe1573fba7f6bed6eeaf079013d539c21462). GPL-3.0. What was cut: everything
// that rng.hpp and rng.cpp do not use.
// ==========================================================================

// ==========================================================================
// Custom Time class
// ==========================================================================

#ifndef SC_TIMESPAN_HPP
#define SC_TIMESPAN_HPP

#include <limits>
#include <type_traits>
#include <cstdint>

namespace simc
{

  /**
   * @brief Class for representing InGame time.
   *
   * World of Warcraft handles InGame time/events in milliseconds. This class
   * emulates that format for exactness, as well as representing C++ type-safety
   * when defining time values, without implicit conversion from or to any
   * integral or floating numbers.
   */
  class timespan_t
  {
  private:
    using time_t = int_least64_t;

    time_t time;

    template<typename Rep>
    explicit constexpr timespan_t(Rep t) :
        time(static_cast<time_t>(t))
    {
    }

  public:
    constexpr timespan_t() : time( 0 )
    { }

    template <typename Rep, typename = std::enable_if_t<std::is_arithmetic_v<Rep>>>
    static constexpr timespan_t from_millis(Rep millis)
    {
      return timespan_t(millis);
    }

    constexpr bool operator==(timespan_t right) const
    {
      return time == right.time;
    }
    constexpr bool operator>=(timespan_t right) const
    {
      return time >= right.time;
    }
    constexpr timespan_t& operator+=(timespan_t right)
    {
      time += right.time;
      return *this;
    }
    friend constexpr timespan_t operator+(timespan_t left, timespan_t right)
    {
      return left += right;
    }

    using native_t = time_t;

    // Only to be used to convert without loss of precision for a computation
    // that will later be converted back via from_native().
    static constexpr native_t to_native(timespan_t t)
    {
      return t.time;
    }

    // Only to be used to convert the result of to_native().
    template<typename Rep>
    static constexpr timespan_t from_native(Rep t)
    {
      return timespan_t(t);
    }

    static constexpr timespan_t min()
    {
      return timespan_t( std::numeric_limits<time_t>::min() );
    }
  };

} // namespace simc

using simc::timespan_t;

constexpr timespan_t operator""_ms( unsigned long long time )
{
  return timespan_t::from_millis( time );
}

#endif // SC_TIMESPAN_HPP
