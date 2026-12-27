# frozen_string_literal: true

module Moorline
  # A response to write back to the client.
  class Response
    REASONS = {
      200 => "OK", 201 => "Created", 204 => "No Content",
      400 => "Bad Request", 404 => "Not Found", 405 => "Method Not Allowed",
      413 => "Content Too Large", 414 => "URI Too Long", 415 => "Unsupported Media Type",
      422 => "Unprocessable Content", 431 => "Request Header Fields Too Large",
      500 => "Internal Server Error", 501 => "Not Implemented", 505 => "HTTP Version Not Supported",
    }.freeze

    attr_reader :status, :headers, :body

    def self.text(status, body, headers = {})
      response = new(status, body)
      response.headers.add("Content-Type", "text/plain; charset=utf-8")
      headers.each { |name, value| response.headers.add(name, value) }
      response
    end

    # The answer to a protocol error; the connection is closed after it.
    def self.for_error(error)
      response = text(error.status, "#{REASONS.fetch(error.status, 'Error')}: #{error.message}\n")
      response.close!
      response
    end

    def initialize(status, body = "")
      @status = status
      @headers = Headers.new
      @body = body.b
      @close = false
    end

    def close!
      @close = true
      self
    end

    def close?
      @close
    end

    def reason
      REASONS.fetch(@status, "Unknown")
    end

    def to_s
      lines = ["HTTP/1.1 #{@status} #{reason}"]
      @headers.each { |name, value| lines << "#{name}: #{value}" }
      lines << "Content-Length: #{@body.bytesize}" unless @status == 204
      lines << "Connection: close" if @close
      (lines.join("\r\n") + "\r\n\r\n").b + (@status == 204 ? "".b : @body)
    end
  end
end
