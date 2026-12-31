#pragma once
#include <string_view>
namespace util {
using string_view = std::string_view;
constexpr bool starts_with( string_view sv, char c ) noexcept {  // engine/util/string_view.hpp
  return !sv.empty() && string_view::traits_type::eq( sv.front(), c );
}
constexpr char lowercase( char c ) { return ( c >= 'A' && c <= 'Z' ) ? ( (char)( int( c ) | 0x20 ) ) : c; }
constexpr bool pred_ci( char a, char b ) { return lowercase( a ) == lowercase( b ); }
inline bool str_compare_ci( string_view l, string_view r ) {  // engine/util/util.cpp
  if ( l.size() != r.size() ) return false;
  return std::equal( l.begin(), l.end(), r.begin(), pred_ci );
}
}
