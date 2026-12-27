# frozen_string_literal: true

module Tidewell
  # Keeps the readings received since start-up, newest per gauge on top.
  # Duplicate samples (same gauge and time) are stored once.
  class Store
    def initialize
      @by_gauge = Hash.new { |hash, gauge| hash[gauge] = {} }
      @batches = 0
    end

    attr_reader :batches

    # Adds a batch and returns how many readings were new.
    def add_batch(readings)
      @batches += 1
      readings.count do |reading|
        samples = @by_gauge[reading.gauge]
        next false if samples.key?(reading.time)

        samples[reading.time] = reading
        true
      end
    end

    def gauges
      @by_gauge.keys.sort
    end

    def count
      @by_gauge.sum { |_, samples| samples.size }
    end

    def latest(gauge)
      samples = @by_gauge.fetch(gauge, nil)
      return nil if samples.nil? || samples.empty?

      samples[samples.keys.max]
    end

    def range(gauge, from, to)
      samples = @by_gauge.fetch(gauge, {})
      samples.keys.select { |time| time >= from && time <= to }.sort.map { |time| samples[time] }
    end
  end
end
