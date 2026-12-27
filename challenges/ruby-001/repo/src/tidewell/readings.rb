# frozen_string_literal: true

module Tidewell
  # One water level sample from a gauge.
  Reading = Struct.new(:gauge, :time, :level_mm) do
    def to_line
      "#{gauge},#{time},#{level_mm}"
    end
  end

  # Parses an upload batch. Each non-empty line is
  #
  #   gauge-id,unix-seconds,level-in-mm
  #
  # Lines starting with # are comments. Blank lines are skipped.
  module Readings
    GAUGE = /\A[A-Z]{2}-\d{3,5}\z/
    class Invalid < StandardError
      attr_reader :line_number

      def initialize(line_number, message)
        @line_number = line_number
        super("line #{line_number}: #{message}")
      end
    end

    module_function

    def parse(text)
      unless text.dup.force_encoding(Encoding::UTF_8).valid_encoding?
        raise Invalid.new(0, "batch is not UTF-8")
      end

      readings = []
      text.split("\n").each_with_index do |raw, index|
        line = raw.delete_suffix("\r").strip
        next if line.empty? || line.start_with?("#")

        readings << parse_line(line, index + 1)
      end
      readings
    end

    def parse_line(line, number)
      fields = line.split(",", -1).map(&:strip)
      raise Invalid.new(number, "expected 3 fields, got #{fields.size}") unless fields.size == 3

      gauge, time, level = fields
      raise Invalid.new(number, "bad gauge id #{gauge.inspect}") unless GAUGE.match?(gauge)
      raise Invalid.new(number, "bad time #{time.inspect}") unless time.match?(/\A\d{9,11}\z/)
      raise Invalid.new(number, "bad level #{level.inspect}") unless level.match?(/\A-?\d{1,6}\z/)

      Reading.new(gauge, time.to_i, level.to_i)
    end
  end
end
