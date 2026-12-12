require "stats"

class StatsTest < Minitest::Test
  def test_max_first
    assert_equal 9, Stats.max([9, 1, 2])
  end

  def test_max_last
    assert_equal 7, Stats.max([1, 2, 7])
  end
end
