# frozen_string_literal: true

module Moorline
  # The read side of one client connection. Call #feed with the bytes of each
  # network read, in order. It returns the next complete Request, or nil while
  # more bytes are needed, and raises a Moorline::Error when the bytes cannot
  # be a valid request. After an error the connection accepts nothing more.
  #
  # Bytes after the end of a request (a pipelined next request) are kept;
  # call #feed("") to read the next request from them.
  class Connection
    attr_reader :limits, :requests_read

    def initialize(limits: Limits.new)
      @limits = limits
      @carry = String.new(encoding: Encoding::BINARY)
      @requests_read = 0
      @closed = false
      reset
    end

    def feed(data)
      raise ConnectionClosed, "connection already failed" if @closed

      buf = @carry.empty? ? data.b : @carry + data.b
      @carry = String.new(encoding: Encoding::BINARY)
      pos = advance(buf, 0)
      return nil unless @request_done

      @carry = buf.byteslice(pos, buf.bytesize - pos)
      request = @head.request
      reset
      @requests_read += 1
      request
    rescue Error
      @closed = true
      raise
    end

    # True between requests: no byte of an unfinished request is held.
    def idle?
      !@head.started? && @carry.empty?
    end

    def closed?
      @closed
    end

    # The peer closed its side. An unfinished request is an error.
    def finish
      return if @closed || idle?

      @closed = true
      raise BadRequest, "connection closed in the middle of a request"
    end

    private

    def reset
      @head = RequestHead.new(@limits)
      @body = nil
      @request_done = false
    end

    def advance(buf, pos)
      unless @head.complete?
        pos = @head.read(buf, pos)
        return pos unless @head.complete?

        @body = body_reader(@head.framing)
      end

      pos = @body.read(buf, pos) if @body && !@body.done?
      @request_done = @body.nil? || @body.done?
      pos
    end

    def body_reader(framing)
      case framing.first
      when :chunked then ChunkedBody.new(@head.request, @limits)
      when :length then FixedBody.new(@head.request, framing.last)
      end
    end
  end
end
