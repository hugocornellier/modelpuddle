module Stats
  def self.max(values)
    best = 0
    values.drop(1).each do |value|
      best = value if value > best
    end
    best
  end
end
