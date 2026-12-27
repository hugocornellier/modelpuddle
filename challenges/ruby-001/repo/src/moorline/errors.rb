# frozen_string_literal: true

module Moorline
  # Every protocol problem raised while reading a request is a Moorline::Error.
  # The session answers it with the status below and closes the connection.
  class Error < StandardError
    STATUS = 400

    def status
      self.class::STATUS
    end
  end

  # The bytes do not form a valid HTTP/1.1 request.
  class BadRequest < Error
    STATUS = 400
  end

  # The request body is larger than Limits#body allows.
  class PayloadTooLarge < Error
    STATUS = 413
  end

  # The request target is longer than Limits#request_line allows.
  class UriTooLong < Error
    STATUS = 414
  end

  # The header block or the trailer block is too large.
  class HeaderTooLarge < Error
    STATUS = 431
  end

  # A transfer coding other than chunked was asked for.
  class NotImplemented < Error
    STATUS = 501
  end

  # The request line names an HTTP version other than 1.0 or 1.1.
  class VersionNotSupported < Error
    STATUS = 505
  end

  # Bytes arrived after the connection was given up on.
  class ConnectionClosed < Error
    STATUS = 400
  end
end
