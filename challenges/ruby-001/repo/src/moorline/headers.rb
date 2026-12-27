# frozen_string_literal: true

module Moorline
  # An ordered, case-insensitive list of header fields. A name may appear more
  # than once; #[] joins repeated values with ", " as list headers expect.
  class Headers
    include Enumerable

    TOKEN = /\A[!#$%&'*+\-.^_`|~0-9A-Za-z]+\z/
    BAD_VALUE_BYTE = /[\x00-\x08\x0a-\x1f\x7f]/n

    def self.parse_field(line)
      if line.start_with?(" ", "\t")
        raise BadRequest, "folded header lines are not accepted"
      end

      name, sep, value = line.partition(":")
      raise BadRequest, "header line without a colon" if sep.empty?
      raise BadRequest, "invalid header name #{name.inspect}" unless TOKEN.match?(name)

      value = value.delete_prefix(" ").delete_prefix("\t")
      value = value.sub(/[ \t]+\z/, "")
      raise BadRequest, "invalid byte in header #{name}" if BAD_VALUE_BYTE.match?(value)

      [name, value]
    end

    def initialize
      @fields = []
    end

    def add(name, value)
      @fields << [name.to_s, value.to_s]
      self
    end

    def [](name)
      values = fetch_all(name)
      values.empty? ? nil : values.join(", ")
    end

    def fetch_all(name)
      key = name.to_s.downcase
      @fields.filter_map { |field, value| value if field.downcase == key }
    end

    def key?(name)
      key = name.to_s.downcase
      @fields.any? { |field, _| field.downcase == key }
    end

    def delete(name)
      key = name.to_s.downcase
      @fields.reject! { |field, _| field.downcase == key }
      self
    end

    # The comma-separated tokens of a list header, lower-cased, empty items dropped.
    def tokens(name)
      fetch_all(name).flat_map { |value| value.split(",") }.map { |item| item.strip.downcase }.reject(&:empty?)
    end

    def each(&block)
      return enum_for(:each) unless block

      @fields.each { |name, value| block.call(name, value) }
      self
    end

    def size
      @fields.size
    end

    def empty?
      @fields.empty?
    end

    def to_h
      each_with_object({}) do |(name, value), hash|
        key = name.downcase
        hash[key] = hash.key?(key) ? "#{hash[key]}, #{value}" : value
      end
    end

    def ==(other)
      other.is_a?(Headers) && to_a == other.to_a
    end
  end
end
