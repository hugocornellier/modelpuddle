# frozen_string_literal: true

module Moorline
  # One complete request as read from the connection.
  class Request
    attr_reader :method, :target, :path, :query, :version, :headers
    attr_accessor :body, :trailers, :chunk_extensions

    def initialize(method:, target:, version:, headers:)
      @method = method
      @target = target
      @version = version
      @headers = headers
      @path, _, @query = target.partition("?")
      @body = String.new(encoding: Encoding::BINARY)
      @trailers = Headers.new
      @chunk_extensions = []
    end

    def http11?
      @version == "HTTP/1.1"
    end

    def chunked?
      @headers.tokens("transfer-encoding").include?("chunked")
    end

    def keep_alive?
      connection = @headers.tokens("connection")
      return false if connection.include?("close")

      http11? || connection.include?("keep-alive")
    end

    def content_type
      value = @headers["content-type"]
      value && value.split(";").first.strip.downcase
    end

    # Query parameters, last value wins. "+" is a space and %XX is decoded.
    def params
      @params ||= @query.split("&").each_with_object({}) do |pair, hash|
        next if pair.empty?

        key, _, value = pair.partition("=")
        hash[Request.unescape(key)] = Request.unescape(value)
      end
    end

    def self.unescape(text)
      text.tr("+", " ").gsub(/%([0-9A-Fa-f]{2})/) { Regexp.last_match(1).hex.chr }
    end
  end
end
