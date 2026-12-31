#pragma once
#include <vector>
namespace util {
template <class T> struct span {
  T* b; T* e;
  template <class V> span( V& v ) : b( v.data() ), e( v.data() + v.size() ) {}
  T* begin() const { return b; }
  T* end() const { return e; }
  bool empty() const { return b == e; }
};
}
