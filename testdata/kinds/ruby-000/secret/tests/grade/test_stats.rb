require "stats"

class StatsTest < Minitest::Test
  def test_max_first
    assert_equal 9, Stats.max([9, 1, 2])
  end

  def test_max_last
    assert_equal 7, Stats.max([1, 2, 7])
  end

  def test_max_negative
    assert_equal(-3, Stats.max([-5, -3, -9]))
  end
end
