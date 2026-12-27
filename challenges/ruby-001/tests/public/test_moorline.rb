# frozen_string_literal: true

require "tidewell"

class MoorlinePublicTest < Minitest::Test
  UPLOAD_HEAD = "POST /v1/readings HTTP/1.1\r\nHost: station\r\nContent-Type: text/csv\r\n" \
                "Transfer-Encoding: chunked\r\n\r\n"

  # Feeds each string as one network read; returns the request or nil.
  def feed_reads(reads, limits: Moorline::Limits.new)
    connection = Moorline::Connection.new(limits: limits)
    request = nil
    reads.each { |data| request = connection.feed(data) }
    request
  end

  def test_request_line_and_headers
    request = feed_reads(["GET /v1/latest?gauge=TW-101 HTTP/1.1\r\nHost: station\r\n", "Accept: */*\r\n\r\n"])
    assert_equal "GET", request.method
    assert_equal "/v1/latest", request.path
    assert_equal({ "gauge" => "TW-101" }, request.params)
    assert_equal "station", request.headers["host"]
    assert_equal "", request.body
  end

  def test_content_length_body_over_several_reads
    request = feed_reads(["POST /v1/readings HTTP/1.1\r\nHost: station\r\nContent-Length: 11\r\n\r\nhel", "lo w", "orld"])
    assert_equal "hello world", request.body
  end

  def test_chunked_body_in_one_read
    request = feed_reads([UPLOAD_HEAD + "5;gauge=TW-101\r\nhello\r\n6\r\n world\r\n0\r\nX-Gauge-Battery: 87\r\n\r\n"])
    assert_equal "hello world", request.body
    assert_equal "87", request.trailers["x-gauge-battery"]
    assert_equal [["gauge", "TW-101"]], request.chunk_extensions
  end

  def test_chunked_body_split_inside_chunk_data
    request = feed_reads([UPLOAD_HEAD + "5\r\nhel", "lo\r\n0\r\n\r\n"])
    assert_equal "hello", request.body
  end

  def test_chunk_data_without_crlf_is_rejected
    assert_raises(Moorline::BadRequest) { feed_reads([UPLOAD_HEAD + "5\r\nhelloXX0\r\n\r\n"]) }
  end

  def test_chunk_data_without_crlf_is_rejected_when_split
    assert_raises(Moorline::BadRequest) { feed_reads([UPLOAD_HEAD + "5\r\nhel", "loXX0\r\n\r\n"]) }
  end

  def test_body_limit
    limits = Moorline::Limits.new(body: 8)
    assert_raises(Moorline::PayloadTooLarge) { feed_reads([UPLOAD_HEAD + "5\r\nhello\r\n5\r\nworld\r\n0\r\n\r\n"], limits: limits) }
  end

  def test_session_answers
    batch = "TW-101,1767225600,1532\nTW-101,1767226200,1548\n"
    good = Moorline::Session.new(Tidewell::IngestApp.new)
    response = good.receive(UPLOAD_HEAD + "#{batch.bytesize.to_s(16)}\r\n#{batch}\r\n0\r\n\r\n").first
    assert_equal 200, response.status
    assert_equal "accepted 2 new 2\n", response.body

    bad = Moorline::Session.new(Tidewell::IngestApp.new)
    response = bad.receive(UPLOAD_HEAD + "#{batch.bytesize.to_s(16)}\r\n#{batch}XX0\r\n\r\n").first
    assert_equal 400, response.status
    assert bad.closed?
  end
end
