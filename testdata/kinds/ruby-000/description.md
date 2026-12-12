`Stats.max` in `src/stats.rb` returns the wrong value: it never looks at the
first element. Make it return the largest value of a non-empty array.
