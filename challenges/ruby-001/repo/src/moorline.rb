# frozen_string_literal: true

# Moorline is the small HTTP/1.1 front end of the Tidewell base station. It
# reads requests from a connection one network read at a time and hands each
# complete request to an application object.
module Moorline
  CRLF = "\r\n".b.freeze
end

require "moorline/errors"
require "moorline/limits"
require "moorline/headers"
require "moorline/line_reader"
require "moorline/request"
require "moorline/request_head"
require "moorline/fixed_body"
require "moorline/chunked_body"
require "moorline/connection"
require "moorline/response"
require "moorline/router"
require "moorline/session"
