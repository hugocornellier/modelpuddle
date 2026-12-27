# frozen_string_literal: true

module Moorline
  # Reads a body framed by Content-Length.
  class FixedBody
    def initialize(request, length)
      @request = request
      @left = length
    end

    def done?
      @left.zero?
    end

    def read(buf, pos)
      take = [@left, buf.bytesize - pos].min
      @request.body << buf.byteslice(pos, take)
      @left -= take
      pos + take
    end
  end
end
