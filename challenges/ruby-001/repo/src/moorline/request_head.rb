# frozen_string_literal: true

module Moorline
  # Reads the request line and the header block, then decides how the body
  # is framed. Feed it bytes with #read until #complete? is true.
  class RequestHead
    METHOD = /\A[A-Z]+\z/
    VERSION = %r{\AHTTP/(\d)\.(\d)\z}
    ORIGIN_FORM = %r{\A/[^\s#]*\z}

    attr_reader :request

    def initialize(limits)
      @limits = limits
      @line_reader = LineReader.new(limits.request_line, UriTooLong, "request line")
      @headers = Headers.new
      @header_bytes = 0
      @request = nil
      @started = false
      @complete = false
    end

    def complete?
      @complete
    end

    # True once any byte of this request has been seen.
    def started?
      @started || @line_reader.pending_bytes.positive?
    end

    def read(buf, pos)
      while pos < buf.bytesize && !@complete
        line, pos = @line_reader.take(buf, pos)
        break if line.nil?

        if @request.nil? && !@started
          # Empty lines before a request line are tolerated (RFC 9112, 2.2).
          next if line.empty?

          @started = true
          parse_request_line(line)
          @line_reader = LineReader.new(@limits.header_bytes, HeaderTooLarge, "header line")
        elsif line.empty?
          finish_head
        else
          add_header_line(line)
        end
      end
      pos
    end

    # How the body is framed: [:none], [:length, n] or [:chunked].
    def framing
      headers = @request.headers
      if headers.key?("transfer-encoding")
        codings = headers.tokens("transfer-encoding")
        raise BadRequest, "Transfer-Encoding with Content-Length" if headers.key?("content-length")
        raise BadRequest, "chunked is not the final transfer coding" unless codings.last == "chunked"
        raise BadRequest, "chunked applied more than once" if codings.count("chunked") > 1
        raise NotImplemented, "unsupported transfer coding #{codings.first}" unless codings.size == 1
        raise BadRequest, "chunked needs HTTP/1.1" unless @request.http11?

        return [:chunked]
      end

      lengths = headers.fetch_all("content-length").flat_map { |value| value.split(",") }.map(&:strip).uniq
      return [:none] if lengths.empty?
      raise BadRequest, "conflicting Content-Length values" if lengths.size > 1
      raise BadRequest, "invalid Content-Length" unless lengths.first.match?(/\A\d{1,15}\z/)

      length = lengths.first.to_i
      raise PayloadTooLarge, "body of #{length} bytes is over the limit" if length > @limits.body

      length.zero? ? [:none] : [:length, length]
    end

    private

    def parse_request_line(line)
      parts = line.split(" ", -1)
      raise BadRequest, "malformed request line" unless parts.size == 3

      method, target, version = parts
      raise BadRequest, "invalid method" unless METHOD.match?(method)

      match = VERSION.match(version)
      raise BadRequest, "invalid HTTP version" unless match
      raise VersionNotSupported, "#{version} is not supported" unless match[1] == "1" && %w[0 1].include?(match[2])

      target = normalize_target(method, target)
      @request = Request.new(method: method, target: target, version: version, headers: @headers)
    end

    def normalize_target(method, target)
      return target if method == "OPTIONS" && target == "*"
      return target if ORIGIN_FORM.match?(target)

      absolute = %r{\Ahttps?://[^/\s]+(/[^\s#]*)?\z}i.match(target)
      raise BadRequest, "invalid request target" unless absolute

      absolute[1] || "/"
    end

    def add_header_line(line)
      @header_bytes += line.bytesize + 2
      raise HeaderTooLarge, "header block is over #{@limits.header_bytes} bytes" if @header_bytes > @limits.header_bytes

      name, value = Headers.parse_field(line)
      @headers.add(name, value)
      raise HeaderTooLarge, "more than #{@limits.header_count} header fields" if @headers.size > @limits.header_count
    end

    def finish_head
      if @request.http11? && @headers.fetch_all("host").size != 1
        raise BadRequest, "HTTP/1.1 requests need exactly one Host header"
      end

      @complete = true
    end
  end
end
