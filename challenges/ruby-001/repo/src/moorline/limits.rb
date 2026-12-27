# frozen_string_literal: true

module Moorline
  # Size limits for one request. All sizes are in bytes.
  class Limits
    DEFAULTS = {
      request_line: 2048,  # the request line, without its CRLF
      header_bytes: 8192,  # all header lines together, CRLFs included
      header_count: 64,    # number of header fields
      body: 1 << 20,       # decoded body, whatever the framing
      chunk_line: 256,     # one chunk-size line with its extensions
      trailer_bytes: 2048, # all trailer lines together, CRLFs included
    }.freeze

    attr_reader(*DEFAULTS.keys)

    def initialize(**overrides)
      unknown = overrides.keys - DEFAULTS.keys
      raise ArgumentError, "unknown limit: #{unknown.join(', ')}" unless unknown.empty?

      DEFAULTS.merge(overrides).each do |name, value|
        unless value.is_a?(Integer) && value.positive?
          raise ArgumentError, "limit #{name} must be a positive integer"
        end

        instance_variable_set(:"@#{name}", value)
      end
      freeze
    end

    def with(**changes)
      Limits.new(**to_h.merge(changes))
    end

    def to_h
      DEFAULTS.keys.to_h { |name| [name, public_send(name)] }
    end
  end
end
