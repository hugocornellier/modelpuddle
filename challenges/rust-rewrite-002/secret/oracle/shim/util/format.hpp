// Stand-in for engine/util/format.hpp, which needs the fmt library. The
// original timespan.hpp only declares a friend function with this type.
#pragma once
namespace fmt { struct format_context { using iterator = char*; }; }
