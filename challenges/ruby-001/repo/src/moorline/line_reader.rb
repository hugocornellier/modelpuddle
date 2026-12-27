# frozen_string_literal: true

module Moorline
  # Collects one CRLF-terminated line that may arrive spread over several
  # reads. A line longer than the limit raises the given error class.
  class LineReader
    def initialize(limit, error_class, what)
      @limit = limit
      @error_class = error_class
      @what = what
      @pending = String.new(encoding: Encoding::BINARY)
    end

    # Bytes of an unfinished line held from earlier reads.
    def pending_bytes
      @pending.bytesize
    end

    # Reads from buf at pos. Returns [line, next_pos] once a line is complete
    # (line without its CRLF), or [nil, buf.bytesize] when more bytes are needed.
    def take(buf, pos)
      newline = buf.byteindex("\n", pos)
      if newline.nil?
        @pending << buf.byteslice(pos, buf.bytesize - pos)
        # A trailing CR may be the first half of the line's CRLF.
        check_size(@pending.end_with?("\r") ? @pending.bytesize - 1 : @pending.bytesize)
        return [nil, buf.bytesize]
      end

      @pending << buf.byteslice(pos, newline - pos)
      check_size(@pending.bytesize - 1)
      line = @pending
      @pending = String.new(encoding: Encoding::BINARY)
      raise BadRequest, "#{@what} must end with CRLF" unless line.end_with?("\r")

      [line.byteslice(0, line.bytesize - 1), newline + 1]
    end

    private

    def check_size(size)
      return if size <= @limit

      raise @error_class, "#{@what} is longer than #{@limit} bytes"
    end
  end
end
